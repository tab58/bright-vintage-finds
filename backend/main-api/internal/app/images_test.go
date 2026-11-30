package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"main-api/internal/app/domain"
)

func TestUploadStoresTheObjectThenTheRow(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	item, _ := h.app.CreateItem(ctx, ItemInput{Name: "vase"})

	got, err := h.app.UploadItemImage(ctx, UploadInput{
		ItemID:      item.Item.ID,
		Filename:    "IMG_0001.HEIC.jpg",
		ContentType: "image/jpeg",
		Size:        1024,
		Body:        strings.NewReader("photo bytes"),
	})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}

	wantKey := "items/" + item.Item.ID + "/obj1.jpg"
	if got.UploadKey != wantKey {
		t.Errorf("key = %q, want %q", got.UploadKey, wantKey)
	}
	if got.UploadBucket != "uploads" {
		t.Errorf("bucket = %q, want the configured upload bucket", got.UploadBucket)
	}
	if body := string(h.store.Objects["uploads/"+wantKey]); body != "photo bytes" {
		t.Errorf("stored %q, want the whole body", body)
	}
	if got.DisplayOrder != 0 {
		t.Errorf("display order = %d, want 0 for the first photo", got.DisplayOrder)
	}
	if got.Filename == nil || *got.Filename != "IMG_0001.HEIC.jpg" {
		t.Errorf("filename = %v", got.Filename)
	}

	// The next upload goes after the current last photo.
	second, err := h.app.UploadItemImage(ctx, UploadInput{
		ItemID: item.Item.ID, Filename: "b.png", ContentType: "image/png",
		Size: 10, Body: strings.NewReader("more"),
	})
	if err != nil {
		t.Fatalf("second Upload: %v", err)
	}
	if second.DisplayOrder != 1 {
		t.Errorf("display order = %d, want 1", second.DisplayOrder)
	}
	if !strings.HasSuffix(second.UploadKey, ".png") {
		t.Errorf("key = %q, want the filename's extension", second.UploadKey)
	}
}

func TestUploadRejectsBadPayloads(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name        string
		size        int64
		contentType string
		wantErr     string
		wantKind    domain.Kind
	}{
		{
			name: "over the size cap", size: domain.MaxImageBytes + 1, contentType: "image/jpeg",
			wantErr: "image exceeds 15 MB", wantKind: domain.KindTooLarge,
		},
		{
			name: "a type the shop cannot display", size: 10, contentType: "application/pdf",
			wantErr: `unsupported image type "application/pdf"`, wantKind: domain.KindInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			item, _ := h.app.CreateItem(ctx, ItemInput{Name: "vase"})

			_, err := h.app.UploadItemImage(ctx, UploadInput{
				ItemID: item.Item.ID, Filename: "f", ContentType: tt.contentType,
				Size: tt.size, Body: strings.NewReader("x"),
			})
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if domain.KindOf(err) != tt.wantKind {
				t.Errorf("kind = %d, want %d", domain.KindOf(err), tt.wantKind)
			}
			// Nothing reached the bucket.
			if len(h.store.Objects) != 0 {
				t.Errorf("stored %d objects for a rejected upload", len(h.store.Objects))
			}
		})
	}
}

func TestUploadNeedsTheItemToExist(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	_, err := h.app.UploadItemImage(ctx, UploadInput{
		ItemID: "nope", Filename: "a.jpg", ContentType: "image/jpeg",
		Size: 10, Body: strings.NewReader("x"),
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
	// Storage is not spent on an item that is not there.
	if len(h.store.Objects) != 0 {
		t.Errorf("stored %d objects for an unknown item", len(h.store.Objects))
	}
}

func TestUploadWithoutStorageIsUnavailable(t *testing.T) {
	ctx := context.Background()
	h := newHarnessWithoutStorage(t)
	item, _ := h.app.CreateItem(ctx, ItemInput{Name: "vase"})

	_, err := h.app.UploadItemImage(ctx, UploadInput{
		ItemID: item.Item.ID, Filename: "a.jpg", ContentType: "image/jpeg",
		Size: 10, Body: strings.NewReader("x"),
	})
	if err == nil || err.Error() != "object storage is not configured" {
		t.Fatalf("err = %v, want the storage message", err)
	}
	if domain.KindOf(err) != domain.KindUnavailable {
		t.Errorf("kind = %d, want unavailable", domain.KindOf(err))
	}
}

func TestListImagesReturnsFreshURLsInDisplayOrder(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	item, _ := h.app.CreateItem(ctx, ItemInput{Name: "vase"})
	h.addPhoto(item.Item.ID, "items/v/second.jpg", 1)
	h.addPhoto(item.Item.ID, "items/v/first.jpg", 0)

	got, err := h.app.ListItemImages(ctx, item.Item.ID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("photos = %d, want 2", len(got))
	}
	if got[0].Image.UploadKey != "items/v/first.jpg" {
		t.Errorf("order = %v", got[0].Image.UploadKey)
	}
	if got[0].URL != "https://storage.test/uploads/items/v/first.jpg" {
		t.Errorf("url = %q", got[0].URL)
	}
}

func TestPresignFailureIsReportedNotSwallowed(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	item, _ := h.app.CreateItem(ctx, ItemInput{Name: "vase"})
	h.addPhoto(item.Item.ID, "items/v/a.jpg", 0)
	cause := errors.New("credentials expired")
	h.store.PresignErr = cause

	// A cover URL that cannot be minted is a failure, not a missing cover:
	// silently dropping it would show the owner an item with no photo.
	if _, err := h.app.GetItem(ctx, item.Item.ID); !errors.Is(err, cause) {
		t.Errorf("Get = %v, want the presign failure", err)
	}
	if _, err := h.app.ListItemImages(ctx, item.Item.ID); !errors.Is(err, cause) {
		t.Errorf("List = %v, want the presign failure", err)
	}
}

func TestListItemImagesWithoutStorageIsUnavailable(t *testing.T) {
	ctx := context.Background()
	h := newHarnessWithoutStorage(t)

	// Without storage the photo routes are not even registered, but the use
	// case must still refuse rather than presign against a nil store.
	_, err := h.app.ListItemImages(ctx, "item-1")
	if err == nil {
		t.Fatal("ListItemImages = nil error without storage")
	}
	if domain.KindOf(err) != domain.KindUnavailable {
		t.Errorf("kind = %v, want unavailable", domain.KindOf(err))
	}
}

// ---- DeleteItemImage: the refusal paths. ----
//
// One test per scenario. Every refusal is asserted on the message AND the
// domain kind together, because the kind is what routes/errors.go turns into a
// status and the message is what the client branches on: a test asserting only
// one of the two proves half the contract.

// assertRefusal asserts the error a refused delete must carry.
func assertRefusal(t *testing.T, err error, wantMsg string, wantKind domain.Kind) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want kind %d with detail %q", wantKind, wantMsg)
	}
	if got := err.Error(); got != wantMsg {
		t.Errorf("detail = %q, want %q", got, wantMsg)
	}
	if got := domain.KindOf(err); got != wantKind {
		t.Errorf("kind = %d, want %d (detail %q)", got, wantKind, err.Error())
	}
}

