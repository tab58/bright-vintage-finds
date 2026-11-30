package app

import (
	"context"
	"errors"
	"math/rand"
	"reflect"
	"testing"

	"main-api/internal/app/domain"
)

// T5 scenario and invariant tests for the successful photo delete
// (app.DeleteItemImage steps 5 and 6) and the two accepted failure states.
// Written from spec.json, not from the implementation: scenarios S-3, S-5,
// S-5a, S-6, S-7, S-20, S-21, S-22, S-23, S-24 and invariants I-2, I-3, I-6,
// N-2.
//
// These sit deliberately beside the Implementer's own tests of the same
// scenarios (images_test.go, items_test.go): where they overlap they assert the
// same spec outcome over the same harness, and where the spec names a clause the
// Implementer's tests do not reach — the object side of "every other photo is
// untouched", the stored item row being byte-identical, the cover on the public
// projection — these assert it. No test here weakens one of theirs.

// ---- Local helpers. ----

// t5ObjectKey is where the fake store keeps a photo's bytes.
func t5ObjectKey(img domain.ItemImage) string { return img.UploadBucket + "/" + img.UploadKey }

// t5PutObjects makes the given photos' objects present, so "object_state =
// present" is a real Given rather than an accident of the fake's map being
// empty. S-5, S-5a, S-6 and S-7 all give every object as present.
func t5PutObjects(h *harness, images ...domain.ItemImage) {
	for _, img := range images {
		h.store.Objects[t5ObjectKey(img)] = []byte("bytes of " + img.ID)
	}
}

// t5ObjectPresent reports whether a photo's object is still in the bucket.
func t5ObjectPresent(h *harness, img domain.ItemImage) bool {
	_, ok := h.store.Objects[t5ObjectKey(img)]
	return ok
}

// t5ItemRow snapshots the stored item row, so a delete can be shown to change
// none of the item's own state variables.
func t5ItemRow(t *testing.T, h *harness, itemID string) domain.Item {
	t.Helper()
	item, err := h.items.Get(context.Background(), itemID)
	if err != nil {
		t.Fatalf("Get(%q): %v", itemID, err)
	}
	return item
}

// t5AssertSurvivorsUnchanged asserts the "every other photo is untouched"
// clause on both sides: the surviving rows equal the seeded rows other than the
// removed one, carrying only the compaction's display_order, and every surviving
// photo's object is still in the bucket.
func t5AssertSurvivorsUnchanged(t *testing.T, h *harness, itemID string, seeded []domain.ItemImage, deletedID string) {
	t.Helper()
	live := h.liveImages(itemID)
	if len(live) != len(seeded)-1 {
		t.Fatalf("live rows = %d, want %d", len(live), len(seeded)-1)
	}
	want := make([]domain.ItemImage, 0, len(seeded)-1)
	for _, img := range seeded {
		if img.ID == deletedID {
			continue
		}
		survivor := img
		survivor.DisplayOrder = len(want) // the compaction's reassignment
		want = append(want, survivor)
	}
	if !reflect.DeepEqual(live, want) {
		t.Errorf("survivors changed beyond their display order:\nwant %+v\ngot  %+v", want, live)
	}
	for _, img := range live {
		if !t5ObjectPresent(h, img) {
			t.Errorf("a surviving photo's object was removed: %s", img.ID)
		}
	}
}

// t5DeleteOfOrder deletes the live photo at the given display order.
func t5DeleteOfOrder(t *testing.T, h *harness, itemID string, order int) error {
	t.Helper()
	for _, img := range h.liveImages(itemID) {
		if img.DisplayOrder == order {
			return h.app.DeleteItemImage(context.Background(), itemID, img.ID)
		}
	}
	t.Fatalf("no live photo at display_order %d", order)
	return nil
}

// ---- S-3: confirming deletes exactly the captured photo. ----

