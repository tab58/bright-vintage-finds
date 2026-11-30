package app

import (
	"context"
	"errors"
	"math/rand"
	"reflect"
	"testing"

	"main-api/internal/app/domain"
)

// T4 scenario tests for app.DeleteItemImage's refusal paths, written from the
// spec (spec.json scenarios S-8..S-18, S-19a, S-34, S-36 and invariants I-5,
// I-8), not from the implementation. One test per scenario id; every refusal is
// asserted on the pinned detail AND the domain kind, because the kind is what
// routes/errors.go maps to a status and the detail is what the client branches
// on.
//
// The successful delete (steps 5-6 of the binding order) is T5's, so the
// scenarios whose Then is a TRANSITION of the photo set (S-8's deletion half,
// S-36's success half) are asserted here only as far as this task reaches: the
// gate passes, and no refusal path removes anything.

// ---- Fixtures and assertions. ----

// t4Fixture is everything a refused request must leave exactly as it was.
type t4Fixture struct {
	item    domain.Item
	hasItem bool
	rows    []domain.ItemImage
	deleted []string
}

// captureT4 snapshots an item's row (when it is live), all of its photo rows —
// soft-deleted ones included — and the objects the store has removed.
func captureT4(t *testing.T, h *harness, itemID string) t4Fixture {
	t.Helper()
	f := t4Fixture{rows: append([]domain.ItemImage(nil), h.images.AllForItem(itemID)...)}
	if item, err := h.items.Get(context.Background(), itemID); err == nil {
		f.item, f.hasItem = item, true
	}
	if h.store != nil {
		f.deleted = append([]string(nil), h.store.Deleted...)
	}
	return f
}

// assertT4Unchanged asserts a refused request mutated nothing: the item row,
// every photo row (including soft-deleted ones) and the set of removed objects
// are identical, and no display_order moved.
func assertT4Unchanged(t *testing.T, h *harness, itemID string, before t4Fixture) {
	t.Helper()
	after := captureT4(t, h, itemID)
	if !reflect.DeepEqual(after.rows, before.rows) {
		t.Errorf("photo rows changed:\nbefore %+v\nafter  %+v", before.rows, after.rows)
	}
	if after.hasItem != before.hasItem || (before.hasItem && !reflect.DeepEqual(after.item, before.item)) {
		t.Errorf("the item row changed:\nbefore %+v\nafter  %+v", before.item, after.item)
	}
	if !reflect.DeepEqual(after.deleted, before.deleted) {
		t.Errorf("objects deleted = %v, want %v unchanged", after.deleted, before.deleted)
	}
}

// assertT4Refusal asserts the exact detail and the domain kind of a refused
// delete.
func assertT4Refusal(t *testing.T, err error, wantMsg string, wantKind domain.Kind) {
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

// assertDraftGateRefusal drives one delete against a non-draft item and asserts
// the draft gate's refusal with the pinned detail, leaving everything intact.
func assertDraftGateRefusal(t *testing.T, status domain.Status) {
	t.Helper()
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedItem(status, true)
	photos := h.seedPhotos(id, 2)
	before := captureT4(t, h, id)

	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertT4Refusal(t, err, "photos can only be deleted while the item is a draft", domain.KindConflict)
	assertT4Unchanged(t, h, id, before)
	if got := ordersOf(h.liveImages(id)); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Errorf("orders = %v, want 0, 1 unchanged", got)
	}
}

// ---- Scenario tests. ----

// TestS8ADraftThatWasEverListedPassesTheGate asserts S-8's bindable half at
// this task's scope: the gate is status = draft alone, so a draft that was once
// listed and unlisted passes it exactly as a fresh draft does — it is
// deliberately not domain.CanDelete, which would refuse the restored draft.
// The deletion itself (the TRANSITION half of S-8's Then) is T5's.
func TestS8ADraftThatWasEverListedPassesTheGate(t *testing.T) {
	ctx := context.Background()

	for _, everListed := range []bool{false, true} {
		name := "never_listed"
		if everListed {
			name = "ever_listed"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(domain.StatusDraft, everListed)
			img := h.seedPhotos(id, 1)[0]

			err := h.app.DeleteItemImage(ctx, id, img.ID)
			if err != nil && errors.Is(err, domain.ErrConflict) {
				t.Fatalf("a %s draft was refused by the gate: %v", name, err)
			}
		})
	}
}