// assertUntouched asserts a refused delete removed nothing: no row went and no
// object was deleted (S-36's single-photo scope on the refusal side, I-5).
func assertUntouched(t *testing.T, h *harness, itemID string, wantRows int) {
	t.Helper()
	if got := len(h.images.AllForItem(itemID)); got != wantRows {
		t.Errorf("photo rows = %d, want %d untouched", got, wantRows)
	}
	if len(h.store.Deleted) != 0 {
		t.Errorf("objects deleted = %v, want none", h.store.Deleted)
	}
}

// TestDeleteItemImageRefusesEveryNonDraftStatus asserts S-9, S-10 and S-11:
// a listed, sold or archived item refuses the delete with the draft-only
// conflict and changes nothing. This is the API standing alone (N-3),
// independent of the affordance the client hides.
func TestDeleteItemImageRefusesEveryNonDraftStatus(t *testing.T) {
	ctx := context.Background()

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(status, true)
			photos := h.seedPhotos(id, 2)

			err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
			assertRefusal(t, err, domain.MsgPhotoNotDraft, domain.KindConflict)
			assertUntouched(t, h, id, 2)
			if got := ordersOf(h.liveImages(id)); got[0] != 0 || got[1] != 1 {
				t.Errorf("orders = %v, want them unchanged", got)
			}
		})
	}
}

// TestDeleteItemImagePassesTheGateForAnyDraft asserts S-8: the gate is
// status = draft alone, so a draft that was once listed and unlisted passes it
// exactly as a fresh draft does — it is deliberately not domain.CanDelete, which
// would refuse the restored draft. The deletion itself is now asserted too, and
// it leaves the item live and a draft.
func TestDeleteItemImagePassesTheGateForAnyDraft(t *testing.T) {
	ctx := context.Background()

	for _, everListed := range []bool{false, true} {
		t.Run("ever_listed="+map[bool]string{false: "never", true: "ever"}[everListed], func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(domain.StatusDraft, everListed)
			img := h.seedPhotos(id, 1)[0]

			err := h.app.DeleteItemImage(ctx, id, img.ID)
			// The draft gate must not be what refused this request.
			if errors.Is(err, domain.ErrConflict) {
				t.Fatalf("a draft was refused by the gate: %v", err)
			}
			if err != nil {
				t.Fatalf("deleting a draft's only photo: %v", err)
			}
			// S-8's TRANSITION half: the photo and its object go, and the item
			// stays live and a draft (S-7's shape at one photo).
			if got := len(h.images.AllForItem(id)); got != 0 {
				t.Errorf("rows = %d, want the photo deleted", got)
			}
			if got := len(h.store.Deleted); got != 1 {
				t.Errorf("objects deleted = %v, want exactly the one photo's object", h.store.Deleted)
			}
			m := h.state(id)
			if !m.itemLive || m.item.Status != domain.StatusDraft {
				t.Errorf("item = live %v status %q, want a live draft", m.itemLive, m.item.Status)
			}
		})
	}
}

// TestDeleteItemImageResolvesLivenessFirst asserts S-12 and S-18: a missing or
// soft-deleted item is not found with the item-not-found detail, and that is
// decided before any photo is looked up or storage is touched — so a bad photo
// id cannot outrank a missing item.
func TestDeleteItemImageResolvesLivenessFirst(t *testing.T) {
	ctx := context.Background()

	t.Run("a missing item id", func(t *testing.T) {
		h := newHarness(t)
		foreign, owner := h.seedForeignPhoto("owner/photo", 0)

		err := h.app.DeleteItemImage(ctx, missingItemID, foreign.ID)
		assertRefusal(t, err, "item not found", domain.KindNotFound)
		// No photo lookup ran, so nothing about the foreign id was read.
		if got := h.images.ListForItemCalls; got != 0 {
			t.Errorf("photo lookups = %d, want 0 before the item is resolved", got)
		}
		if got := len(h.images.AllForItem(owner)); got != 1 {
			t.Errorf("the foreign owner's rows = %d, want its 1 untouched", got)
		}
	})

	t.Run("a soft-deleted item", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedSoftDeletedItem()
		h.seedPhotos(id, 1)

		err := h.app.DeleteItemImage(ctx, id, "any")
		assertRefusal(t, err, "item not found", domain.KindNotFound)
		if got := h.images.ListForItemCalls; got != 0 {
			t.Errorf("photo lookups = %d, want 0 before the item is resolved", got)
		}
		assertUntouched(t, h, id, 1)
	})
}