// TestT5S3ConfirmingDeletesExactlyTheCapturedPhoto asserts S-3 end to end at
// the use case: one request for P removes exactly P's row and exactly P's
// object, every other photo keeps both its row and its object, the survivors
// end at 0..n-2 in their prior relative order, and no unlisted state variable
// changed (the stored item row is byte-identical).
func TestT5S3ConfirmingDeletesExactlyTheCapturedPhoto(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	t5PutObjects(h, photos...)
	itemBefore := t5ItemRow(t, h, id)
	target := photos[1]

	if err := h.app.DeleteItemImage(ctx, id, target.ID); err != nil {
		t.Fatalf("DeleteItemImage: %v", err)
	}

	// Side effect: exactly one S3 DeleteObject, of P's key.
	if len(h.store.Deleted) != 1 || h.store.Deleted[0] != t5ObjectKey(target) {
		t.Fatalf("objects deleted = %v, want exactly [%s]", h.store.Deleted, t5ObjectKey(target))
	}
	// P.row_state = absent (hard-deleted, not soft) and P.object_state = absent.
	if t5ObjectPresent(h, target) {
		t.Error("P's object is still present")
	}
	for _, img := range h.images.AllForItem(id) {
		if img.ID == target.ID {
			t.Error("P's row survived: it must be hard-deleted, not soft-deleted")
		}
	}
	// Every other photo is untouched, row and object alike.
	t5AssertSurvivorsUnchanged(t, h, id, photos, target.ID)

	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if view.ImageCount != 2 {
		t.Errorf("image_count = %d, want 2", view.ImageCount)
	}
	// No unlisted state variable changed.
	if after := t5ItemRow(t, h, id); !reflect.DeepEqual(itemBefore, after) {
		t.Errorf("the item row changed on a photo delete:\nbefore %+v\nafter  %+v", itemBefore, after)
	}
	// Side effect: the next list response does not carry the deleted id.
	views, err := h.app.ListItemImages(ctx, id)
	if err != nil {
		t.Fatalf("ListItemImages: %v", err)
	}
	if len(views) != 2 {
		t.Fatalf("strip = %d photos, want 2", len(views))
	}
	for _, v := range views {
		if v.Image.ID == target.ID {
			t.Error("the strip still lists the deleted photo")
		}
	}
	assertContiguousOrders(t, h.liveImages(id))
	assertDeterministicCover(t, h, id)
}

// ---- S-5, S-5a, S-6: the renumber partitions. ----

// TestT5S5DeletingANonCoverPhotoRenumbersTheGapAway asserts S-5: deleting the
// order-1 photo of {0,1,2} hard-deletes that row and its object, leaves the
// survivors contiguous at 0 and 1 in their prior relative order, and leaves the
// order-0 photo — the cover — unchanged.
func TestT5S5DeletingANonCoverPhotoRenumbersTheGapAway(t *testing.T) {
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	t5PutObjects(h, photos...)

	if err := t5DeleteOfOrder(t, h, id, 1); err != nil {
		t.Fatalf("DeleteItemImage(order 1): %v", err)
	}

	live := h.liveImages(id)
	assertContiguousOrders(t, live)
	if live[0].ID != photos[0].ID || live[1].ID != photos[2].ID {
		t.Fatalf("survivors = %v, want the former order-0 and order-2 photos", ordersOf(live))
	}
	if orders := ordersOf(live); orders[0] != 0 || orders[1] != 1 {
		t.Errorf("orders = %v, want 0, 1", orders)
	}
	cover, ok := domain.Cover(live)
	if !ok || cover.ID != photos[0].ID {
		t.Errorf("cover = %q, want the photo formerly at order 0", cover.ID)
	}
	if !t5ObjectPresent(h, photos[2]) {
		t.Error("the former order-2 photo's object was removed")
	}
	if t5ObjectPresent(h, photos[1]) {
		t.Error("the deleted photo's object is still present")
	}
	t5AssertSurvivorsUnchanged(t, h, id, photos, photos[1].ID)
	assertDeterministicCover(t, h, id)
}

// TestT5S5aDeletingTheMaximumOrderPhotoLeavesTheOthersUntouched asserts S-5a,
// the empty-decrement boundary: deleting the order-2 photo changes no sibling's
// display_order (they already sit at 0 and 1), the sequence stays gap-free, and
// the cover is still the order-0 photo.
func TestT5S5aDeletingTheMaximumOrderPhotoLeavesTheOthersUntouched(t *testing.T) {
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	t5PutObjects(h, photos...)

	if err := t5DeleteOfOrder(t, h, id, 2); err != nil {
		t.Fatalf("DeleteItemImage(order 2): %v", err)
	}

	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("live rows = %d, want 2", len(live))
	}
	// The survivors' orders are exactly what they were: the decrement set is
	// empty.
	for i, want := range []domain.ItemImage{photos[0], photos[1]} {
		if live[i].ID != want.ID || live[i].DisplayOrder != want.DisplayOrder {
			t.Errorf("survivor %d = {%s, %d}, want {%s, %d} unchanged",
				i, live[i].ID, live[i].DisplayOrder, want.ID, want.DisplayOrder)
		}
	}
	cover, ok := domain.Cover(live)
	if !ok || cover.ID != photos[0].ID {
		t.Errorf("cover = %q, want the order-0 photo", cover.ID)
	}
	t5AssertSurvivorsUnchanged(t, h, id, photos, photos[2].ID)
	assertDeterministicCover(t, h, id)
}

