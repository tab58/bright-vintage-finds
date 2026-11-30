package app

import (
	"context"
	"errors"
	"math/rand"
	"reflect"
	"testing"

	"main-api/internal/app/domain"
)

// This file is the T3 test layer on top of the model-based harness in
// harness_test.go: the invariant property tests for every invariant the spec
// names (I-1..I-9), driven from the spec's initial state through the harness,
// plus the harness-soundness tests that pin the delete path's contract so
// T4-T6 can retarget it onto app.DeleteItemImage without the harness silently
// drifting.
//
// The delete path the harness runs today is a simulation of
// app.DeleteItemImage (harness_test.go's applyDeletePhoto note); the legs that
// assert the product's own refusal mapping, logging and HTTP status are not
// asserted here and are reported as gaps rather than faked.

// ---- Harness soundness: the delete path mirrors the spec's order. ----

// TestHarnessDeletePathMirrorsTheSpecOrder pins the contract the harness's
// delete path must keep when T4-T6 replace the simulation with the real use
// case: exactly one row and one object per request, the survivors renumbered
// contiguously in their prior relative order, the object deleted before the row
// write, and the object delete issued once even across the bounded retry.
func TestHarnessDeletePathMirrorsTheSpecOrder(t *testing.T) {
	ctx := context.Background()

	t.Run("a successful delete renumbers the survivors and touches nothing else", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotosAt(id, 0, 1, 2)

		if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: photos[1].ID}); err != nil {
			t.Fatalf("DeletePhoto: %v", err)
		}

		live := h.liveImages(id)
		assertContiguousOrders(t, live)
		if len(live) != 2 {
			t.Fatalf("live rows = %d, want 2", len(live))
		}
		// Relative order is preserved: the order-0 photo stays the cover.
		if live[0].ID != photos[0].ID || live[1].ID != photos[2].ID {
			t.Errorf("survivors = %s, %s; want %s, %s", live[0].ID, live[1].ID, photos[0].ID, photos[2].ID)
		}
		if got := len(h.store.Deleted); got != 1 {
			t.Fatalf("objects deleted = %d (%v), want exactly 1", got, h.store.Deleted)
		}
		if want := "uploads/" + photos[1].UploadKey; h.store.Deleted[0] != want {
			t.Errorf("deleted object = %q, want %q", h.store.Deleted[0], want)
		}
		if got := len(h.images.AllForItem(id)); got != 2 {
			t.Errorf("rows left = %d, want 2 (the deleted row is gone, not soft-deleted)", got)
		}
	})

	t.Run("the object goes before the row write", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		img := h.seedPhotos(id, 1)[0]

		var rowStillLive bool
		h.store.AfterDelete = func(string, string) {
			for _, live := range h.images.LiveForItem(id) {
				if live.ID == img.ID {
					rowStillLive = true
				}
			}
		}
		defer h.clearObjectDeleteHooks()

		if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
			t.Fatalf("DeletePhoto: %v", err)
		}
		if !rowStillLive {
			t.Error("the row was already gone when its object was deleted: ordering is not object-first")
		}
	})

	t.Run("the object delete is issued once even when the row write retries", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 2)
		h.stageConcurrentUploadOnce()
		defer h.clearReReadHooks()

		target := h.liveImages(id)[0]
		if err := h.applyDeletePhoto(ctx, id, target.ID); err != nil {
			t.Fatalf("DeletePhoto with a staged upload: %v", err)
		}
		if got := h.images.HardDeleteAndRenumberCalls; got != 2 {
			t.Errorf("atomic writes = %d, want 2 (one attempt plus one retry)", got)
		}
		if got := len(h.store.Deleted); got != 1 {
			t.Errorf("objects deleted = %d (%v), want 1: the retry must not re-issue the object delete", got, h.store.Deleted)
		}
	})

	t.Run("a failed object delete aborts before any row write", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 2)
		h.store.Err = domain.Unavailable("object storage is unavailable")

		before := ordersOf(h.liveImages(id))
		err := h.applyDeletePhoto(ctx, id, h.liveImages(id)[0].ID)
		if err == nil {
			t.Fatal("a failed object delete returned nil")
		}
		if got := h.images.HardDeleteAndRenumberCalls; got != 0 {
			t.Errorf("atomic writes = %d, want 0 after a failed object delete", got)
		}
		if got := ordersOf(h.liveImages(id)); !reflect.DeepEqual(got, before) {
			t.Errorf("orders = %v, want %v unchanged", got, before)
		}
		if len(h.store.Deleted) != 0 {
			t.Errorf("objects deleted = %v, want none", h.store.Deleted)
		}
	})
}