// TestS9AListedItemRefusesPhotoDeletion asserts S-9.
func TestS9AListedItemRefusesPhotoDeletion(t *testing.T) {
	assertDraftGateRefusal(t, domain.StatusListed)
}

// TestS10ASoldItemRefusesPhotoDeletion asserts S-10.
func TestS10ASoldItemRefusesPhotoDeletion(t *testing.T) {
	assertDraftGateRefusal(t, domain.StatusSold)
}

// TestS11AnArchivedItemRefusesPhotoDeletion asserts S-11: archived items are
// deletable as items but are records, so their photos are not individually
// editable.
func TestS11AnArchivedItemRefusesPhotoDeletion(t *testing.T) {
	assertDraftGateRefusal(t, domain.StatusArchived)
}

// TestS12AMissingOrSoftDeletedItemIsNotFound asserts S-12: both a missing item
// id and a soft-deleted item read as the item-not-found 404, decided before any
// photo lookup, with no storage call and no write.
func TestS12AMissingOrSoftDeletedItemIsNotFound(t *testing.T) {
	ctx := context.Background()

	t.Run("the item id names no row", func(t *testing.T) {
		h := newHarness(t)
		h.seedPhotos("itm-other", 1)

		err := h.app.DeleteItemImage(ctx, "itm-does-not-exist", "img-any")
		assertT4Refusal(t, err, "item not found", domain.KindNotFound)
		if got := h.images.ListForItemCalls; got != 0 {
			t.Errorf("photo lookups = %d, want 0 before the item is resolved", got)
		}
		if len(h.store.Deleted) != 0 {
			t.Errorf("objects deleted = %v, want none", h.store.Deleted)
		}
	})

	t.Run("the item is soft-deleted", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedSoftDeletedItem()
		photos := h.seedPhotos(id, 1)
		before := captureT4(t, h, id)

		err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
		assertT4Refusal(t, err, "item not found", domain.KindNotFound)
		if got := h.images.ListForItemCalls; got != 0 {
			t.Errorf("photo lookups = %d, want 0 before the item is resolved", got)
		}
		assertT4Unchanged(t, h, id, before)
	})
}

// TestS13APhotoIdThatNamesNoRowIsNotFound asserts S-13: a photo id that names
// no row at all reads as photo not found, and the item is untouched.
func TestS13APhotoIdThatNamesNoRowIsNotFound(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	h.seedPhotos(id, 2)
	before := captureT4(t, h, id)

	err := h.app.DeleteItemImage(ctx, id, "img-never-created")
	assertT4Refusal(t, err, "photo not found", domain.KindNotFound)
	assertT4Unchanged(t, h, id, before)
}

// TestS14ReplayingACompletedDeleteIsNotFound asserts S-14: after a delete has
// completed, re-issuing it reports not found rather than a silent success, and
// removes nothing further.
func TestS14ReplayingACompletedDeleteIsNotFound(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	// Stage the earlier completed delete directly on the repository: the row is
	// gone exactly as the successful delete would have left it.
	compacted, err := domain.CompactDisplayOrder(h.liveImages(id), photos[0].ID)
	if err != nil {
		t.Fatalf("CompactDisplayOrder: %v", err)
	}
	if err := h.images.HardDeleteAndRenumber(ctx, id, photos[0].ID, idsOfImages(h.liveImages(id)), compacted); err != nil {
		t.Fatalf("staging the earlier delete: %v", err)
	}
	before := captureT4(t, h, id)

	replay := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertT4Refusal(t, replay, "photo not found", domain.KindNotFound)
	assertT4Unchanged(t, h, id, before)
	if got := len(h.liveImages(id)); got != 1 {
		t.Errorf("live rows = %d, want the one survivor", got)
	}
}