// TestT5S6DeletingTheCoverPromotesTheNextPhotoAndN2Holds asserts S-6 and N-2:
// deleting the order-0 cover renumbers the survivors to 0 and 1, the photo
// formerly at order 1 is the unique minimum-order live row, and every surface
// that shows a cover shows it — the detail strip, the admin item view and, once
// the item is listed, the public catalog and its photo route. No cover column is
// written anywhere for this to hold (S-6's note).
func TestT5S6DeletingTheCoverPromotesTheNextPhotoAndN2Holds(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	t5PutObjects(h, photos...)

	if err := t5DeleteOfOrder(t, h, id, 0); err != nil {
		t.Fatalf("DeleteItemImage(cover): %v", err)
	}

	live := h.liveImages(id)
	assertContiguousOrders(t, live)
	cover, ok := domain.Cover(live)
	if !ok || cover.ID != photos[1].ID {
		t.Fatalf("cover = %q, want the photo formerly at order 1", cover.ID)
	}
	if orders := ordersOf(live); orders[0] != 0 || orders[1] != 1 {
		t.Errorf("orders = %v, want 0, 1", orders)
	}

	// The detail strip: the promoted photo is first, the deleted id is gone.
	views, err := h.app.ListItemImages(ctx, id)
	if err != nil {
		t.Fatalf("ListItemImages: %v", err)
	}
	if len(views) != 2 || views[0].Image.ID != photos[1].ID {
		t.Fatalf("strip = %+v, want the promoted cover first", views)
	}
	for _, v := range views {
		if v.Image.ID == photos[0].ID {
			t.Error("the strip still lists the deleted cover")
		}
	}

	// The admin item view presigns the promoted cover.
	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if want := "https://storage.test/" + t5ObjectKey(photos[1]); view.CoverImageURL == nil || *view.CoverImageURL != want {
		t.Errorf("admin cover url = %v, want %q", view.CoverImageURL, want)
	}
	if view.ImageCount != 2 {
		t.Errorf("image_count = %d, want 2", view.ImageCount)
	}

	// N-2 on the public surfaces: list the item, then the catalog card and the
	// public photo route must both show the promoted cover.
	if err := h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: domain.StatusListed}); err != nil {
		t.Fatalf("ChangeStatus(listed): %v", err)
	}
	catalog, err := h.app.Catalog(ctx, domain.CatalogQuery{})
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	var card *ItemView
	for i := range catalog.Items {
		if catalog.Items[i].Item.ID == id {
			card = &catalog.Items[i]
		}
	}
	if card == nil {
		t.Fatalf("the listed item is missing from the catalog: %+v", catalog.Items)
	}
	if want := "https://storage.test/" + t5ObjectKey(photos[1]); card.CoverImageURL == nil || *card.CoverImageURL != want {
		t.Errorf("catalog cover url = %v, want the promoted cover %q", card.CoverImageURL, want)
	}
	publicImages, err := h.app.CatalogImages(ctx, id)
	if err != nil {
		t.Fatalf("CatalogImages: %v", err)
	}
	if len(publicImages) != 2 || publicImages[0].Image.ID != photos[1].ID {
		t.Errorf("public photo route = %+v, want the promoted cover first", publicImages)
	}
	assertDeterministicCover(t, h, id)
}

// ---- S-7: deleting the only photo leaves zero, which is valid. ----