// TestDeleteItemImageResolvesThePhotoFromTheItemsOwnSequence asserts S-13 to
// S-17: an id that is not one of the item's own live photos reads as photo not
// found, whatever the reason — never created, already deleted, a soft-deleted
// row, or another item's row. Every case gives the identical response, so
// nothing about another item leaks, and the check order means a foreign id on a
// non-draft item is not-found rather than refused.
func TestDeleteItemImageResolvesThePhotoFromTheItemsOwnSequence(t *testing.T) {
	ctx := context.Background()

	t.Run("S-13 an id that names no row", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 1)

		err := h.app.DeleteItemImage(ctx, id, "img-never-created")
		assertRefusal(t, err, "photo not found", domain.KindNotFound)
		assertUntouched(t, h, id, 1)
	})

	t.Run("S-14 replaying a completed delete", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 2)

		// The row goes as a previous completed delete would have left it: the
		// hard delete and the renumber, applied directly to the repository.
		compacted, cerr := domain.CompactDisplayOrder(h.liveImages(id), photos[0].ID)
		if cerr != nil {
			t.Fatalf("CompactDisplayOrder: %v", cerr)
		}
		if err := h.images.HardDeleteAndRenumber(ctx, id, photos[0].ID, idsOfImages(h.liveImages(id)), compacted); err != nil {
			t.Fatalf("staging the earlier delete: %v", err)
		}

		err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
		assertRefusal(t, err, "photo not found", domain.KindNotFound)
		// The replay removed nothing further; the survivor is still there.
		assertUntouched(t, h, id, 1)
	})

	t.Run("S-15 a soft-deleted row is not resolved", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		gone := h.seedSoftDeletedPhoto(id, id+"/gone", 0)
		h.seedPhotos(id, 1)

		// The row exists in full but the delete path reads live rows only, so it
		// is invisible here — unlike the item-delete path's including-deleted read.
		if got := len(h.images.AllForItem(id)); got != 2 {
			t.Fatalf("rows = %d, want the soft-deleted row plus the live one", got)
		}
		err := h.app.DeleteItemImage(ctx, id, gone.ID)
		assertRefusal(t, err, "photo not found", domain.KindNotFound)
		assertUntouched(t, h, id, 2)
	})

	t.Run("S-16 another item's photo is not deleted", func(t *testing.T) {
		h := newHarness(t)
		foreign, owner := h.seedForeignPhoto("owner/photo", 0)
		target := h.seedDraft()
		h.seedPhotos(target, 1)

		err := h.app.DeleteItemImage(ctx, target, foreign.ID)
		assertRefusal(t, err, "photo not found", domain.KindNotFound)
		// I-5 asserted directly: the foreign row survives and its object stays.
		if got := len(h.images.AllForItem(owner)); got != 1 {
			t.Errorf("the owning item's rows = %d, want its 1 untouched", got)
		}
		for _, img := range h.images.AllForItem(owner) {
			if img.ID != foreign.ID {
				t.Errorf("the owning item's row changed: %+v", img)
			}
		}
		assertUntouched(t, h, target, 1)
	})

	t.Run("S-17 a foreign photo on a non-draft item is not-found, not refused", func(t *testing.T) {
		h := newHarness(t)
		foreign, _ := h.seedForeignPhoto("owner/photo", 0)
		listed := h.seedItem(domain.StatusListed, true)

		err := h.app.DeleteItemImage(ctx, listed, foreign.ID)
		// The check-order pin: were the gate read first this would be a 409.
		assertRefusal(t, err, "photo not found", domain.KindNotFound)
		assertUntouched(t, h, listed, 0)
	})
}

// TestDeleteItemImageWithoutStorageIsUnavailable asserts S-19a: with no store
// configured the use case reports unavailability rather than dereferencing a
// nil store, and neither repository is consulted. The HTTP surface for the same
// condition (the route is not registered) is the route task's.
func TestDeleteItemImageWithoutStorageIsUnavailable(t *testing.T) {
	ctx := context.Background()
	h := newHarnessWithoutStorage(t)
	id := h.seedDraft()
	h.seedPhotos(id, 1)

	// Sentinels prove nothing reached the repositories: a consult would surface
	// these instead of the storage message.
	cause := errors.New("repository consulted without a store")
	h.items.Err, h.images.Err = cause, cause

	err := h.app.DeleteItemImage(ctx, id, "any")
	if err == nil || err.Error() != "object storage is not configured" {
		t.Fatalf("err = %v, want the storage message", err)
	}
	if domain.KindOf(err) != domain.KindUnavailable {
		t.Errorf("kind = %d, want unavailable", domain.KindOf(err))
	}
	if got := h.images.ListForItemCalls; got != 0 {
		t.Errorf("photo lookups = %d, want 0", got)
	}
}

// TestDeleteItemImageRefusesAStatusThatCommittedBeforeTheGateRead asserts S-34:
// with the status move already committed, the delete's gate read observes
// non-draft and refuses with the same 409 the listed case gives. This is S-9's
// outcome with the two requests' order fixed, so it is deterministic.
func TestDeleteItemImageRefusesAStatusThatCommittedBeforeTheGateRead(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	// E6 ChangeStatus commits first.
	if err := h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: domain.StatusListed}); err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}

	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertRefusal(t, err, domain.MsgPhotoNotDraft, domain.KindConflict)
	if len(h.store.Deleted) != 0 {
		t.Errorf("objects deleted = %v, want no storage call", h.store.Deleted)
	}
	assertUntouched(t, h, id, 2)
}

