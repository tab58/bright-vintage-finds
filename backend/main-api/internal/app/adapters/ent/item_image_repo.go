package ent

import (
	"context"
	"errors"

	"main-api/db/generated"
	"main-api/db/generated/item"
	"main-api/db/generated/itemimage"
	"main-api/db/generated/predicate"
	"main-api/internal/app/domain"
	"main-api/internal/app/ports"

	entsql "entgo.io/ent/dialect/sql"
)

var _ ports.ItemImageRepository = (*ItemImageRepo)(nil)

// ItemImageRepo stores the rows describing uploaded photos.
type ItemImageRepo struct {
	client *generated.Client
}

// NewItemImageRepo returns a photo repository over the given Ent client.
func NewItemImageRepo(client *generated.Client) *ItemImageRepo {
	return &ItemImageRepo{client: client}
}

func (r *ItemImageRepo) ListForItem(ctx context.Context, itemID string) ([]domain.ItemImage, error) {
	rows, err := r.client.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID)), itemimage.DeletedAtIsNil()).
		Order(generated.Asc(itemimage.FieldDisplayOrder)).
		All(ctx)
	if err != nil {
		return nil, domain.Internal("listing item images", err)
	}
	return withItemID(rows, itemID), nil
}

func (r *ItemImageRepo) ListForItems(ctx context.Context, itemIDs []string) (map[string][]domain.ItemImage, error) {
	out := map[string][]domain.ItemImage{}
	if len(itemIDs) == 0 {
		return out, nil
	}

	// One query for the whole page rather than one per item.
	rows, err := r.client.ItemImage.Query().
		Where(itemimage.HasItemWith(item.IDIn(itemIDs...)), itemimage.DeletedAtIsNil()).
		Order(generated.Asc(itemimage.FieldDisplayOrder)).
		WithItem().
		All(ctx)
	if err != nil {
		return nil, domain.Internal("loading cover images", err)
	}

	for _, row := range rows {
		if row.Edges.Item == nil {
			continue
		}
		img := toItemImage(row)
		out[img.ItemID] = append(out[img.ItemID], img)
	}
	return out, nil
}

func (r *ItemImageRepo) ListForItemIncludingDeleted(ctx context.Context, itemID string) ([]domain.ItemImage, error) {
	rows, err := r.client.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID))).
		Order(generated.Asc(itemimage.FieldDisplayOrder)).
		All(ctx)
	if err != nil {
		return nil, domain.Internal("loading item images", err)
	}
	return withItemID(rows, itemID), nil
}

func (r *ItemImageRepo) CountForItem(ctx context.Context, itemID string) (int, error) {
	n, err := r.client.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID)), itemimage.DeletedAtIsNil()).
		Count(ctx)
	if err != nil {
		return 0, domain.Internal("counting images", err)
	}
	return n, nil
}

func (r *ItemImageRepo) Create(ctx context.Context, in domain.NewItemImage) (domain.ItemImage, error) {
	row, err := r.client.ItemImage.Create().
		SetItemID(in.ItemID).
		SetUploadBucket(in.UploadBucket).
		SetUploadKey(in.UploadKey).
		SetNillableFilename(in.Filename).
		SetContentType(in.ContentType).
		SetDisplayOrder(in.DisplayOrder).
		Save(ctx)
	if err != nil {
		return domain.ItemImage{}, domain.Internal("recording image", err)
	}
	img := toItemImage(row)
	img.ItemID = in.ItemID
	return img, nil
}

// AppendForItem counts the item's live rows and inserts at that count under
// one per-item lock, so the next order and the insert cannot be split by a
// concurrent renumber.
func (r *ItemImageRepo) AppendForItem(ctx context.Context, itemID string, in domain.NewItemImage) (domain.ItemImage, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return domain.ItemImage{}, domain.Internal("appending image", err)
	}
	// rollback is a no-op once the transaction commits.
	defer func() { _ = tx.Rollback() }()

	if err := lockItem(ctx, tx, itemID); err != nil {
		return domain.ItemImage{}, err
	}

	count, err := tx.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID)), itemimage.DeletedAtIsNil()).
		Count(ctx)
	if err != nil {
		return domain.ItemImage{}, domain.Internal("counting images", err)
	}

	row, err := tx.ItemImage.Create().
		SetItemID(itemID).
		SetUploadBucket(in.UploadBucket).
		SetUploadKey(in.UploadKey).
		SetNillableFilename(in.Filename).
		SetContentType(in.ContentType).
		SetDisplayOrder(count).
		Save(ctx)
	if err != nil {
		return domain.ItemImage{}, domain.Internal("recording image", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ItemImage{}, domain.Internal("recording image", err)
	}
	img := toItemImage(row)
	img.ItemID = itemID
	return img, nil
}