// TestT5S7DeletingTheOnlyPhotoLeavesZeroWhichIsValid asserts S-7: the last
// photo's row and object go, image_count is 0 with no cover, the item stays live
// and a draft, and no persisted field changes — the stored item row is
// byte-identical, so nothing records photo presence.
func TestT5S7DeletingTheOnlyPhotoLeavesZeroWhichIsValid(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	img := h.seedPhotos(id, 1)[0]
	t5PutObjects(h, img)
	before := t5ItemRow(t, h, id)

	if err := h.app.DeleteItemImage(ctx, id, img.ID); err != nil {
		t.Fatalf("DeleteItemImage: %v", err)
	}

	if got := len(h.liveImages(id)); got != 0 {
		t.Errorf("live rows = %d, want 0", got)
	}
	if t5ObjectPresent(h, img) {
		t.Error("the only photo's object is still present")
	}
	if got := len(h.images.AllForItem(id)); got != 0 {
		t.Errorf("rows left = %d, want 0 (hard-deleted, no tombstone)", got)
	}

	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if view.ImageCount != 0 || view.CoverImageURL != nil {
		t.Errorf("view = count %d, cover %v; want 0 and no cover", view.ImageCount, view.CoverImageURL)
	}
	views, err := h.app.ListItemImages(ctx, id)
	if err != nil {
		t.Fatalf("ListItemImages: %v", err)
	}
	if len(views) != 0 {
		t.Errorf("strip = %d photos, want the zero the empty state renders as", len(views))
	}

	m := h.state(id)
	if !m.itemLive || m.item.Status != domain.StatusDraft {
		t.Errorf("item = live %v status %q, want a live draft", m.itemLive, m.item.Status)
	}
	if after := t5ItemRow(t, h, id); !reflect.DeepEqual(before, after) {
		t.Errorf("the item row changed when its last photo went, so something persisted photo presence:\nbefore %+v\nafter  %+v", before, after)
	}
	assertDeterministicCover(t, h, id)
}

// ---- S-20 to S-24: the accepted failure states. ----

// TestT5S20AFailedObjectDeleteAbortsTheWholeDelete asserts S-20: a failing
// object delete aborts the request as unavailability (503-kind) carrying the
// store's message, the row stays live with every display_order unchanged, no
// atomic write is issued, and an error log names the bucket and key that can now
// only be located by hand. The request is lossless, so a retry is safe.
func TestT5S20AFailedObjectDeleteAbortsTheWholeDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	t5PutObjects(h, photos...)
	readLogs := captureLogs(t)

	h.store.Err = domain.Unavailable("object storage is unavailable")
	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertRefusal(t, err, "object storage is unavailable", domain.KindUnavailable)

	// The row stays live, its display_order and every sibling's are unchanged,
	// and nothing reached the write.
	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("rows = %d, want both still live", len(live))
	}
	if live[0].DisplayOrder != 0 || live[1].DisplayOrder != 1 {
		t.Errorf("orders = %v, want 0, 1 unchanged", ordersOf(live))
	}
	if !t5ObjectPresent(h, photos[0]) || !t5ObjectPresent(h, photos[1]) {
		t.Error("an object was removed despite the failed delete")
	}
	if got := h.images.HardDeleteAndRenumberCalls; got != 0 {
		t.Errorf("atomic writes = %d, want 0 after a failed object delete", got)
	}

	// The log names the bucket and key of the photo whose object is stranded.
	records := readLogs()
	if len(records) != 1 {
		t.Fatalf("log records = %d (%+v), want exactly one failure record", len(records), records)
	}
	if records[0].attrs["bucket"] != photos[0].UploadBucket || records[0].attrs["key"] != photos[0].UploadKey {
		t.Errorf("logged bucket/key = %v/%v, want %q/%q",
			records[0].attrs["bucket"], records[0].attrs["key"], photos[0].UploadBucket, photos[0].UploadKey)
	}
}

// TestT5S21AMissingObjectDoesNotFailTheDelete asserts S-21: a photo whose object
// is already absent (the state a partial failure leaves) deletes normally, since
// S3 DeleteObject of a missing key is not an error — the row delete and the
// renumber proceed.
func TestT5S21AMissingObjectDoesNotFailTheDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	// Only the survivor's object is present; the target's is already gone.
	t5PutObjects(h, photos[1])

	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
		t.Fatalf("deleting a photo with an absent object: %v", err)
	}

	if got := len(h.images.AllForItem(id)); got != 1 {
		t.Errorf("rows = %d, want the survivor only", got)
	}
	live := h.liveImages(id)
	if len(live) != 1 || live[0].ID != photos[1].ID || live[0].DisplayOrder != 0 {
		t.Fatalf("live = %+v, want the survivor renumbered to 0", live)
	}
	if !t5ObjectPresent(h, photos[1]) {
		t.Error("the survivor's object was removed")
	}
	if len(h.store.Deleted) != 1 || h.store.Deleted[0] != t5ObjectKey(photos[0]) {
		t.Errorf("objects deleted = %v, want the target's key once", h.store.Deleted)
	}
	assertContiguousOrders(t, live)
	assertDeterministicCover(t, h, id)
}