// TestI8NoPhotoRowIsRemovedWhenTheGateReadObservedNonDraft asserts I-8 directly
// on the use case: for every non-draft status no row is removed and no object
// deleted. The accepted check-then-act race with a concurrent status change is
// stated as a property in the invariant, not asserted here.
func TestI8NoPhotoRowIsRemovedWhenTheGateReadObservedNonDraft(t *testing.T) {
	ctx := context.Background()

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(status, true)
			h.seedPhotos(id, 3)

			before := len(h.images.AllForItem(id))
			if err := h.app.DeleteItemImage(ctx, id, h.liveImages(id)[0].ID); err == nil {
				t.Fatal("a delete on a non-draft item succeeded")
			}
			assertUntouched(t, h, id, before)
		})
	}
}

// TestS36NoRequestRemovesMoreThanTheOnePhotoItNames asserts S-36: exactly one
// row and one object per request. A refusal removes nothing, and a success
// removes exactly the named photo — never a sibling, whatever the input.
func TestS36NoRequestRemovesMoreThanTheOnePhotoItNames(t *testing.T) {
	ctx := context.Background()

	t.Run("a refused request removes nothing", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedItem(domain.StatusListed, true)
		h.seedPhotos(id, 3)

		for _, imageID := range []string{"img-never-created", h.liveImages(id)[0].ID} {
			_ = h.app.DeleteItemImage(ctx, id, imageID)
		}
		if got := len(h.images.AllForItem(id)); got != 3 {
			t.Errorf("rows = %d, want all 3 still there", got)
		}
		if len(h.store.Deleted) != 0 {
			t.Errorf("objects deleted = %v, want none", h.store.Deleted)
		}
	})

	t.Run("a success removes exactly the named photo", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 3)

		if err := h.app.DeleteItemImage(ctx, id, photos[1].ID); err != nil {
			t.Fatalf("DeleteItemImage: %v", err)
		}
		live := h.liveImages(id)
		if len(live) != 2 {
			t.Fatalf("rows = %d, want the two survivors", len(live))
		}
		for _, img := range live {
			if img.ID == photos[1].ID {
				t.Error("the named photo is still live")
			}
		}
		if got := len(h.store.Deleted); got != 1 {
			t.Errorf("objects deleted = %d (%v), want exactly the named photo's object", got, h.store.Deleted)
		}
		if want := "uploads/" + photos[1].UploadKey; h.store.Deleted[0] != want {
			t.Errorf("deleted object = %q, want %q", h.store.Deleted[0], want)
		}
		assertContiguousOrders(t, h.liveImages(id))
	})
}

// ---- DeleteItemImage: the successful delete (S-3, S-5, S-5a, S-6, S-7). ----
//
// The object goes first, then the row delete and the sibling renumber commit
// together against the sequence just read. The survivors keep their relative
// order and end gap-free, so the cover is the unique live row at order 0 on
// every surface that shows one (N-2).

// deletePhotoOfOrder deletes the live photo at the given display order and
// returns the post-delete live rows.
func deletePhotoOfOrder(t *testing.T, h *harness, itemID string, order int) []domain.ItemImage {
	t.Helper()
	for _, img := range h.liveImages(itemID) {
		if img.DisplayOrder == order {
			if err := h.app.DeleteItemImage(context.Background(), itemID, img.ID); err != nil {
				t.Fatalf("DeleteItemImage(order %d): %v", order, err)
			}
			return h.liveImages(itemID)
		}
	}
	t.Fatalf("no live photo at display_order %d", order)
	return nil
}

// TestS3ConfirmingDeletesExactlyTheCapturedPhoto asserts S-3: one request, one
// S3 object delete, one row gone, every other photo untouched, and the
// survivors renumbered 0..n-2 in their prior relative order.
func TestS3ConfirmingDeletesExactlyTheCapturedPhoto(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)

	if err := h.app.DeleteItemImage(ctx, id, photos[1].ID); err != nil {
		t.Fatalf("DeleteItemImage: %v", err)
	}

	// Exactly one object, of the captured photo.
	if len(h.store.Deleted) != 1 || h.store.Deleted[0] != "uploads/"+photos[1].UploadKey {
		t.Fatalf("objects deleted = %v, want exactly %q", h.store.Deleted, "uploads/"+photos[1].UploadKey)
	}
	// The deleted row is gone; every other row is byte-identical, order aside.
	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("live rows = %d, want 2", len(live))
	}
	if live[0].ID != photos[0].ID || live[1].ID != photos[2].ID {
		t.Errorf("survivors = %s, %s; want %s, %s in prior order", live[0].ID, live[1].ID, photos[0].ID, photos[2].ID)
	}
	for _, img := range live {
		if img.ID == photos[1].ID {
			t.Fatal("the captured photo is still live")
		}
	}
	assertContiguousOrders(t, live)
	assertDeterministicCover(t, h, id)
}

// TestS5DeletingANonCoverPhotoRenumbersTheGapAway asserts S-5: deleting the
// order-1 photo of {0,1,2} leaves the survivors at 0 and 1, and the order-0
// photo — the cover — is unchanged.
func TestS5DeletingANonCoverPhotoRenumbersTheGapAway(t *testing.T) {
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)

	live := deletePhotoOfOrder(t, h, id, 1)
	assertContiguousOrders(t, live)
	if len(live) != 2 || live[0].ID != photos[0].ID || live[1].ID != photos[2].ID {
		t.Fatalf("survivors = %v, want the order-0 and order-2 photos", ordersOf(live))
	}
	cover, ok := domain.Cover(live)
	if !ok || cover.ID != photos[0].ID {
		t.Errorf("cover = %v, want the photo formerly at order 0", cover.ID)
	}
	assertDeterministicCover(t, h, id)
}

