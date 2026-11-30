package fakes

import (
	"context"
	"sort"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports"
)

var _ ports.ItemImageRepository = (*FakeItemImageRepo)(nil)

// FakeItemImageRepo is an in-memory ports.ItemImageRepository.
type FakeItemImageRepo struct {
	Err error

	// FailOnWrite fails HardDeleteAndRenumber after the row delete but before
	// the renumber writes, leaving the row and every display order untouched —
	// the rollback seam a test uses to stage a row-write failure (S-22). Only
	// this method consults it.
	FailOnWrite error

	// ListForItemCalls and ListForItemsCalls count the two read shapes, so a
	// test can show the catalog batches its cover lookups instead of issuing
	// one query per item.
	ListForItemCalls  int
	ListForItemsCalls int

	// HardDeleteAndRenumberCalls counts the atomic writes a delete request
	// issued, so a test can prove the retry bound (I-9): at most two per
	// request, never three.
	HardDeleteAndRenumberCalls int

	// LockedItems records the item each locking write took its per-item lock
	// on, in the order the locks were taken. Exclusivity is enforced: taking a
	// lock on an item another write already holds is an error, so a test can
	// catch a path that locks twice or forgets to release.
	LockedItems []string

	// OnLockItem fires with the item id immediately after a locking write has
	// taken its lock and before it reads or writes anything. A test stages an
	// interleaving deterministically by mutating this repo from inside the
	// hook with the non-locking helpers (Add, SoftDelete): the change lands as
	// though a concurrent request had already committed while the lock was
	// held. The hook must not call a locking method — a real lock would block
	// there, and the fake reports the re-entry as an error.
	OnLockItem func(itemID string)

	// OnHardDeleteAndRenumber fires on entering the atomic write, before its
	// lock is taken, so a test can stage a mutation that landed before this
	// request started. It is narrower than OnLockItem, which fires for every
	// locking write.
	OnHardDeleteAndRenumber func(itemID, imageID string)

	// OnRenumberReRead fires under the atomic write's per-item lock, at the
	// point the live id set is re-read, so a test can stage a change that lands
	// under the write and makes the caller's snapshot stale (E13). Like
	// OnLockItem it must mutate only through the non-locking helpers.
	OnRenumberReRead func(itemID string)

	ids     seq
	images  []domain.ItemImage
	deleted map[string]bool
	held    map[string]bool
}

// NewItemImageRepo returns an empty photo repository.
func NewItemImageRepo() *FakeItemImageRepo {
	return &FakeItemImageRepo{
		ids:     seq{prefix: "img"},
		deleted: map[string]bool{},
		held:    map[string]bool{},
	}
}

// lock takes the fake's per-item lock, firing the interleave hook under it.
func (r *FakeItemImageRepo) lock(itemID string) error {
	if r.held[itemID] {
		return domain.Internal("item image lock is not reentrant", nil)
	}
	r.held[itemID] = true
	r.LockedItems = append(r.LockedItems, itemID)
	if r.OnLockItem != nil {
		r.OnLockItem(itemID)
	}
	return nil
}

func (r *FakeItemImageRepo) unlock(itemID string) { delete(r.held, itemID) }

// Add seeds a photo, assigning an id when it has none. The display order is
// the caller's to set: it decides which photo is the cover.
func (r *FakeItemImageRepo) Add(img domain.ItemImage) domain.ItemImage {
	if img.ID == "" {
		img.ID = r.ids.next()
	}
	r.images = append(r.images, img)
	return img
}

// SoftDelete marks a photo deleted, for seeding the state a deleted item
// leaves behind.
func (r *FakeItemImageRepo) SoftDelete(id string) { r.deleted[id] = true }

// Remaining returns every photo row still stored, so a test can show the
// deletion path cleared them.
func (r *FakeItemImageRepo) Remaining() []domain.ItemImage { return r.images }

// LiveForItem returns an item's live rows in display order without counting a
// read, so a test-support layer can observe the state without disturbing a
// call-count assertion.
func (r *FakeItemImageRepo) LiveForItem(itemID string) []domain.ItemImage {
	return r.forItem(itemID, false)
}

// AllForItem returns an item's rows, soft-deleted ones INCLUDED, without
// counting a read. It is the including-deleted counterpart of LiveForItem.
func (r *FakeItemImageRepo) AllForItem(itemID string) []domain.ItemImage {
	return r.forItem(itemID, true)
}

func (r *FakeItemImageRepo) ListForItem(_ context.Context, itemID string) ([]domain.ItemImage, error) {
	r.ListForItemCalls++
	if r.Err != nil {
		return nil, r.Err
	}
	return r.forItem(itemID, false), nil
}

func (r *FakeItemImageRepo) ListForItems(_ context.Context, itemIDs []string) (map[string][]domain.ItemImage, error) {
	r.ListForItemsCalls++
	if r.Err != nil {
		return nil, r.Err
	}
	out := make(map[string][]domain.ItemImage, len(itemIDs))
	for _, id := range itemIDs {
		if imgs := r.forItem(id, false); len(imgs) > 0 {
			out[id] = imgs
		}
	}
	return out, nil
}