// TestHarnessApplyCoversEveryGivenAndThenTheRunnerUses is a soundness check on
// the two harness pieces T4-T6 depend on most: the same-photo double delete
// (S-25's shape) and a status move, both of which the randomized runner below
// relies on.
func TestHarnessApplyCoversTheSamePhotoDoubleDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	img := h.seedPhotos(id, 3)[0]

	if err := h.applyDeletePhoto(ctx, id, img.ID); err != nil {
		t.Fatalf("the first delete = %v, want success", err)
	}
	replay := h.applyDeletePhoto(ctx, id, img.ID)
	if replay == nil || domain.KindOf(replay) != domain.KindNotFound {
		t.Fatalf("the replayed delete = %v, want photo not found", replay)
	}
	if got := replay.Error(); got != "photo not found" {
		t.Errorf("replay detail = %q, want %q", got, "photo not found")
	}
	assertContiguousOrders(t, h.liveImages(id))
	assertDeterministicCover(t, h, id)
}

// ---- I-1 and I-2 over random sequences through the harness. ----

// TestI1AndI2HoldThroughTheHarnessUnderRandomMutations applies random sequences
// of the spec's events over one item from the spec's initial state (a live
// draft with a positive photo count) and asserts I-1 (unique, contiguous
// 0..n-1) and I-2 (a deterministic cover, absent at zero photos) after every
// step. The generator extends the harness's own runner with the same-photo
// double delete (S-25's shape), status moves and read-only surface visits.
func TestI1AndI2HoldThroughTheHarnessUnderRandomMutations(t *testing.T) {
	for seed := int64(1); seed <= 10; seed++ {
		t.Run("seed", func(t *testing.T) {
			ctx := context.Background()
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 2)

			rng := rand.New(rand.NewSource(seed))
			for step := 0; step < 60; step++ {
				switch rng.Intn(6) {
				case 0: // E5 UploadPhoto.
					_ = h.Apply(ctx, UploadPhoto{ItemID: id, Key: id + "/up"})
				case 1: // E4 DeletePhoto of a random live row.
					h.deleteRandomLive(ctx, id, rng, false)
				case 2: // E4 DeletePhoto racing an upload that commits under the lock.
					h.deleteRandomLive(ctx, id, rng, true)
				case 3: // Two deletes of the same photo (S-25's shape).
					h.deleteSamePhotoTwice(t, ctx, id, rng)
				case 4: // E6 ChangeStatus.
					_ = h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: randomStatus(rng)})
				case 5: // E12 ViewSurfaces.
					_ = h.Apply(ctx, ViewSurfaces{ItemID: id})
				}

				assertContiguousOrders(t, h.liveImages(id))
				if h.state(id).itemLive {
					assertDeterministicCover(t, h, id)
				}
			}
		})
	}
}

// deleteRandomLive deletes a random live row, optionally staging a concurrent
// upload that commits under the atomic write's lock.
func (h *harness) deleteRandomLive(ctx context.Context, itemID string, rng *rand.Rand, race bool) {
	live := h.liveImages(itemID)
	if len(live) == 0 {
		return
	}
	target := live[rng.Intn(len(live))]
	if race {
		h.stageConcurrentUploadOnce()
	}
	_ = h.applyDeletePhoto(ctx, itemID, target.ID)
	if race {
		h.clearReReadHooks()
	}
}