// TestS5aDeletingTheMaximumOrderPhotoLeavesTheOthersUntouched asserts S-5a: the
// empty-decrement boundary. Deleting the order-2 photo changes no sibling's
// display_order — the survivors already sit at 0 and 1 — and the cover is still
// the order-0 photo.
func TestS5aDeletingTheMaximumOrderPhotoLeavesTheOthersUntouched(t *testing.T) {
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)

	live := deletePhotoOfOrder(t, h, id, 2)
	if len(live) != 2 {
		t.Fatalf("live rows = %d, want 2", len(live))
	}
	// The survivors' orders are exactly what they were: 0 and 1, unchanged.
	if live[0].DisplayOrder != 0 || live[1].DisplayOrder != 1 {
		t.Errorf("survivor orders = %v, want 0, 1 unchanged", ordersOf(live))
	}
	if live[0].ID != photos[0].ID || live[1].ID != photos[1].ID {
		t.Errorf("survivors changed: %s, %s", live[0].ID, live[1].ID)
	}
	assertContiguousOrders(t, live)
	assertDeterministicCover(t, h, id)
}

// TestS6DeletingTheCoverPromotesTheNextPhoto asserts S-6: deleting the order-0
// cover renumbers the survivors to 0 and 1, the photo formerly at order 1
// becomes the cover, and every surface that shows a cover shows the new one
// (N-2) across both the detail photo list and the item view's cover URL.
func TestS6DeletingTheCoverPromotesTheNextPhoto(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)

	live := deletePhotoOfOrder(t, h, id, 0)
	assertContiguousOrders(t, live)
	cover, ok := domain.Cover(live)
	if !ok || cover.ID != photos[1].ID {
		t.Fatalf("cover = %v, want the photo formerly at order 1", cover.ID)
	}

	// The detail photo list: the deleted id is absent and the order is intact.
	views, err := h.app.ListItemImages(ctx, id)
	if err != nil {
		t.Fatalf("ListItemImages: %v", err)
	}
	if len(views) != 2 || views[0].Image.ID != photos[1].ID {
		t.Errorf("detail strip = %+v, want the promoted cover first", views)
	}
	// The item view's cover_image_url now presigns the promoted cover (N-2).
	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	wantURL := "https://storage.test/uploads/" + photos[1].UploadKey
	if view.CoverImageURL == nil || *view.CoverImageURL != wantURL {
		t.Errorf("cover url = %v, want %q", view.CoverImageURL, wantURL)
	}
	if view.ImageCount != 2 {
		t.Errorf("image_count = %d, want 2", view.ImageCount)
	}
	assertDeterministicCover(t, h, id)
}

// TestS7DeletingTheOnlyPhotoLeavesZeroWhichIsValid asserts S-7: the last photo
// goes, image_count is 0, the item stays live and a draft, and no persisted
// "has photo" flag changes — the stored item row is byte-identical.
func TestS7DeletingTheOnlyPhotoLeavesZeroWhichIsValid(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	img := h.seedPhotos(id, 1)[0]

	before, err := h.items.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get before: %v", err)
	}
	if err := h.app.DeleteItemImage(ctx, id, img.ID); err != nil {
		t.Fatalf("DeleteItemImage: %v", err)
	}

	if got := len(h.liveImages(id)); got != 0 {
		t.Errorf("live rows = %d, want 0", got)
	}
	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("Get after: %v", err)
	}
	if view.ImageCount != 0 || view.CoverImageURL != nil {
		t.Errorf("view = count %d cover %v, want 0 and no cover", view.ImageCount, view.CoverImageURL)
	}
	m := h.state(id)
	if !m.itemLive || m.item.Status != domain.StatusDraft {
		t.Errorf("item = live %v status %q, want a live draft", m.itemLive, m.item.Status)
	}
	after, err := h.items.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get after: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the item row changed when its last photo went:\nbefore %+v\nafter  %+v", before, after)
	}
	assertDeterministicCover(t, h, id)
}

// ---- DeleteItemImage: the accepted failure states (S-20 to S-24). ----

// logRecord is one captured slog record, flattened for assertion.
type logRecord struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

// captureLogs redirects the default logger to an in-memory handler for the
// duration of the test and returns a reader for the captured records. The
// package has no t.Parallel tests, so mutating the global default here cannot
// race another test.
func captureLogs(t *testing.T) func() []logRecord {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return func() []logRecord {
		var out []logRecord
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			if line == "" {
				continue
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				t.Fatalf("log line %q is not JSON: %v", line, err)
			}
			rec := logRecord{msg: raw["msg"].(string), attrs: map[string]any{}}
			for k, v := range raw {
				if k != "msg" && k != "level" && k != "time" {
					rec.attrs[k] = v
				}
			}
			out = append(out, rec)
		}
		return out
	}
}

// TestS20AFailedObjectDeleteAbortsTheWholeDelete asserts S-20: when the object
// delete fails, the request reports unavailability (503-kind), the row stays
// live with every display_order unchanged, and an error log names the bucket and
// key so an operator can locate the object by hand.
func TestS20AFailedObjectDeleteAbortsTheWholeDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	readLogs := captureLogs(t)

	h.store.Err = domain.Unavailable("object storage is unavailable")

	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertRefusal(t, err, "object storage is unavailable", domain.KindUnavailable)

	// The row is live and every order is unchanged; nothing reached the write.
	if got := len(h.images.AllForItem(id)); got != 2 {
		t.Errorf("rows = %d, want both still live", got)
	}
	if got := ordersOf(h.liveImages(id)); got[0] != 0 || got[1] != 1 {
		t.Errorf("orders = %v, want 0, 1 unchanged", got)
	}
	if h.images.HardDeleteAndRenumberCalls != 0 {
		t.Errorf("atomic writes = %d, want 0 after a failed object delete", h.images.HardDeleteAndRenumberCalls)
	}

	// The log names the bucket and key of the photo whose object is now stranded.
	records := readLogs()
	if len(records) != 1 {
		t.Fatalf("log records = %d (%+v), want exactly one", len(records), records)
	}
	rec := records[0]
	if rec.attrs["bucket"] != photos[0].UploadBucket {
		t.Errorf("logged bucket = %v, want %q", rec.attrs["bucket"], photos[0].UploadBucket)
	}
	if rec.attrs["key"] != photos[0].UploadKey {
		t.Errorf("logged key = %v, want %q", rec.attrs["key"], photos[0].UploadKey)
	}
}