func (r *FakeItemImageRepo) ListForItemIncludingDeleted(_ context.Context, itemID string) ([]domain.ItemImage, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	return r.forItem(itemID, true), nil
}

func (r *FakeItemImageRepo) CountForItem(_ context.Context, itemID string) (int, error) {
	if r.Err != nil {
		return 0, r.Err
	}
	return len(r.forItem(itemID, false)), nil
}

func (r *FakeItemImageRepo) Create(_ context.Context, in domain.NewItemImage) (domain.ItemImage, error) {
	if r.Err != nil {
		return domain.ItemImage{}, r.Err
	}
	return r.record(in, in.DisplayOrder), nil
}

// AppendForItem inserts at the current live count under the per-item lock, the
// same shape the real adapter gives the upload path.
func (r *FakeItemImageRepo) AppendForItem(_ context.Context, itemID string, in domain.NewItemImage) (domain.ItemImage, error) {
	if r.Err != nil {
		return domain.ItemImage{}, r.Err
	}
	if err := r.lock(itemID); err != nil {
		return domain.ItemImage{}, err
	}
	defer r.unlock(itemID)
	return r.record(in, len(r.forItem(itemID, false))), nil
}

// record stores a photo row, minting an id when it has none.
func (r *FakeItemImageRepo) record(in domain.NewItemImage, order int) domain.ItemImage {
	contentType := in.ContentType
	img := domain.ItemImage{
		ID:           r.ids.next(),
		ItemID:       in.ItemID,
		UploadBucket: in.UploadBucket,
		UploadKey:    in.UploadKey,
		Filename:     in.Filename,
		ContentType:  &contentType,
		DisplayOrder: order,
	}
	r.images = append(r.images, img)
	return img
}

// HardDeleteAndRenumber reproduces the real write's contract: one per-item
// lock, an under-lock re-read of the live id set compared against the caller's
// snapshot, a refusal that writes nothing when they differ, not-found for a
// non-live id, and the delete plus every assignment applied together.
func (r *FakeItemImageRepo) HardDeleteAndRenumber(_ context.Context, itemID, imageID string, snapshot []string, compacted []domain.ImageOrder) error {
	r.HardDeleteAndRenumberCalls++
	if r.Err != nil {
		return r.Err
	}
	if r.OnHardDeleteAndRenumber != nil {
		r.OnHardDeleteAndRenumber(itemID, imageID)
	}
	if err := r.lock(itemID); err != nil {
		return err
	}
	defer r.unlock(itemID)

	if r.OnRenumberReRead != nil {
		r.OnRenumberReRead(itemID)
	}
	live := r.forItem(itemID, false)
	if !sameIDSet(idsOf(live), snapshot) {
		return domain.ErrStalePhotoSet
	}

	// The target must be live and belong to this item. A row owned by another
	// item never appears here, so it can never be removed.
	idx := -1
	for i, img := range live {
		if img.ID == imageID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return domain.NotFound("photo not found")
	}

	// Apply the delete and every assignment, then commit in one step: nothing
	// is observable until all of it is done. A write failure at this point
	// rolls the whole thing back, leaving the row and every order as they were.
	if r.FailOnWrite != nil {
		return r.FailOnWrite
	}
	next := make([]domain.ItemImage, 0, len(r.images)-1)
	for _, img := range r.images {
		if img.ID == imageID {
			continue
		}
		next = append(next, img)
	}
	for _, set := range compacted {
		for i := range next {
			if next[i].ID == set.ImageID {
				next[i].DisplayOrder = set.DisplayOrder
			}
		}
	}
	r.images = next
	return nil
}

func (r *FakeItemImageRepo) HardDeleteForItem(_ context.Context, itemID string) error {
	if r.Err != nil {
		return r.Err
	}
	if err := r.lock(itemID); err != nil {
		return err
	}
	defer r.unlock(itemID)

	kept := make([]domain.ItemImage, 0, len(r.images))
	for _, img := range r.images {
		if img.ItemID != itemID {
			kept = append(kept, img)
		}
	}
	r.images = kept
	return nil
}

// idsOf returns the ids of the given rows.
func idsOf(images []domain.ItemImage) []string {
	out := make([]string, 0, len(images))
	for _, img := range images {
		out = append(out, img.ID)
	}
	return out
}

// sameIDSet compares two id collections as sets.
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

// forItem returns an item's photos in display order.
func (r *FakeItemImageRepo) forItem(itemID string, includeDeleted bool) []domain.ItemImage {
	out := []domain.ItemImage{}
	for _, img := range r.images {
		if img.ItemID != itemID {
			continue
		}
		if !includeDeleted && r.deleted[img.ID] {
			continue
		}
		out = append(out, img)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayOrder < out[j].DisplayOrder })
	return out
}
