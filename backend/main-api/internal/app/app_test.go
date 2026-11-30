package app

import (
	"context"
	"errors"
	"testing"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"
)

// harness wires an Application over in-memory ports, so a test can drive the
// use cases without Postgres or S3 and still assert on what reached the
// repositories. harness_test.go builds the model-based layer on top of it:
// seeding helpers for the Givens the spec's state model uses, an Apply(event)
// dispatcher, the invariant checkers, and a bounded randomized sequence runner.
type harness struct {
	items  *fakes.FakeItemRepo
	images *fakes.FakeItemImageRepo
	places *fakes.FakeSellingPlaceRepo
	labels *fakes.FakeLabelRepo
	owner  *fakes.FakeOwnerRepo
	store  *fakes.FakeImageStore

	app *Application
}

// newHarness builds a harness with object storage configured.
func newHarness(t *testing.T) *harness {
	t.Helper()
	return build(fakes.NewImageStore("uploads"))
}

// newHarnessWithoutStorage builds a harness for a deployment that has no
// object storage, which is a supported configuration: the server still boots
// and the inventory still works, only without photos.
func newHarnessWithoutStorage(t *testing.T) *harness {
	t.Helper()
	return build(nil)
}

func build(store *fakes.FakeImageStore) *harness {
	h := &harness{
		items:  fakes.NewItemRepo(),
		images: fakes.NewItemImageRepo(),
		places: fakes.NewSellingPlaceRepo(),
		labels: fakes.NewLabelRepo(),
		owner:  fakes.NewOwnerRepo(),
		store:  store,
	}
	h.items.Places, h.items.Labels = h.places, h.labels

	cfg := Config{
		Items:  h.items,
		Images: h.images,
		Places: h.places,
		Labels: h.labels,
		Owner:  h.owner,
		Now:    fakes.Clock(),
		NewID:  fakes.IDs("obj"),
	}
	// A nil *FakeImageStore must not become a non-nil interface holding a nil
	// pointer: the use cases check the port for nil to decide whether storage
	// exists at all.
	if store != nil {
		cfg.Store = store
	}

	h.app = New(cfg)
	return h
}

// addPhoto records a photo row for an item, as an upload would.
func (h *harness) addPhoto(itemID, key string, order int) domain.ItemImage {
	return h.images.Add(domain.ItemImage{
		ItemID:       itemID,
		UploadBucket: "uploads",
		UploadKey:    key,
		DisplayOrder: order,
	})
}

func ptr[T any](v T) *T { return &v }

func TestNewFillsTheOptionalPorts(t *testing.T) {
	t.Run("a config without a clock, id generator or store gets the defaults", func(t *testing.T) {
		a := New(Config{Items: fakes.NewItemRepo(), Images: fakes.NewItemImageRepo()})

		if a.now == nil || a.now().IsZero() {
			t.Error("clock not defaulted to the system clock")
		}
		if a.newID == nil || a.newID() == "" {
			t.Error("id generator not defaulted")
		}
		if a.store != nil {
			t.Error("store set from a config that carried none")
		}
	})

	t.Run("a config that names them keeps them", func(t *testing.T) {
		a := New(Config{Store: fakes.NewImageStore("uploads"), Now: fakes.Clock(), NewID: fakes.IDs("obj")})

		if got := a.now(); !got.Equal(fakes.FixedTime) {
			t.Errorf("now = %v, want %v", got, fakes.FixedTime)
		}
		if got := a.newID(); got != "obj1" {
			t.Errorf("newID = %q, want %q", got, "obj1")
		}
		if !a.HasImageStore() {
			t.Error("HasImageStore = false with a store configured")
		}
	})
}

func TestHasImageStore(t *testing.T) {
	if !newHarness(t).app.HasImageStore() {
		t.Error("HasImageStore = false with storage configured")
	}
	if newHarnessWithoutStorage(t).app.HasImageStore() {
		t.Error("HasImageStore = true without storage")
	}

	// The HTTP adapter asks before it knows whether there is an application:
	// a deployment without a database has none at all.
	var missing *Application
	if missing.HasImageStore() {
		t.Error("HasImageStore = true on a nil application")
	}
}