// TestS21AMissingObjectDoesNotFailTheDelete asserts S-21: deleting a photo whose
// object is already absent is success, because S3 DeleteObject of a missing key
// does not error — the row delete and renumber proceed.
func TestS21AMissingObjectDoesNotFailTheDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	// The object is already gone, as a partial failure's row write would leave it.
	delete(h.store.Objects, "uploads/"+photos[0].UploadKey)

	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
		t.Fatalf("deleting a photo with an absent object: %v", err)
	}
	if got := len(h.images.AllForItem(id)); got != 1 {
		t.Errorf("rows = %d, want the survivor only", got)
	}
	assertContiguousOrders(t, h.liveImages(id))
	assertDeterministicCover(t, h, id)
}

// TestS22ARowFailureAfterTheObjectIsGoneIsReportedNotDisguised asserts S-22 and
// names I-3's instance for this task: when the row write fails after the object
// has gone, the request is a detail-free 500-class error, the row stays live
// with every display_order unchanged, the object is absent (the degraded state),
// and a log names the item and image id so the degraded photo can be found.
func TestS22ARowFailureAfterTheObjectIsGoneIsReportedNotDisguised(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	readLogs := captureLogs(t)

	// The object delete succeeds; the row transaction does not commit.
	h.images.FailOnWrite = errors.New("deadlock detected")

	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	if err == nil {
		t.Fatal("a failed row write returned nil")
	}
	if got := domain.KindOf(err); got != domain.KindInternal {
		t.Errorf("kind = %d, want the 500-class KindInternal (detail %q)", got, err)
	}

	// P.row_state = live, every display_order unchanged, P.object_state = absent.
	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("rows = %d, want both still live", len(live))
	}
	if live[0].DisplayOrder != 0 || live[1].DisplayOrder != 1 {
		t.Errorf("orders = %v, want 0, 1 unchanged", ordersOf(live))
	}
	if _, ok := h.store.Objects["uploads/"+photos[0].UploadKey]; ok {
		t.Error("the object is still present, want it already deleted: the degraded state I-3 permits")
	}
	// The degraded row is observable, not hidden (I-3's requirement).
	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if view.ImageCount != 2 {
		t.Errorf("image_count = %d, want 2: the degraded row stays live", view.ImageCount)
	}

	records := readLogs()
	if len(records) != 1 {
		t.Fatalf("log records = %d (%+v), want exactly one", len(records), records)
	}
	if records[0].attrs["item_id"] != id {
		t.Errorf("logged item_id = %v, want %q", records[0].attrs["item_id"], id)
	}
	if records[0].attrs["image_id"] != photos[0].ID {
		t.Errorf("logged image_id = %v, want %q", records[0].attrs["image_id"], photos[0].ID)
	}
}

// TestS23RetryingAfterARowFailureCompletesTheDelete asserts S-23: retrying the
// exact S-22 state completes, because the object delete of an already-absent key
// succeeds, and the item ends gap-free.
func TestS23RetryingAfterARowFailureCompletesTheDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)

	// Leave the S-22 state: P's object gone, P's row live, orders unchanged.
	h.images.FailOnWrite = errors.New("deadlock detected")
	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); domain.KindOf(err) != domain.KindInternal {
		t.Fatalf("staging the row failure = %v, want the 500-class error", err)
	}
	h.images.FailOnWrite = nil

	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
		t.Fatalf("retrying after a row failure: %v", err)
	}
	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("live rows = %d, want the two survivors", len(live))
	}
	assertContiguousOrders(t, live)
	assertDeterministicCover(t, h, id)
}

// TestI6TheRealDeleteLeavesNoTombstone asserts I-6 on the real success path
// (T3 asserts the same invariant through the harness simulation): the row is
// absent from the including-deleted read as well as the live one, and no later
// read resurrects it.
func TestI6TheRealDeleteLeavesNoTombstone(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
		t.Fatalf("DeleteItemImage: %v", err)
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
}

// ---- DeleteItemImage: the stale-snapshot refusal and its retry bound (T6). ----
//
// S-25 to S-28 and S-37, driven through the real use case over the harness's
// scripted injection hooks. The interleavings are staged deterministically — a
// hook commits a concurrent mutation at a named point in the request — so no
// test here races goroutines or depends on scheduler timing. I-9 is asserted by
// counting the atomic writes the fake repo observed: at most two per request,
// never three.

// raceStage is one of the points at which a concurrent mutation can be staged
// inside a delete request. Each stage fires exactly once, so the request's
// single permitted retry then sees a stable set (S-27, S-28).
type raceStage struct {
	name  string
	stage func(h *harness, itemID string)
	clear func(h *harness)
}

// deleteRaceStages are the three staged points the spec names for a delete
// racing an upload: before the delete's object delete, between that object
// delete and the row write, and inside the atomic write's per-item lock.
func deleteRaceStages() []raceStage {
	return []raceStage{
		{
			name: "before the delete's object delete",
			stage: func(h *harness, itemID string) {
				h.stageOnObjectDelete(true, func() { h.stageConcurrentUploadOnce() })
			},
			clear: func(h *harness) { h.clearObjectDeleteHooks(); h.clearReReadHooks() },
		},
		{
			name: "between the object delete and the row write",
			stage: func(h *harness, itemID string) {
				h.stageOnObjectDelete(false, func() { h.stageConcurrentUploadOnce() })
			},
			clear: func(h *harness) { h.clearObjectDeleteHooks(); h.clearReReadHooks() },
		},
		{
			name: "inside the atomic write's per-item lock",
			stage: func(h *harness, itemID string) {
				h.stageConcurrentUploadOnce()
			},
			clear: func(h *harness) { h.clearReReadHooks() },
		},
	}
}