// deleteSamePhotoTwice issues the same delete twice. On a draft exactly one
// request may succeed and the replay resolves as photo-not-found; on a
// non-draft item both are refused by the draft gate (I-8).
func (h *harness) deleteSamePhotoTwice(t *testing.T, ctx context.Context, itemID string, rng *rand.Rand) {
	t.Helper()
	live := h.liveImages(itemID)
	if len(live) == 0 {
		return
	}
	target := live[rng.Intn(len(live))]
	status := h.state(itemID).item.Status

	first := h.applyDeletePhoto(ctx, itemID, target.ID)
	second := h.applyDeletePhoto(ctx, itemID, target.ID)

	if status != domain.StatusDraft {
		for _, err := range []error{first, second} {
			if err == nil || domain.KindOf(err) != domain.KindConflict {
				t.Fatalf("delete on a %s item = %v, want the draft-gate conflict", status, err)
			}
		}
		return
	}
	if first != nil {
		t.Fatalf("the first delete = %v, want success", first)
	}
	if second == nil || domain.KindOf(second) != domain.KindNotFound {
		t.Fatalf("the replayed delete = %v, want photo not found", second)
	}
	for _, img := range h.liveImages(itemID) {
		if img.ID == target.ID {
			t.Fatal("the target is still live after two deletes")
		}
	}
}

func randomStatus(rng *rand.Rand) domain.Status {
	return []domain.Status{
		domain.StatusDraft, domain.StatusListed, domain.StatusSold, domain.StatusArchived,
	}[rng.Intn(4)]
}

// ---- I-3: the degraded state is permitted, reported and repairable. ----

// TestI3ADegradedPhotoIsObservableAndDoesNotBreakItemDeletion asserts the
// reachable half of I-3 at the surfaces that exist today: a live row whose
// object is gone is not hidden from reads, and a later item delete tolerates
// the already-absent object (S-24). The reported-error instance (S-22, S-37)
// is the use case's mapping and logging, which is T5/T6's.
func TestI3ADegradedPhotoIsObservableAndDoesNotBreakItemDeletion(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	// The degraded state: the row is live, its object is already gone.
	delete(h.store.Objects, "uploads/"+photos[0].UploadKey)

	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if view.ImageCount != 2 {
		t.Errorf("image_count = %d, want 2: a degraded row stays live and observable", view.ImageCount)
	}

	if err := h.app.DeleteItem(ctx, id); err != nil {
		t.Fatalf("DeleteItem with a degraded photo: %v", err)
	}
	if h.state(id).itemLive {
		t.Error("the item is still live after deletion")
	}
	if got := len(h.images.AllForItem(id)); got != 0 {
		t.Errorf("rows left = %d, want 0", got)
	}
}

// ---- I-4: zero photos is valid everywhere and writes no flag. ----

// TestI4ZeroPhotosIsValidOnEverySurfaceAndWritesNoFlag asserts that a
// zero-photo item reads back on every surface with no error and no cover, and
// that removing the last photo writes no persisted "has a photo" field.
func TestI4ZeroPhotosIsValidOnEverySurfaceAndWritesNoFlag(t *testing.T) {
	ctx := context.Background()

	t.Run("a listed zero-photo item reads back on every surface with no cover", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedItem(domain.StatusListed, true)

		view, err := h.app.GetItem(ctx, id)
		if err != nil {
			t.Fatalf("GetItem: %v", err)
		}
		if view.ImageCount != 0 || view.CoverImageURL != nil {
			t.Errorf("admin view = count %d, cover %v; want 0 and no cover", view.ImageCount, view.CoverImageURL)
		}

		list, err := h.app.ListItems(ctx, ItemFilterInput{})
		if err != nil {
			t.Fatalf("ListItems: %v", err)
		}
		if len(list) != 1 || list[0].ImageCount != 0 || list[0].CoverImageURL != nil {
			t.Errorf("inventory list = %+v, want one row with no photos and no cover", list)
		}

		page, err := h.app.Catalog(ctx, domain.CatalogQuery{})
		if err != nil {
			t.Fatalf("Catalog: %v", err)
		}
		if len(page.Items) != 1 || page.Items[0].ImageCount != 0 || page.Items[0].CoverImageURL != nil {
			t.Errorf("catalog = %+v, want one card with no photos and no cover", page.Items)
		}

		images, err := h.app.CatalogImages(ctx, id)
		if err != nil {
			t.Fatalf("CatalogImages on a listed zero-photo item = %v, want an empty list", err)
		}
		if images == nil {
			t.Error("the photo list is nil, want an empty slice")
		}
		if len(images) != 0 {
			t.Errorf("photos = %d, want 0", len(images))
		}
	})

	t.Run("removing the last photo writes no persisted photo flag", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 2)

		before, err := h.items.Get(ctx, id)
		if err != nil {
			t.Fatalf("Get before: %v", err)
		}
		for _, img := range photos {
			if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
				t.Fatalf("DeletePhoto: %v", err)
			}
		}
		after, err := h.items.Get(ctx, id)
		if err != nil {
			t.Fatalf("Get after: %v", err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Errorf("the item row changed when its photos went, so something persisted photo presence:\nbefore %+v\nafter  %+v", before, after)
		}
	})
}