// TestS15ASoftDeletedPhotoRowIsNotResolved asserts S-15: a row in the
// soft_deleted state is invisible to this endpoint even though it exists in
// full, unlike the item-delete path's including-deleted read.
func TestS15ASoftDeletedPhotoRowIsNotResolved(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	gone := h.seedSoftDeletedPhoto(id, id+"/gone", 0)
	h.seedPhotos(id, 1)
	before := captureT4(t, h, id)

	if got := len(h.images.AllForItem(id)); got != 2 {
		t.Fatalf("rows = %d, want the soft-deleted row plus the live one", got)
	}
	err := h.app.DeleteItemImage(ctx, id, gone.ID)
	assertT4Refusal(t, err, "photo not found", domain.KindNotFound)
	assertT4Unchanged(t, h, id, before)
	if got := len(h.liveImages(id)); got != 1 {
		t.Errorf("live rows = %d, want only the live one", got)
	}
}

// TestS16AForeignPhotoIsNotDeleted asserts S-16: a photo belonging to another
// item reads as photo not found and is left completely untouched, and the
// response is identical to a nonexistent id so nothing about another item
// leaks.
func TestS16AForeignPhotoIsNotDeleted(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	foreign, owner := h.seedForeignPhoto("owner/photo", 0)
	ownerBefore := captureT4(t, h, owner)
	target := h.seedDraft()
	h.seedPhotos(target, 1)
	targetBefore := captureT4(t, h, target)

	err := h.app.DeleteItemImage(ctx, target, foreign.ID)
	assertT4Refusal(t, err, "photo not found", domain.KindNotFound)
	assertT4Unchanged(t, h, owner, ownerBefore)
	assertT4Unchanged(t, h, target, targetBefore)
}

// TestS17AForeignPhotoOnANonDraftItemIsNotFound asserts S-17: the check order
// pins photo resolution before the draft gate, so a foreign id on a listed item
// is a 404, never a 409.
func TestS17AForeignPhotoOnANonDraftItemIsNotFound(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	foreign, owner := h.seedForeignPhoto("owner/photo", 0)
	ownerBefore := captureT4(t, h, owner)
	listed := h.seedItem(domain.StatusListed, true)
	listedBefore := captureT4(t, h, listed)

	err := h.app.DeleteItemImage(ctx, listed, foreign.ID)
	if errors.Is(err, domain.ErrConflict) {
		t.Fatalf("the draft gate outranked photo resolution: %v", err)
	}
	assertT4Refusal(t, err, "photo not found", domain.KindNotFound)
	assertT4Unchanged(t, h, owner, ownerBefore)
	assertT4Unchanged(t, h, listed, listedBefore)
}

// TestS18AMissingItemWinsOverAForeignPhotoId asserts S-18: item liveness is
// resolved before the photo lookup, so a missing item returns the
// item-not-found detail even when the image id names another item's row.
func TestS18AMissingItemWinsOverAForeignPhotoId(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	foreign, owner := h.seedForeignPhoto("owner/photo", 0)
	ownerBefore := captureT4(t, h, owner)

	err := h.app.DeleteItemImage(ctx, "itm-does-not-exist", foreign.ID)
	assertT4Refusal(t, err, "item not found", domain.KindNotFound)
	assertT4Unchanged(t, h, owner, ownerBefore)
}

// TestS19aAnUnconfiguredStoreReportsUnavailable asserts S-19a: with no store
// configured the use case reports unavailability rather than dereferencing a
// nil store, and nothing is read. The HTTP surface for the same condition (the
// route is not registered at all) is S-19, the route task's.
func TestS19aAnUnconfiguredStoreReportsUnavailable(t *testing.T) {
	ctx := context.Background()
	h := newHarnessWithoutStorage(t)
	id := h.seedDraft()
	h.seedPhotos(id, 1)

	// Sentinels: any repository consult would surface these instead of the
	// storage message, and ListForItemCalls records a photo lookup.
	cause := errors.New("repository consulted without a store")
	h.items.Err, h.images.Err = cause, cause

	err := h.app.DeleteItemImage(ctx, id, "img-any")
	assertT4Refusal(t, err, "object storage is not configured", domain.KindUnavailable)
	if got := h.images.ListForItemCalls; got != 0 {
		t.Errorf("photo lookups = %d, want 0", got)
	}
}