// TestT5S22I3RowFailureAfterTheObjectIsGoneIsReportedNotDisguised asserts S-22
// and names I-3's instance for this task (the row-write failure; T6 owns the
// stale-refusal instance): the object delete succeeded and the row transaction
// did not commit, so the request is a detail-free 500-class error, the row stays
// live with every display_order unchanged, the object is absent — the degraded
// state I-3 permits — and an error log names the item and image id so the
// degraded photo can be investigated. The state stays observable through
// GetItem, never hidden.
func TestT5S22I3RowFailureAfterTheObjectIsGoneIsReportedNotDisguised(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	t5PutObjects(h, photos...)
	readLogs := captureLogs(t)

	h.images.FailOnWrite = errors.New("deadlock detected")
	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	if err == nil {
		t.Fatal("a failed row write returned nil")
	}
	// The spec pins no domain detail for S-22 — the wire body is detail-free via
	// the adapter's bare-500 mapping — so only the kind is asserted here. Any
	// 4xx-class kind would report the failure as a client mistake; a nil error
	// would report it as success.
	if got := domain.KindOf(err); got != domain.KindInternal {
		t.Errorf("kind = %d, want the 500-class KindInternal (detail %q)", got, err)
	}

	// P.row_state = live, every display_order unchanged, P.object_state = absent.
	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("rows = %d, want both still live (neither the delete nor the renumber committed)", len(live))
	}
	if live[0].DisplayOrder != 0 || live[1].DisplayOrder != 1 {
		t.Errorf("orders = %v, want 0, 1 unchanged", ordersOf(live))
	}
	if !reflect.DeepEqual(live, photos) {
		t.Errorf("a row changed despite the rolled-back write:\nwant %+v\ngot  %+v", photos, live)
	}
	if t5ObjectPresent(h, photos[0]) {
		t.Error("the object is still present, want it already deleted: the degraded state I-3 permits")
	}
	if !t5ObjectPresent(h, photos[1]) {
		t.Error("the sibling's object was removed")
	}
	// The degraded row is observable, not hidden.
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
	if records[0].attrs["item_id"] != id || records[0].attrs["image_id"] != photos[0].ID {
		t.Errorf("logged item/image = %v/%v, want %q/%q",
			records[0].attrs["item_id"], records[0].attrs["image_id"], id, photos[0].ID)
	}
}

// TestT5S23RetryingAfterARowFailureCompletesTheDelete asserts S-23: retrying
// the exact S-22 state completes the delete — the object delete of an already
// absent key succeeds — and leaves a gap-free sequence.
func TestT5S23RetryingAfterARowFailureCompletesTheDelete(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	t5PutObjects(h, photos...)

	// The S-22 state: the object gone, the row live, every order unchanged.
	h.images.FailOnWrite = errors.New("deadlock detected")
	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); domain.KindOf(err) != domain.KindInternal {
		t.Fatalf("staging the row failure = %v, want the 500-class error", err)
	}
	if t5ObjectPresent(h, photos[0]) {
		t.Fatal("the staging did not leave the object absent")
	}
	h.images.FailOnWrite = nil

	if err := h.app.DeleteItemImage(ctx, id, photos[0].ID); err != nil {
		t.Fatalf("retrying after a row failure: %v", err)
	}

	live := h.liveImages(id)
	if len(live) != 2 {
		t.Fatalf("live rows = %d, want the two survivors", len(live))
	}
	if live[0].ID != photos[1].ID || live[1].ID != photos[2].ID {
		t.Errorf("survivors = %s, %s; want %s, %s", live[0].ID, live[1].ID, photos[1].ID, photos[2].ID)
	}
	assertContiguousOrders(t, live)
	if got := len(h.images.AllForItem(id)); got != 2 {
		t.Errorf("rows left = %d, want 2", got)
	}
	assertDeterministicCover(t, h, id)
}