// HardDeleteAndRenumber removes one photo row and rewrites its surviving
// siblings' display order, refusing a sequence computed from a stale read.
// Every effect commits together or none of them do.
func (r *ItemImageRepo) HardDeleteAndRenumber(ctx context.Context, itemID, imageID string, snapshot []string, compacted []domain.ImageOrder) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return domain.Internal("deleting item image", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := lockItem(ctx, tx, itemID); err != nil {
		return err
	}

	// Re-read the live id set under the lock. The caller's compacted
	// assignments are only accepted when the state they were derived from is
	// still the state under the lock.
	ids, err := liveImageIDs(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if !sameIDSet(ids, snapshot) {
		return domain.ErrStalePhotoSet
	}

	// Scoped by the item as well as the id, so a foreign image id can never be
	// removed (I-5).
	removed, err := tx.ItemImage.Delete().
		Where(itemimage.ID(imageID), itemimage.HasItemWith(item.ID(itemID))).
		Exec(ctx)
	if err != nil {
		return domain.Internal("deleting item image", err)
	}
	if removed == 0 {
		return domain.NotFound("photo not found")
	}

	for _, set := range compacted {
		if _, err := tx.ItemImage.Update().
			Where(itemimage.ID(set.ImageID), itemimage.HasItemWith(item.ID(itemID))).
			SetDisplayOrder(set.DisplayOrder).
			Save(ctx); err != nil {
			return domain.Internal("renumbering item images", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Internal("deleting item image", err)
	}
	return nil
}

func (r *ItemImageRepo) HardDeleteForItem(ctx context.Context, itemID string) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return domain.Internal("deleting item image rows", err)
	}
	defer func() { _ = tx.Rollback() }()

	// A missing item is not an error here: clearing the photos of an item that
	// was never there is a no-op, which is what this method has always meant.
	if err := lockItem(ctx, tx, itemID); err != nil && !isNotFound(err) {
		return err
	}

	if _, err := tx.ItemImage.Delete().
		Where(itemimage.HasItemWith(item.ID(itemID))).
		Exec(ctx); err != nil {
		return domain.Internal("deleting item image rows", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.Internal("deleting item image rows", err)
	}
	return nil
}

// lockItem takes the per-item lock the delete and upload paths share: a
// SELECT ... FOR UPDATE on the item row. Row locks are held for the life of
// their transaction, so this must be called inside tx and the caller must not
// commit until its write is done.
func lockItem(ctx context.Context, tx *generated.Tx, itemID string) error {
	rows, err := tx.Item.Query().
		Where(item.ID(itemID), predicate.Item(func(s *entsql.Selector) { s.ForUpdate() })).
		Select(item.FieldID).
		All(ctx)
	if err != nil {
		return domain.Internal("locking item", err)
	}
	if len(rows) == 0 {
		return domain.NotFound("item not found")
	}
	return nil
}

// liveImageIDs returns the ids of an item's live photo rows in display order.
func liveImageIDs(ctx context.Context, tx *generated.Tx, itemID string) ([]string, error) {
	rows, err := tx.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID)), itemimage.DeletedAtIsNil()).
		Order(generated.Asc(itemimage.FieldDisplayOrder)).
		Select(itemimage.FieldID).
		All(ctx)
	if err != nil {
		return nil, domain.Internal("listing item images", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// sameIDSet compares two id collections as sets; the order the caller read the
// snapshot in carries no meaning.
func sameIDSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]struct{}, len(a))
	for _, id := range a {
		seen[id] = struct{}{}
	}
	for _, id := range b {
		if _, ok := seen[id]; !ok {
			return false
		}
	}
	return true
}

// isNotFound reports whether err is the domain's not-found, so a caller can
// treat an absent row as no work rather than a failure.
func isNotFound(err error) bool {
	return errors.Is(err, domain.ErrNotFound)
}

// withItemID maps rows that were fetched for one known item, where the item
// edge is not loaded but the owner is known from the query.
func withItemID(rows []*generated.ItemImage, itemID string) []domain.ItemImage {
	images := make([]domain.ItemImage, 0, len(rows))
	for _, row := range rows {
		img := toItemImage(row)
		img.ItemID = itemID
		images = append(images, img)
	}
	return images
}
