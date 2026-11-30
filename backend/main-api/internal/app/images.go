package app

import (
	"context"
	"errors"
	"log/slog"

	"main-api/internal/app/domain"
)

// ListItemImages returns an item's photos with fresh view URLs.
func (a *Application) ListItemImages(ctx context.Context, itemID string) ([]ImageView, error) {
	if a.store == nil {
		return nil, domain.Unavailable("object storage is not configured")
	}
	images, err := a.images.ListForItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	return a.imageViews(ctx, images)
}

// DeleteItemImage permanently deletes one photo of an item.
//
// The step order is binding, so the answer never depends on the input
// combination and a foreign photo id never reveals that it exists elsewhere:
// storage, then the item's liveness, then the photo resolved from the item's
// OWN live sequence, then the draft gate. Only then does the object go and the
// row delete plus renumber commit.
//
// Steps 3 to 6 sit in a loop entered at most twice. The second pass is
// delete_operation.phase = retrying: the one re-read-and-recompute a request is
// allowed when the atomic write reports, under its per-item lock, that the
// item's live photo set changed since this request read it (E13). A second such
// refusal ends the request, so no request loops (I-9, S-37). The object delete
// belongs to the first pass only, so a retry never re-issues it.
func (a *Application) DeleteItemImage(ctx context.Context, itemID, imageID string) error {
	// 1. Without storage there is nothing to delete from. Report unavailability
	//    rather than dereferencing a nil store (S-19a), as the upload and list
	//    paths already do.
	if a.store == nil {
		return domain.Unavailable("object storage is not configured")
	}

	// 2. The item must be live. A missing or soft-deleted item is not found, and
	//    that is decided before the photo is looked up, so a bad photo id cannot
	//    outrank a missing item (S-12, S-18). This read happens once, outside the
	//    loop: the retry re-runs the photo resolution and the gate, not liveness.
	if _, err := a.items.LiveStatusState(ctx, itemID); err != nil {
		return err
	}

	for attempt := 0; ; attempt++ {
		// 3. The photo must be one of THIS item's live photos. Resolving it from
		//    the item's own sequence means an id that is absent, already
		//    hard-deleted, soft-deleted, or owned by another item is simply not
		//    there, and all four read identically as not found — so nothing about
		//    another item leaks (S-13 to S-17). On the retry this read is what
		//    turns a photo a concurrent request removed into that same not-found
		//    (S-25).
		photos, err := a.images.ListForItem(ctx, itemID)
		if err != nil {
			return err
		}
		img, ok := photoByID(photos, imageID)
		if !ok {
			return domain.NotFound("photo not found")
		}

		// 4. The draft-only gate, read after the photo is resolved. Reading it
		//    here is what makes a foreign photo id on a non-draft item not-found
		//    rather than refused (S-17), and what refuses a status change that
		//    committed before this read (S-34).
		state, err := a.items.LiveStatusState(ctx, itemID)
		if err != nil {
			return err
		}
		if err := domain.CanDeletePhoto(state.Status); err != nil {
			return err
		}

		// 5. The object goes first, once, before the first atomic write — and
		//    only on the first pass, so the bounded retry never re-issues it.
		//    Deleting an absent key succeeds, so a partial failure is idempotent
		//    (S-21) and a retry after one re-issues nothing (S-23). A failure here
		//    leaves the row live and every display_order untouched, and is
		//    reported as unavailability (S-20). The stored object can no longer be
		//    located from anything in the system, so the bucket and key are logged
		//    for an operator.
		if attempt == 0 {
			if err := a.store.Delete(ctx, img.UploadBucket, img.UploadKey); err != nil {
				slog.Error("deleting a photo's object failed",
					"bucket", img.UploadBucket, "key", img.UploadKey, "error", err)
				return domain.Unavailable(err.Error())
			}
		}

		// 6. The row delete and the sibling renumber commit together, against the
		//    sequence just read (the snapshot) so the port can refuse a caller
		//    whose input went stale under the lock. The port never reorders on its
		//    own: the assignment is the domain's (D-4).
		compacted, err := domain.CompactDisplayOrder(photos, imageID)
		if err != nil {
			return err
		}
		err = a.images.HardDeleteAndRenumber(ctx, itemID, imageID, photoIDs(photos), compacted)
		if err == nil {
			return nil
		}

		// The atomic write refused the compaction's input as stale: something
		// changed the item's live photo set under the lock. Re-read, recompute
		// and try once more (delete_operation.phase = retrying); a request that is
		// stale again stops here with the pinned 409 rather than looping (I-9,
		// S-37). The refusal is logged because the row survives while its object
		// is already gone — the degraded state of I-3's stale-refusal instance.
		if errors.Is(err, domain.ErrStalePhotoSet) {
			if attempt >= 1 {
				slog.Error("a photo delete stayed stale past its single retry",
					"item_id", itemID, "image_id", imageID, "error", err)
				return err
			}
			continue
		}

		// Any other domain error is a definite answer and keeps its kind. Anything
		// else is unexpected and becomes a detail-free 500-class error; the
		// degraded photo — row alive, object already gone — is reported, not
		// disguised (S-22, I-3).
		var domainErr *domain.Error
		if errors.As(err, &domainErr) {
			return err
		}
		slog.Error("deleting a photo's row failed after its object was removed",
			"item_id", itemID, "image_id", imageID, "error", err)
		return domain.Internal("deleting the photo row failed", err)
	}
}