// ---- I-5: a photo row belongs to exactly one item. ----

// TestI5ADeleteNeverRemovesAnotherItemsPhoto asserts that a request naming a
// foreign photo id resolves as photo-not-found and leaves the owning item's row
// untouched, with no storage call — the response is identical to a nonexistent
// id, so nothing about another item leaks.
func TestI5ADeleteNeverRemovesAnotherItemsPhoto(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	foreign, owner := h.seedForeignPhoto("owner/photo", 0)
	target := h.seedDraft()
	h.seedPhotos(target, 1)
	before := len(h.images.AllForItem(owner))

	err := h.Apply(ctx, DeletePhoto{ItemID: target, ImageID: foreign.ID})
	if err == nil || domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("delete of a foreign photo = %v, want photo not found", err)
	}
	if got := err.Error(); got != "photo not found" {
		t.Errorf("detail = %q, want %q", got, "photo not found")
	}
	if got := len(h.images.AllForItem(owner)); got != before {
		t.Errorf("the owning item lost a row: %d then %d", before, got)
	}
	if len(h.store.Deleted) != 0 {
		t.Errorf("objects deleted = %v, want none", h.store.Deleted)
	}
}

// ---- I-6: a confirmed delete is unrecoverable. ----

// TestI6AConfirmedDeleteLeavesNoTombstone asserts there is no undo, trash or
// soft-delete path: the row is absent from the including-deleted read as well
// as the live one, and no later read resurrects it.
func TestI6AConfirmedDeleteLeavesNoTombstone(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: photos[0].ID}); err != nil {
		t.Fatalf("DeletePhoto: %v", err)
	}

	for _, img := range h.images.AllForItem(id) {
		if img.ID == photos[0].ID {
			t.Fatalf("the deleted row survives the including-deleted read: %+v", img)
		}
	}
	for _, img := range h.images.Remaining() {
		if img.ID == photos[0].ID {
			t.Fatal("the deleted row survives in Remaining()")
		}
	}

	views, err := h.app.ListItemImages(ctx, id)
	if err != nil {
		t.Fatalf("ListItemImages: %v", err)
	}
	for _, v := range views {
		if v.Image.ID == photos[0].ID {
			t.Fatal("a read resurrected the deleted photo")
		}
	}
	if len(views) != 1 {
		t.Errorf("photos after the delete = %d, want 1", len(views))
	}
}

// ---- I-7: public photos are gated by listing; zero photos is not a 404. ----

// TestI7PublicPhotosAreGatedByListingAndEmptyAtZeroPhotos asserts both
// directions of I-7: an unlisted or missing item's photos are not served, and a
// listed item with zero photos answers with an empty list rather than 404.
func TestI7PublicPhotosAreGatedByListingAndEmptyAtZeroPhotos(t *testing.T) {
	ctx := context.Background()

	t.Run("an unlisted item's photos stay private", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedItem(domain.StatusDraft, false)
		h.seedPhotos(id, 1)
		if _, err := h.app.CatalogImages(ctx, id); err == nil || domain.KindOf(err) != domain.KindNotFound {
			t.Fatalf("CatalogImages on a draft = %v, want item not found", err)
		}
	})

	t.Run("a listed zero-photo item serves an empty list", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedItem(domain.StatusListed, true)
		images, err := h.app.CatalogImages(ctx, id)
		if err != nil {
			t.Fatalf("CatalogImages on a listed zero-photo item = %v, want an empty list", err)
		}
		if images == nil {
			t.Error("the photo list is nil, want an empty slice")
		}
		if len(images) != 0 {
			t.Errorf("photos = %d, want 0", len(images))
		}
	})

	t.Run("a missing item is not found", func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.app.CatalogImages(ctx, missingItemID); err == nil || domain.KindOf(err) != domain.KindNotFound {
			t.Fatalf("CatalogImages on a missing item = %v, want item not found", err)
		}
	})

	t.Run("a listed item's photos are served", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedItem(domain.StatusListed, true)
		h.seedPhotos(id, 2)
		images, err := h.app.CatalogImages(ctx, id)
		if err != nil {
			t.Fatalf("CatalogImages: %v", err)
		}
		if len(images) != 2 {
			t.Errorf("photos = %d, want 2", len(images))
		}
	})
}