// TestT6S25TwoDevicesDeleteTheSamePhoto asserts S-25: two deletes of one photo
// yield at most one success and one 404 with the photo-not-found detail, exactly
// one row removal and one renumber, and a contiguous final sequence with a
// unique cover. The loser learns the photo is gone rather than assuming its
// request did it.
func TestT6S25TwoDevicesDeleteTheSamePhoto(t *testing.T) {
	ctx := context.Background()

	t.Run("the second request resolves from its own photo resolution", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 3)
		target := photos[1]

		if err := h.app.DeleteItemImage(ctx, id, target.ID); err != nil {
			t.Fatalf("the first delete = %v, want success", err)
		}
		replay := h.app.DeleteItemImage(ctx, id, target.ID)
		assertRefusal(t, replay, "photo not found", domain.KindNotFound)

		// Exactly one row removal and one renumber took effect: one object gone,
		// the survivors at 0..n-2 in their prior relative order.
		if got := len(h.store.Deleted); got != 1 {
			t.Errorf("objects deleted = %d (%v), want exactly one", got, h.store.Deleted)
		}
		live := h.liveImages(id)
		if len(live) != 2 || live[0].ID != photos[0].ID || live[1].ID != photos[2].ID {
			t.Fatalf("live = %+v, want the two survivors unchanged in relative order", live)
		}
		assertContiguousOrders(t, live) // I-1
		assertDeterministicCover(t, h, id)
	})

	t.Run("the second request loses the race under the atomic write's lock", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 3)
		target := photos[1]

		// Another device's delete commits just before this request takes its lock,
		// so this request's snapshot of the live photo set is stale under the
		// write (E13, outcome 2). The competing delete is a real
		// delete-and-renumber, so it leaves a faithful contiguous sequence — this
		// is what a second device's completed request actually produces.
		stageConcurrentDeleteOf(h, target.ID)
		defer func() { h.images.OnHardDeleteAndRenumber = nil }()

		err := h.app.DeleteItemImage(ctx, id, target.ID)
		assertRefusal(t, err, "photo not found", domain.KindNotFound)

		// The target is gone (removed by the other device, not this request) and
		// the sequence the owner can see is contiguous: this request's retry
		// re-read, found the target absent and removed nothing of its own.
		if _, ok := findImage(h.liveImages(id), target.ID); ok {
			t.Error("the target is still live after the other device removed it")
		}
		assertContiguousOrders(t, h.liveImages(id)) // I-1
		assertDeterministicCover(t, h, id)
		// Two atomic writes in total: the staged competing delete, plus this
		// request's single attempt. A per-request retry here would make three.
		if got := h.images.HardDeleteAndRenumberCalls; got != 2 {
			t.Errorf("atomic writes = %d, want 2 (the competing delete plus one attempt, no retry)", got)
		}
	})
}

// stageConcurrentDeleteOf stages another device's completed delete of the named
// photo. It fires on entering this request's atomic write — before that write
// takes its per-item lock — performs a real delete-and-renumber for the
// competing request, and uninstalls itself immediately so the recursion is one
// level deep. The caller's snapshot is then stale under the lock, and its retry
// re-read finds the target gone: S-25's E13-outcome-2 branch.
func stageConcurrentDeleteOf(h *harness, targetID string) {
	h.images.OnHardDeleteAndRenumber = func(itemID, _ string) {
		h.images.OnHardDeleteAndRenumber = nil
		photos := h.images.LiveForItem(itemID)
		compacted, err := domain.CompactDisplayOrder(photos, targetID)
		if err != nil {
			return
		}
		_ = h.images.HardDeleteAndRenumber(context.Background(), itemID, targetID, idsOfImages(photos), compacted)
	}
}

// TestT6S26TwoDevicesDeleteDifferentPhotosOfOneDraft asserts S-26: two deletes
// of different photos of one draft lose nothing and half-apply nothing — the
// final live set is one row at display_order 0 and it is the cover — and a
// request whose compaction input goes stale re-reads and recomputes once rather
// than writing a stale sequence.
func TestT6S26TwoDevicesDeleteDifferentPhotosOfOneDraft(t *testing.T) {
	ctx := context.Background()

	t.Run("the two deletes leave exactly one row at order 0", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 3)

		if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
			t.Fatalf("deleting order 0: %v", err)
		}
		if err := h.app.DeleteItemImage(ctx, id, photos[1].ID); err != nil {
			t.Fatalf("deleting order 1: %v", err)
		}

		live := h.liveImages(id)
		if len(live) != 1 || live[0].ID != photos[2].ID || live[0].DisplayOrder != 0 {
			t.Fatalf("live = %+v, want exactly the former order-2 photo at order 0", live)
		}
		cover, ok := domain.Cover(live)
		if !ok || cover.ID != photos[2].ID {
			t.Errorf("cover = %q, want the surviving row", cover.ID)
		}
		assertContiguousOrders(t, live) // I-1
		assertDeterministicCover(t, h, id)
	})

	t.Run("a stale compaction input is re-read and recomputed exactly once", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		photos := h.seedPhotos(id, 3)

		// A concurrent upload commits under the first request's lock, so its
		// compaction input is stale and it retries once (E13 → delete_operation
		// .phase = retrying) before succeeding.
		h.stageConcurrentUploadOnce()
		defer h.clearReReadHooks()

		if err := h.app.DeleteItemImage(ctx, id, photos[1].ID); err != nil {
			t.Fatalf("DeleteItemImage with a stale first attempt: %v", err)
		}
		if got := h.images.HardDeleteAndRenumberCalls; got != 2 {
			t.Errorf("atomic writes = %d, want 2 (one attempt plus one retry)", got)
		}
		assertContiguousOrders(t, h.liveImages(id)) // I-1
		assertDeterministicCover(t, h, id)
	})
}