// TestS34AStatusCommittedBeforeTheGateReadIsRefused asserts S-34: with the
// status move already committed, the delete's gate read observes non-draft and
// refuses with the same 409, deleting nothing and touching no object.
func TestS34AStatusCommittedBeforeTheGateReadIsRefused(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	// E6 ChangeStatus(listed) commits before the delete is issued.
	if err := h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: domain.StatusListed}); err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	before := captureT4(t, h, id)

	err := h.app.DeleteItemImage(ctx, id, photos[0].ID)
	assertT4Refusal(t, err, "photos can only be deleted while the item is a draft", domain.KindConflict)
	assertT4Unchanged(t, h, id, before)
	if len(h.store.Deleted) != 0 {
		t.Errorf("objects deleted = %v, want no storage call", h.store.Deleted)
	}
}

// TestS36EveryRequestRemovesAtMostTheOnePhotoItNames asserts S-36: no request
// removes more than the single photo it names. A refusal removes nothing (over a
// draft and over a non-draft item), and a success removes exactly the named row
// and object, never a sibling.
func TestS36EveryRequestRemovesAtMostTheOnePhotoItNames(t *testing.T) {
	ctx := context.Background()

	t.Run("refusals remove nothing", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 3)
		foreign, _ := h.seedForeignPhoto("owner/photo", 0)
		before := captureT4(t, h, id)

		for _, imageID := range []string{"img-never-created", foreign.ID} {
			_ = h.app.DeleteItemImage(ctx, id, imageID)
			if got := len(h.images.AllForItem(id)); got != 3 {
				t.Fatalf("after %q: rows = %d, want all 3 still there", imageID, got)
			}
		}
		assertT4Unchanged(t, h, id, before)
		assertContiguousOrders(t, h.liveImages(id))

		// A non-draft item's request is refused by the gate and removes nothing.
		listed := h.seedItem(domain.StatusListed, true)
		listedPhotos := h.seedPhotos(listed, 3)
		listedBefore := captureT4(t, h, listed)
		for _, imageID := range []string{"img-never-created", listedPhotos[0].ID} {
			_ = h.app.DeleteItemImage(ctx, listed, imageID)
		}
		assertT4Unchanged(t, h, listed, listedBefore)
		assertContiguousOrders(t, h.liveImages(listed))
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
		assertContiguousOrders(t, h.liveImages(id))
	})
}

// ---- Invariant tests. ----

// TestI5AForeignPhotoRowSurvivesTheRequest asserts I-5 directly: a photo row
// belongs to exactly one item and no delete removes a row belonging to another
// item — the row is still live, in place, after a request naming it through a
// different item.
func TestI5AForeignPhotoRowSurvivesTheRequest(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	foreign, owner := h.seedForeignPhoto("owner/photo", 0)
	target := h.seedDraft()
	h.seedPhotos(target, 1)

	err := h.app.DeleteItemImage(ctx, target, foreign.ID)
	if domain.KindOf(err) != domain.KindNotFound {
		t.Fatalf("err = %v, want photo not found", err)
	}

	live, ok := findImage(h.liveImages(owner), foreign.ID)
	if !ok {
		t.Fatal("the foreign row is no longer live: a delete removed another item's photo")
	}
	if !reflect.DeepEqual(live, foreign) {
		t.Errorf("the foreign row changed:\nbefore %+v\nafter  %+v", foreign, live)
	}
	if _, ok := findImage(h.images.Remaining(), foreign.ID); !ok {
		t.Error("the foreign row left the store entirely")
	}
}