// ---- I-8: no row is removed from an item observed as non-draft. ----

// TestI8NoPhotoRowIsRemovedFromANonDraftItem asserts the rejecting half of I-8:
// for each non-draft status the delete is refused with the draft-gate conflict,
// the rows and objects are untouched, and a draft — fresh or restored — is
// allowed (S-8).
func TestI8NoPhotoRowIsRemovedFromANonDraftItem(t *testing.T) {
	ctx := context.Background()

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(status, true)
			photos := h.seedPhotos(id, 2)

			err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: photos[0].ID})
			if err == nil {
				t.Fatal("a delete on a non-draft item succeeded")
			}
			if got := domain.KindOf(err); got != domain.KindConflict {
				t.Errorf("kind = %d, want KindConflict", got)
			}
			if got := err.Error(); got != domain.MsgPhotoNotDraft {
				t.Errorf("detail = %q, want %q", got, domain.MsgPhotoNotDraft)
			}
			if got := len(h.liveImages(id)); got != 2 {
				t.Errorf("live rows = %d, want both still there", got)
			}
			if len(h.store.Deleted) != 0 {
				t.Errorf("objects deleted = %v, want none", h.store.Deleted)
			}
		})
	}

	t.Run("a draft is allowed whether or not it was ever listed", func(t *testing.T) {
		for _, everListed := range []bool{false, true} {
			h := newHarness(t)
			id := h.seedItem(domain.StatusDraft, everListed)
			img := h.seedPhotos(id, 1)[0]
			if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
				t.Errorf("ever_listed=%v: delete on a draft = %v, want success", everListed, err)
			}
		}
	})
}

// ---- I-9: at most one re-read-and-recompute, and always a definite answer. ----

// TestI9ADeleteRequestEndsWithADefiniteAnswerAfterAtMostOneRetry asserts the
// retry bound through the harness: with no contention one atomic write is
// issued, with one concurrent mutation two, and a set that keeps changing under
// the retry stops at the bound with the stale refusal rather than looping.
func TestI9ADeleteRequestEndsWithADefiniteAnswerAfterAtMostOneRetry(t *testing.T) {
	ctx := context.Background()

	for seed := int64(1); seed <= 9; seed++ {
		t.Run("seed", func(t *testing.T) {
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 3)
			rng := rand.New(rand.NewSource(seed))

			switch seed % 3 {
			case 0: // No contention.
			case 1: // One concurrent mutation, so the single retry succeeds.
				h.stageConcurrentUploadOnce()
			case 2: // The set keeps changing, so the request stops at the bound.
				h.stageConcurrentUploadOnReRead()
			}
			defer h.clearReReadHooks()

			live := h.liveImages(id)
			target := live[rng.Intn(len(live))]

			before := h.images.HardDeleteAndRenumberCalls
			err := h.applyDeletePhoto(ctx, id, target.ID)
			attempts := h.images.HardDeleteAndRenumberCalls - before

			if attempts < 1 || attempts > 2 {
				t.Errorf("atomic write attempts = %d, want 1 or 2 (I-9's bound)", attempts)
			}
			// A definite answer: success or a domain error, never a loop.
			if err != nil {
				var de *domain.Error
				if !errors.As(err, &de) {
					t.Errorf("err = %v (%T), want a domain error", err, err)
				}
			}
			if seed%3 == 2 && !errors.Is(err, domain.ErrStalePhotoSet) {
				t.Errorf("a persistently stale set ended as %v, want the stale refusal", err)
			}
			if seed%3 == 1 && err != nil {
				t.Errorf("one concurrent mutation ended as %v, want the single retry to succeed", err)
			}
		})
	}
}