func TestLabelCRUD(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	empty, err := h.app.ListLabels(ctx)
	if err != nil {
		t.Fatalf("ListLabels: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("labels = %d, want 0", len(empty))
	}

	created, err := h.app.CreateLabel(ctx, "glassware")
	if err != nil {
		t.Fatalf("CreateLabel: %v", err)
	}
	if created.Name != "glassware" || created.ID == "" {
		t.Fatalf("created = %+v, want a named label with an id", created)
	}

	listed, err := h.app.ListLabels(ctx)
	if err != nil {
		t.Fatalf("ListLabels: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("labels = %d, want 1", len(listed))
	}

	if err := h.app.DeleteLabel(ctx, created.ID); err != nil {
		t.Fatalf("DeleteLabel: %v", err)
	}
	afterDelete, err := h.app.ListLabels(ctx)
	if err != nil {
		t.Fatalf("ListLabels: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Errorf("a soft-deleted label is still listed: %+v", afterDelete)
	}

	for _, id := range []string{"", "lbl-missing"} {
		if err := h.app.DeleteLabel(ctx, id); err == nil {
			t.Errorf("DeleteLabel(%q) = nil, want an error", id)
		}
	}
}

func TestSellingPlaceCRUD(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	empty, err := h.app.ListSellingPlaces(ctx)
	if err != nil {
		t.Fatalf("ListSellingPlaces: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("places = %d, want 0", len(empty))
	}

	created, err := h.app.CreateSellingPlace(ctx, "Whatnot")
	if err != nil {
		t.Fatalf("CreateSellingPlace: %v", err)
	}
	if created.Name != "Whatnot" || created.ID == "" {
		t.Fatalf("created = %+v, want a named place with an id", created)
	}

	listed, err := h.app.ListSellingPlaces(ctx)
	if err != nil {
		t.Fatalf("ListSellingPlaces: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("places = %d, want 1", len(listed))
	}

	if err := h.app.DeleteSellingPlace(ctx, created.ID); err != nil {
		t.Fatalf("DeleteSellingPlace: %v", err)
	}
	afterDelete, err := h.app.ListSellingPlaces(ctx)
	if err != nil {
		t.Fatalf("ListSellingPlaces: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Errorf("a soft-deleted place is still listed: %+v", afterDelete)
	}

	for _, id := range []string{"", "place-missing"} {
		if err := h.app.DeleteSellingPlace(ctx, id); err == nil {
			t.Errorf("DeleteSellingPlace(%q) = nil, want an error", id)
		}
	}
}

func TestSeedBuiltinPlacesIsIdempotent(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	// Boot runs the seed every time, so the second pass must add nothing.
	for pass := 1; pass <= 2; pass++ {
		if err := h.app.SeedBuiltinPlaces(ctx); err != nil {
			t.Fatalf("SeedBuiltinPlaces pass %d: %v", pass, err)
		}
		places, err := h.app.ListSellingPlaces(ctx)
		if err != nil {
			t.Fatalf("ListSellingPlaces: %v", err)
		}
		if len(places) != len(domain.BuiltinSellingPlaces) {
			t.Fatalf("pass %d: places = %d, want %d", pass, len(places), len(domain.BuiltinSellingPlaces))
		}
	}
}

// The harness stands in for the scenario runner, so its own behaviour is worth
// proving: a seeding helper that does not produce the state it names, or a
// checker that accepts a broken sequence, would turn every later task's test
// into a false negative. These tests exercise the harness itself; no product
// scenario is asserted here.

func TestHarnessSeedsEveryGiven(t *testing.T) {
	h := newHarness(t)

	t.Run("a draft is live, never listed, with no photos", func(t *testing.T) {
		id := h.seedDraft()
		m := h.state(id)
		if !m.itemLive || m.item.Status != domain.StatusDraft {
			t.Fatalf("state = %+v, want a live draft", m)
		}
		if m.item.FirstListedAt != nil {
			t.Errorf("first_listed_at = %v, want never-listed", m.item.FirstListedAt)
		}
		if len(m.images) != 0 {
			t.Errorf("photos = %d, want none", len(m.images))
		}
	})

	t.Run("ever_listed stamps the listing date", func(t *testing.T) {
		id := h.seedItem(domain.StatusDraft, true)
		if got := h.state(id).item.FirstListedAt; got == nil {
			t.Error("an ever-listed draft has no first_listed_at")
		}
	})

	for _, status := range []domain.Status{domain.StatusListed, domain.StatusSold, domain.StatusArchived} {
		t.Run("status "+string(status), func(t *testing.T) {
			if got := h.state(h.seedItem(status, true)).item.Status; got != status {
				t.Errorf("status = %q, want %q", got, status)
			}
		})
	}

	t.Run("a soft-deleted item is hidden from reads but still a row", func(t *testing.T) {
		id := h.seedSoftDeletedItem()
		if h.state(id).itemLive {
			t.Error("a soft-deleted item read back as live")
		}
		if _, err := h.items.StatusState(context.Background(), id); err != nil {
			t.Errorf("StatusState on a soft-deleted item = %v, want the row", err)
		}
	})

	t.Run("a gapped seed holds the orders it was given", func(t *testing.T) {
		id := h.seedDraft()
		h.seedPhotosAt(id, 0, 2) // deliberately non-contiguous
		got := ordersOf(h.liveImages(id))
		if len(got) != 2 || got[0] != 0 || got[1] != 2 {
			t.Errorf("orders = %v, want 0, 2", got)
		}
	})

	t.Run("a soft-deleted photo row is invisible to a live read but present in full", func(t *testing.T) {
		id := h.seedDraft()
		img := h.seedSoftDeletedPhoto(id, id+"/gone", 0)
		h.seedPhotos(id, 1)
		if got := h.liveImages(id); len(got) != 1 || got[0].ID == img.ID {
			t.Errorf("live = %v, want only the live row", got)
		}
		if got := h.images.AllForItem(id); len(got) != 2 {
			t.Errorf("all = %d, want both rows", len(got))
		}
	})

	t.Run("a foreign photo belongs to another item", func(t *testing.T) {
		foreign, owner := h.seedForeignPhoto("other/photo", 0)
		if foreign.ItemID != owner || foreign.ItemID == "" {
			t.Errorf("foreign photo owner = %q, want a different item", foreign.ItemID)
		}
	})

	t.Run("zero photos is the default seed", func(t *testing.T) {
		if got := len(h.liveImages(h.seedDraft())); got != 0 {
			t.Errorf("live = %d, want 0", got)
		}
	})

	t.Run("a harness without storage reports none", func(t *testing.T) {
		if seedNoStore(t).app.HasImageStore() {
			t.Error("a storage-less harness reports a store")
		}
	})
}

func TestHarnessApplyCoversTheEvents(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 2)

	// E5 UploadPhoto appends at the live count.
	if err := h.Apply(ctx, UploadPhoto{ItemID: id, Key: "new"}); err != nil {
		t.Fatalf("UploadPhoto: %v", err)
	}
	if got := len(h.liveImages(id)); got != 3 {
		t.Fatalf("photos after upload = %d, want 3", got)
	}

	// E4 DeletePhoto removes exactly the captured row.
	if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: photos[0].ID}); err != nil {
		t.Fatalf("DeletePhoto: %v", err)
	}
	for _, img := range h.liveImages(id) {
		if img.ID == photos[0].ID {
			t.Fatalf("the deleted row is still live")
		}
	}

	// E6 ChangeStatus moves the item.
	if err := h.Apply(ctx, ChangeStatus{ItemID: id, ToStatus: domain.StatusListed}); err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	if got := h.state(id).item.Status; got != domain.StatusListed {
		t.Fatalf("status = %q, want listed", got)
	}

	// E12 ViewSurfaces reads the item back without mutating it.
	before := h.state(id)
	if err := h.Apply(ctx, ViewSurfaces{ItemID: id}); err != nil {
		t.Fatalf("ViewSurfaces: %v", err)
	}
	after := h.state(id)
	if len(after.images) != len(before.images) || after.item.Status != before.item.Status {
		t.Errorf("a read changed the state: %+v then %+v", before, after)
	}

	// E7 DeleteItem clears the rows and hides the item. It uses a fresh draft,
	// because the listed item above is a record the deletion rules refuse.
	victim := h.seedDraft()
	h.seedPhotos(victim, 2)
	if err := h.Apply(ctx, DeleteItem{ItemID: victim}); err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}
	if h.state(victim).itemLive || len(h.images.AllForItem(victim)) != 0 {
		t.Errorf("after DeleteItem: live=%v rows=%d, want hidden and empty", h.state(victim).itemLive, len(h.images.AllForItem(victim)))
	}
}

func TestHarnessInvariantCheckersRejectBrokenStates(t *testing.T) {
	t.Run("a valid set passes", func(t *testing.T) {
		if err := checkContiguousOrders(ordersAsImages(0, 1, 2)); err != nil {
			t.Errorf("checker rejected a contiguous set: %v", err)
		}
	})

	t.Run("a duplicate order is caught", func(t *testing.T) {
		if err := checkContiguousOrders(ordersAsImages(0, 1, 1)); err == nil {
			t.Error("checker accepted a duplicate display_order")
		}
	})

	t.Run("a gap is caught", func(t *testing.T) {
		if err := checkContiguousOrders(ordersAsImages(0, 2)); err == nil {
			t.Error("checker accepted a gapped sequence")
		}
	})

	t.Run("the cover checker catches a nondeterministic cover", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 1)
		// A second row sharing order 0 makes the cover ambiguous; the checker
		// must reject the resulting state rather than pass it.
		h.seedPhotosAt(id, 0)
		if err := checkDeterministicCover(h, id); err == nil {
			t.Error("cover checker accepted a duplicated minimum order")
		}
	})

	t.Run("the cover checker passes an empty item", func(t *testing.T) {
		h := newHarness(t)
		if err := checkDeterministicCover(h, h.seedDraft()); err != nil {
			t.Errorf("cover checker rejected a zero-photo item: %v", err)
		}
	})
}