// photoByID returns the live photo row named by id, if the item has one.
func photoByID(images []domain.ItemImage, id string) (domain.ItemImage, bool) {
	for _, img := range images {
		if img.ID == id {
			return img, true
		}
	}
	return domain.ItemImage{}, false
}

// photoIDs returns the ids of the given rows, the snapshot the atomic write
// compares its under-lock re-read against.
func photoIDs(images []domain.ItemImage) []string {
	out := make([]string, 0, len(images))
	for _, img := range images {
		out = append(out, img.ID)
	}
	return out
}

// UploadItemImage streams a photo into storage and records it against the
// item. The object is written before the row, so a failure leaves an
// unreferenced object rather than a row pointing at nothing.
func (a *Application) UploadItemImage(ctx context.Context, in UploadInput) (domain.ItemImage, error) {
	if a.store == nil {
		return domain.ItemImage{}, domain.Unavailable("object storage is not configured")
	}

	ext, err := domain.ValidateUpload(in.Size, in.ContentType)
	if err != nil {
		return domain.ItemImage{}, err
	}

	// The item must exist before we spend storage on it.
	if _, err := a.items.LiveStatusState(ctx, in.ItemID); err != nil {
		return domain.ItemImage{}, err
	}

	bucket := a.store.Bucket()
	key := domain.ObjectKey(in.ItemID, a.newID(), ext, in.Filename)
	if err := a.store.Upload(ctx, bucket, key, in.Body); err != nil {
		return domain.ItemImage{}, err
	}

	// The count that decides the display order and the insert happen under one
	// per-item lock, so an upload cannot take an order a concurrent delete's
	// renumber is about to give a surviving photo.
	return a.images.AppendForItem(ctx, in.ItemID, domain.NewItemImage{
		ItemID:       in.ItemID,
		UploadBucket: bucket,
		UploadKey:    key,
		Filename:     domain.FilenameOrNil(in.Filename),
		ContentType:  in.ContentType,
	})
}

// imageViews attaches a fresh URL to each photo.
func (a *Application) imageViews(ctx context.Context, images []domain.ItemImage) ([]ImageView, error) {
	out := make([]ImageView, 0, len(images))
	for _, img := range images {
		url, err := a.store.ViewURL(ctx, img.UploadBucket, img.UploadKey, domain.PresignTTL)
		if err != nil {
			return nil, err
		}
		out = append(out, ImageView{Image: img, URL: url})
	}
	return out, nil
}