// TestT5S24ADegradedPhotoDoesNotBreakItemDeletion asserts S-24: one of the
// item's photos has object_state = absent (the S-22 or S-37 state) and deleting
// the item still proceeds — its object-clearing step tolerates the already
// absent object and every row is hard-deleted.
func TestT5S24ADegradedPhotoDoesNotBreakItemDeletion(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	t5PutObjects(h, photos...)

	// The degraded photo: its row is live, its object is already gone.
	delete(h.store.Objects, t5ObjectKey(photos[0]))

	if err := h.app.DeleteItem(ctx, id); err != nil {
		t.Fatalf("DeleteItem with a degraded photo: %v", err)
	}
	if h.state(id).itemLive {
		t.Error("the item is still live after deletion")
	}
	if got := len(h.images.AllForItem(id)); got != 0 {
		t.Errorf("rows left = %d, want every row hard-deleted", got)
	}
	if got := len(h.images.Remaining()); got != 0 {
		t.Errorf("rows in the store = %d, want 0", got)
	}
	// The degraded item delete clears the sibling's object as well.
	for _, img := range photos {
		if t5ObjectPresent(h, img) {
			t.Errorf("a photo's object survived the item delete: %s", img.ID)
		}
	}
}

// ---- Invariants. ----

// TestT5I2TheCoverIsDeterministicOnEveryRead asserts I-2 over random sequences
// of the events this task implements (E4 DeletePhoto through the real use case,
// E5 UploadPhoto) from the spec's initial state: after every step the cover is
// the unique minimum-order live row and is identical on repeated reads, and an
// item with zero live photos has no cover at all.
func TestT5I2TheCoverIsDeterministicOnEveryRead(t *testing.T) {
	for seed := int64(1); seed <= 8; seed++ {
		t.Run("seed", func(t *testing.T) {
			ctx := context.Background()
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 2)
			rng := rand.New(rand.NewSource(seed))

			for step := 0; step < 40; step++ {
				switch rng.Intn(3) {
				case 0, 1: // E4 DeletePhoto through the real use case.
					imageID := "img-never-created"
					if live := h.liveImages(id); len(live) > 0 {
						imageID = live[rng.Intn(len(live))].ID
					}
					_ = h.app.DeleteItemImage(ctx, id, imageID)
				case 2: // E5 UploadPhoto.
					_ = h.Apply(ctx, UploadPhoto{ItemID: id, Key: id + "/up"})
				}

				live := h.liveImages(id)
				// I-1 holds after every step too; I-2 follows from it.
				assertContiguousOrders(t, live)

				if len(live) == 0 {
					// Zero photos: no cover anywhere.
					if cover, ok := domain.Cover(live); ok {
						t.Fatalf("a zero-photo item has a cover %q", cover.ID)
					}
					view, err := h.app.GetItem(ctx, id)
					if err != nil {
						t.Fatalf("GetItem: %v", err)
					}
					if view.ImageCount != 0 || view.CoverImageURL != nil {
						t.Fatalf("zero-photo view = count %d cover %v", view.ImageCount, view.CoverImageURL)
					}
					continue
				}

				// The cover is the UNIQUE row with the minimum display_order.
				cover, ok := domain.Cover(live)
				if !ok {
					t.Fatalf("%d live rows but no cover", len(live))
				}
				atMin := 0
				for _, img := range live {
					if img.DisplayOrder == cover.DisplayOrder {
						atMin++
					}
				}
				if atMin != 1 {
					t.Fatalf("%d rows share the minimum order %d: %v", atMin, cover.DisplayOrder, ordersOf(live))
				}
				first, err := h.app.GetItem(ctx, id)
				if err != nil {
					t.Fatalf("GetItem: %v", err)
				}
				second, err := h.app.GetItem(ctx, id)
				if err != nil {
					t.Fatalf("second GetItem: %v", err)
				}
				if first.CoverImageURL == nil || second.CoverImageURL == nil || *first.CoverImageURL != *second.CoverImageURL {
					t.Fatalf("the cover changed between reads: %v then %v", first.CoverImageURL, second.CoverImageURL)
				}
			}
		})
	}
}

// TestT5I6TheRealDeleteLeavesNoTombstone asserts I-6 on the real success path:
// the row is hard-deleted, so it is absent from the including-deleted read as
// well as the live one, nothing remains in the store, and no read — the list or
// the item view — resurrects it.
func TestT5I6TheRealDeleteLeavesNoTombstone(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)
	t5PutObjects(h, photos...)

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
			t.Fatal("the deleted row survives in the store: there is a tombstone")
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
	view, err := h.app.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if view.ImageCount != 1 {
		t.Errorf("image_count = %d, want the one survivor", view.ImageCount)
	}
}