func TestHarnessRandomizedRunnerIsStableAndChecksInvariants(t *testing.T) {
	// The runner must complete over its seeded sequences without flaking, and
	// must call the invariant checkers after every step. A passing run is the
	// proof of stability; the checker tests above prove the checkers fire.
	for seed := int64(1); seed <= 5; seed++ {
		t.Run("seed", func(t *testing.T) {
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 2)
			h.runRandomSequences(t, seed, id, 40)
		})
	}
}

func TestHarnessScriptedHookFiresAtTheNamedPoint(t *testing.T) {
	ctx := context.Background()

	t.Run("the object-delete hook sees the object still present, then gone", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		img := h.seedPhotos(id, 1)[0]
		h.store.Objects["uploads/"+img.UploadKey] = []byte("bytes")

		var presentBefore, absentAfter bool
		h.stageOnObjectDelete(true, func() {
			_, presentBefore = h.store.Objects["uploads/"+img.UploadKey]
		})
		// The store has no AfterDelete installed yet; capture it separately.
		h.store.AfterDelete = func(string, string) {
			_, absentAfter = h.store.Objects["uploads/"+img.UploadKey]
		}
		defer h.clearObjectDeleteHooks()

		if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
			t.Fatalf("DeletePhoto: %v", err)
		}
		if !presentBefore {
			t.Error("BeforeDelete fired after the object was already gone")
		}
		if absentAfter {
			t.Error("AfterDelete fired before the object was removed")
		}
	})

	t.Run("the re-read hook fires under the atomic write's lock", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		img := h.seedPhotos(id, 1)[0]

		var fired bool
		h.images.OnRenumberReRead = func(itemID string) {
			fired = true
			if itemID != id {
				t.Errorf("hook item = %q, want %q", itemID, id)
			}
		}
		defer func() { h.images.OnRenumberReRead = nil }()

		if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
			t.Fatalf("DeletePhoto: %v", err)
		}
		if !fired {
			t.Error("the re-read hook never fired during a committed write")
		}
	})

	t.Run("the enter hook fires before the per-item lock is taken", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		img := h.seedPhotos(id, 1)[0]

		var sawEnterBeforeLock bool
		h.images.OnHardDeleteAndRenumber = func(string, string) {
			// The lock is recorded only once taken, so the enter hook must see
			// it still unrecorded.
			sawEnterBeforeLock = len(h.images.LockedItems) == 0
		}
		defer func() { h.images.OnHardDeleteAndRenumber = nil }()

		if err := h.Apply(ctx, DeletePhoto{ItemID: id, ImageID: img.ID}); err != nil {
			t.Fatalf("DeletePhoto: %v", err)
		}
		if !sawEnterBeforeLock {
			t.Error("OnHardDeleteAndRenumber fired after the lock, want before")
		}
	})

	t.Run("a mutation staged under the write makes the snapshot stale", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 2)
		// The staged upload lands under the lock, so the caller's snapshot is
		// stale, the write refuses once, and Apply's bounded retry succeeds.
		h.stageConcurrentUploadOnce()
		defer h.clearReReadHooks()

		target := h.liveImages(id)[0]
		if err := h.applyDeletePhoto(ctx, id, target.ID); err != nil {
			t.Fatalf("DeletePhoto with a staged upload: %v", err)
		}
		assertContiguousOrders(t, h.liveImages(id))
	})

	t.Run("a mutation staged on every attempt is refused after one retry", func(t *testing.T) {
		h := newHarness(t)
		id := h.seedDraft()
		h.seedPhotos(id, 2)
		// S-37's doubly-stale case: the set changes again under the retry, so
		// the request stops as the stale refusal rather than looping.
		h.stageConcurrentUploadOnReRead()
		defer h.clearReReadHooks()

		target := h.liveImages(id)[0]
		err := h.applyDeletePhoto(ctx, id, target.ID)
		if !errors.Is(err, domain.ErrStalePhotoSet) {
			t.Fatalf("err = %v, want the stale photo set", err)
		}
		if got := h.images.HardDeleteAndRenumberCalls; got != 2 {
			t.Errorf("atomic write calls = %d, want exactly 2 (one attempt plus one retry)", got)
		}
	})
}

// ordersAsImages builds rows carrying the given display orders, for exercising
// a checker directly.
func ordersAsImages(orders ...int) []domain.ItemImage {
	out := make([]domain.ItemImage, 0, len(orders))
	for i, order := range orders {
		out = append(out, domain.ItemImage{ID: string(rune('a' + i)), DisplayOrder: order})
	}
	return out
}