// TestT6S27ADeleteRacesAnUploadOnTheSameItem asserts S-27 at each staged point:
// both the delete and the upload succeed (the delete possibly after one bounded
// re-read-and-recompute), the final live display_order values are exactly
// 0..n-1 with the unique row at display_order 0 as the cover, and repeated reads
// return the same cover.
func TestT6S27ADeleteRacesAnUploadOnTheSameItem(t *testing.T) {
	ctx := context.Background()

	for _, stage := range deleteRaceStages() {
		t.Run(stage.name, func(t *testing.T) {
			h := newHarness(t)
			id := h.seedDraft()
			photos := h.seedPhotos(id, 2)
			stage.stage(h, id)
			defer stage.clear(h)

			if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
				t.Fatalf("DeleteItemImage racing an upload: %v", err)
			}

			// The upload's row is there and the delete's target is gone: 2 - 1 + 1.
			live := h.liveImages(id)
			if len(live) != 2 {
				t.Fatalf("live rows = %d (%+v), want 2: the survivor plus the raced upload", len(live), live)
			}
			assertContiguousOrders(t, live) // I-1: exactly 0..n-1
			cover, ok := domain.Cover(live)
			if !ok {
				t.Fatal("no cover after the race")
			}
			atMin := 0
			for _, img := range live {
				if img.DisplayOrder == cover.DisplayOrder {
					atMin++
				}
			}
			if atMin != 1 {
				t.Errorf("%d rows share the minimum order %d %v", atMin, cover.DisplayOrder, ordersOf(live))
			}
			assertDeterministicCover(t, h, id) // I-2: the same cover on repeated reads
		})
	}
}

// TestT6S28CoverDeletionRacingAnUploadKeepsTheCoverDeterministic asserts S-28:
// deleting the order-0 cover while an upload races it still leaves unique
// contiguous orders and exactly one deterministic cover on every read.
func TestT6S28CoverDeletionRacingAnUploadKeepsTheCoverDeterministic(t *testing.T) {
	ctx := context.Background()

	for _, stage := range deleteRaceStages() {
		t.Run(stage.name, func(t *testing.T) {
			h := newHarness(t)
			id := h.seedDraft()
			photos := h.seedPhotos(id, 3)
			stage.stage(h, id)
			defer stage.clear(h)

			if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
				t.Fatalf("DeleteItemImage racing an upload: %v", err)
			}

			live := h.liveImages(id)
			if len(live) != 3 {
				t.Fatalf("live rows = %d (%+v), want 3: two survivors plus the raced upload", len(live), live)
			}
			assertContiguousOrders(t, live) // I-1
			cover, ok := domain.Cover(live)
			if !ok {
				t.Fatal("no cover after the race")
			}
			atMin := 0
			for _, img := range live {
				if img.DisplayOrder == cover.DisplayOrder {
					atMin++
				}
			}
			if atMin != 1 {
				t.Errorf("%d rows share the minimum order %d %v", atMin, cover.DisplayOrder, ordersOf(live))
			}
			assertDeterministicCover(t, h, id) // I-2
		})
	}
}

// TestT6S37I9AStaleSnapshotThatStaysStaleIsRefusedNotLooped asserts S-37 and
// I-9: the live set changes under the atomic write and again under the one
// permitted re-read-and-recompute, so the request stops after exactly one retry
// with the pinned 409, P's row stays live at its display_order with every
// sibling's unchanged, P's object is gone (the reported degraded state of I-3's
// stale-refusal instance), and the refusal is logged with the item and image id.
// The bound is asserted by counting the atomic writes: two, never three.
func TestT6S37I9AStaleSnapshotThatStaysStaleIsRefusedNotLooped(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	target := photos[0]
	t5PutObjects(h, photos...)
	readLogs := captureLogs(t)

	// The set keeps changing: a mutation lands under the write AND under the
	// retry, so the second atomic write is stale again.
	h.stageConcurrentUploadOnReRead()
	defer h.clearReReadHooks()

	err := h.app.DeleteItemImage(ctx, id, target.ID)
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		t.Fatalf("err = %v, want the stale photo set", err)
	}
	assertRefusal(t, err, "the item's photos changed; try again", domain.KindConflict)

	// Exactly one retry was performed: two atomic writes, never a third (I-9).
	if got := h.images.HardDeleteAndRenumberCalls; got != 2 {
		t.Errorf("atomic writes = %d, want exactly 2 (one attempt plus one retry, no third)", got)
	}

	// P.row_state = live with its display_order unchanged, every sibling's
	// unchanged, and P.object_state = absent: the object delete at step 5 already
	// succeeded and the retry did not re-issue it.
	stored, ok := findImage(h.liveImages(id), target.ID)
	if !ok {
		t.Fatal("the refused target is no longer live")
	}
	if stored.DisplayOrder != target.DisplayOrder {
		t.Errorf("target display_order = %d, want %d unchanged", stored.DisplayOrder, target.DisplayOrder)
	}
	for _, sibling := range photos[1:] {
		got, ok := findImage(h.liveImages(id), sibling.ID)
		if !ok || got.DisplayOrder != sibling.DisplayOrder {
			t.Errorf("sibling %s = %+v, want display_order %d unchanged", sibling.ID, got, sibling.DisplayOrder)
		}
	}
	if _, present := h.store.Objects["uploads/"+target.UploadKey]; present {
		t.Error("the target's object is still present, want it already deleted")
	}

	// The refusal persistent past the retry is logged with the item and image id.
	records := readLogs()
	if len(records) != 1 {
		t.Fatalf("log records = %d (%+v), want exactly one stale-refusal record", len(records), records)
	}
	if records[0].attrs["item_id"] != id || records[0].attrs["image_id"] != target.ID {
		t.Errorf("logged item/image = %v/%v, want %q/%q",
			records[0].attrs["item_id"], records[0].attrs["image_id"], id, target.ID)
	}
}