// TestI8NoRowIsRemovedForAnItemObservedNonDraft asserts I-8 directly: for every
// status the gate read observes as non-draft, no photo row is removed and no
// object deleted. The accepted check-then-act race with a concurrent status
// change is stated as a property in the invariant and is not asserted here.
func TestI8NoRowIsRemovedForAnItemObservedNonDraft(t *testing.T) {
	ctx := context.Background()

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(status, true)
			h.seedPhotos(id, 3)
			before := captureT4(t, h, id)

			err := h.app.DeleteItemImage(ctx, id, h.liveImages(id)[0].ID)
			if err == nil {
				t.Fatal("a delete on a non-draft item succeeded")
			}
			assertT4Unchanged(t, h, id, before)
		})
	}
}

// TestN3ANonDraftDeleteIsRefusedWithAClientError asserts N-3: the API's own
// answer for a non-draft delete is a 4xx, independent of whatever the client
// hides. It drives the use case alone and asserts the refusal kind is one
// routes/errors.go maps into the 4xx family (KindConflict → 409 here) rather
// than a 5xx, and that nothing was written.
func TestN3ANonDraftDeleteIsRefusedWithAClientError(t *testing.T) {
	ctx := context.Background()

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			id := h.seedItem(status, true)
			h.seedPhotos(id, 2)

			err := h.app.DeleteItemImage(ctx, id, h.liveImages(id)[0].ID)
			if err == nil {
				t.Fatal("a delete on a non-draft item succeeded")
			}
			if !mapsToClientError(domain.KindOf(err)) {
				t.Fatalf("kind = %d with detail %q, want a 4xx-mapping kind", domain.KindOf(err), err)
			}
			if len(h.store.Deleted) != 0 {
				t.Errorf("objects deleted = %v, want none", h.store.Deleted)
			}
		})
	}
}

// mapsToClientError reports whether routes/errors.go maps a kind into the 4xx
// family (400/404/409/413) rather than a 5xx.
func mapsToClientError(kind domain.Kind) bool {
	switch kind {
	case domain.KindInvalid, domain.KindNotFound, domain.KindConflict, domain.KindTooLarge:
		return true
	default:
		return false
	}
}

// TestI1AndI2AndI5HoldThroughTheRealDeletePathOverRandomEvents is the property
// test for this task: random sequences of the spec's events — including E4
// DeletePhoto, which this task implements, driven through the real use case —
// over one item from the spec's initial state, asserting after every step that
// I-1 (live orders unique and contiguous 0..n-1), I-2 (deterministic cover,
// absent at zero photos) and I-5 (another item's photo row is never touched)
// hold. The success path's transitions land in T5; this asserts the invariants
// hold for what exists now, and will keep holding when T5 completes the write.
func TestI1AndI2AndI5HoldThroughTheRealDeletePathOverRandomEvents(t *testing.T) {
	for seed := int64(1); seed <= 6; seed++ {
		t.Run("seed", func(t *testing.T) {
			ctx := context.Background()
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 2)
			_, owner := h.seedForeignPhoto("owner/photo", 0)
			foreignBefore := append([]domain.ItemImage(nil), h.images.AllForItem(owner)...)

			rng := rand.New(rand.NewSource(seed))
			for step := 0; step < 40; step++ {
				switch rng.Intn(5) {
				case 0, 1: // E4 DeletePhoto through the real use case.
					imageID := "img-never-created"
					if live := h.liveImages(id); len(live) > 0 {
						imageID = live[rng.Intn(len(live))].ID
					}
					_ = h.app.DeleteItemImage(ctx, id, imageID)
				case 2: // E5 UploadPhoto.
					_ = h.Apply(ctx, UploadPhoto{ItemID: id, Key: id + "/up"})
				case 3: // E6 ChangeStatus.
					_ = h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: randomStatus(rng)})
				case 4: // E12 ViewSurfaces, a read that must not mutate.
					_ = h.Apply(ctx, ViewSurfaces{ItemID: id})
				}

				assertContiguousOrders(t, h.liveImages(id)) // I-1
				if h.state(id).itemLive {
					assertDeterministicCover(t, h, id) // I-2
				}
				if after := h.images.AllForItem(owner); !reflect.DeepEqual(after, foreignBefore) {
					t.Fatalf("I-5: another item's photo row changed:\nbefore %+v\nafter  %+v", foreignBefore, after)
				}
			}
		})
	}
}
