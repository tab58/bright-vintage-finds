package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"
)

// This file is the model-based test harness the spec's scenarios run on: a way
// to seed any Given, apply any event, and assert any Then or invariant over one
// item, entirely in memory. It is deliberately not a Given/When/Then notation —
// it is a test-support layer over ports/fakes in the repo's own idiom, and a
// test may still call the use cases directly.
//
// T4-T6 replace the two inlined simulations below (applyDeletePhoto,
// applyChangeStatus) with calls to the real app.DeleteItemImage and
// app.UpdateItem. Until then they mirror the binding step order so scenarios
// can be staged; see applyDeletePhoto's note.

// model is the harness's observable view of one item after an event: the
// state variables the spec names, derived from the fakes rather than stored.
type model struct {
	// item is the stored item row, live or soft-deleted.
	item domain.Item
	// itemLive reports whether the item is visible to read paths.
	itemLive bool
	// images are the item's live photo rows, in display order.
	images []domain.ItemImage
	// allImages includes soft-deleted rows.
	allImages []domain.ItemImage
}

// event is one input to Apply. The concrete types below are the spec's events,
// narrowed to what the harness needs to stage them.
type event interface{ isEvent() }

// DeletePhoto is E4: delete one photo of an item.
type DeletePhoto struct {
	ItemID  string
	ImageID string
}

func (DeletePhoto) isEvent() {}

// UploadPhoto is E5: append a photo to an item.
type UploadPhoto struct {
	ItemID string
	Key    string
}

func (UploadPhoto) isEvent() {}

// ChangeStatus is E6: move an item to another status.
type ChangeStatus struct {
	ItemID   string
	ToStatus domain.Status
}

func (ChangeStatus) isEvent() {}

// DeleteItem is E7: delete an item and its photos.
type DeleteItem struct{ ItemID string }

func (DeleteItem) isEvent() {}

// ViewSurfaces is E12: read the item back on every surface that shows it.
type ViewSurfaces struct{ ItemID string }

func (ViewSurfaces) isEvent() {}

// ---- Seeding helpers: every Given the spec's state model expresses. ----

// seedItem stores an item in the named status and returns its id. everListed
// stamps first_listed_at, which distinguishes a fresh draft from a restored
// one. The item is live unless seedSoftDeletedItem hides it.
func (h *harness) seedItem(status domain.Status, everListed bool) string {
	it := domain.Item{Name: "item", Status: status}
	if everListed {
		t := fakes.FixedTime
		it.FirstListedAt = &t
	}
	return h.items.Add(it).ID
}

// seedDraft returns a live, never-listed draft's id — the spec's initial state.
func (h *harness) seedDraft() string { return h.seedItem(domain.StatusDraft, false) }

// seedSoftDeletedItem stores an item and hides it from every read path.
func (h *harness) seedSoftDeletedItem() string {
	id := h.seedItem(domain.StatusDraft, false)
	h.items.SoftDelete(context.Background(), id)
	return id
}

// missingItemID is an id that names no row, for the Given "the item id names no
// row".
const missingItemID = "itm-missing"

// seedSoftDeletedPhoto records a photo row and marks it soft-deleted, the state
// an item delete leaves behind: invisible to reads, still present for the item
// delete path (S-15).
func (h *harness) seedSoftDeletedPhoto(itemID, key string, order int) domain.ItemImage {
	img := h.addPhoto(itemID, key, order)
	h.images.SoftDelete(img.ID)
	return img
}

// seedForeignPhoto records a photo owned by a different item, so a request
// naming this item must not resolve it (S-16, I-5). It returns the photo and
// its owner's id.
func (h *harness) seedForeignPhoto(key string, order int) (domain.ItemImage, string) {
	owner := h.seedItem(domain.StatusDraft, false)
	return h.addPhoto(owner, key, order), owner
}

// seedPhotos records n live photos at orders 0..n-1 and returns them in order.
func (h *harness) seedPhotos(itemID string, n int) []domain.ItemImage {
	out := make([]domain.ItemImage, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, h.addPhoto(itemID, itemID+"/photo"+string(rune('a'+i)), i))
	}
	return out
}

// seedPhotosAt records live photos at the caller's orders, which may be
// non-contiguous on purpose: a deliberately gapped or duplicated seed is how a
// test proves a checker rejects it.
func (h *harness) seedPhotosAt(itemID string, orders ...int) []domain.ItemImage {
	out := make([]domain.ItemImage, 0, len(orders))
	for i, order := range orders {
		out = append(out, h.addPhoto(itemID, itemID+"/photo"+string(rune('a'+i)), order))
	}
	return out
}

// seedNoStore builds a harness for a deployment without object storage, so the
// Given "storage is absent" is one call.
func seedNoStore(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithoutStorage(t)
}

// state reads the current model of one item back from the fakes.
func (h *harness) state(itemID string) model {
	ctx := context.Background()
	m := model{
		images:    h.images.LiveForItem(itemID),
		allImages: h.images.AllForItem(itemID),
	}
	if item, err := h.items.Get(ctx, itemID); err == nil {
		m.item, m.itemLive = item, true
	} else if st, err := h.items.StatusState(ctx, itemID); err == nil {
		m.item = domain.Item{ID: itemID, Status: st.Status}
	}
	return m
}

// liveImages returns the item's live photo rows in display order, for a checker.
func (h *harness) liveImages(itemID string) []domain.ItemImage {
	return h.images.LiveForItem(itemID)
}

// ---- Event application. ----

// Apply runs one event against the harness and returns the error the use case
// would report, or nil on success. It is thin on purpose: a test that needs the
// full use case calls it directly.
func (h *harness) Apply(ctx context.Context, e event) error {
	switch ev := e.(type) {
	case DeletePhoto:
		return h.applyDeletePhoto(ctx, ev.ItemID, ev.ImageID)
	case UploadPhoto:
		_, err := h.app.UploadItemImage(ctx, UploadInput{
			ItemID: ev.ItemID, Filename: "photo.jpg", ContentType: "image/jpeg",
			Size: 10, Body: strings.NewReader("bytes"),
		})
		return err
	case ChangeStatus:
		return h.applyChangeStatus(ctx, ev.ItemID, ev.ToStatus)
	case DeleteItem:
		return h.app.DeleteItem(ctx, ev.ItemID)
	case ViewSurfaces:
		return h.applyViewSurfaces(ctx, ev.ItemID)
	default:
		panic("harness.Apply: unknown event")
	}
}

// applyDeletePhoto is a harness-level simulation of app.DeleteItemImage's
// binding step order (liveness, then photo resolution, then the draft gate,
// then storage, then the atomic write with the bounded retry). T4-T6 own the
// real use case; when it lands, retarget this method to call a.DeleteItemImage
// and delete the simulation. It exists only so interleavings can be staged
// before that method is written.
func (h *harness) applyDeletePhoto(ctx context.Context, itemID, imageID string) error {
	// 1. Storage must be configured (S-19a).
	if h.app.store == nil {
		return domain.Unavailable("object storage is not configured")
	}

	// 2. Item liveness (S-12, S-18).
	if _, err := h.app.items.LiveStatusState(ctx, itemID); err != nil {
		return err
	}

	// 3-4. Photo resolution from the item's own live sequence, then the draft
	// gate. Both are re-run on the single retry, so they live in the loop.
	attempt := 0
	for {
		photos, err := h.app.images.ListForItem(ctx, itemID)
		if err != nil {
			return err
		}
		img, ok := findImage(photos, imageID)
		if !ok {
			return domain.NotFound("photo not found")
		}
		state, err := h.app.items.LiveStatusState(ctx, itemID)
		if err != nil {
			return err
		}
		if err := domain.CanDeletePhoto(state.Status); err != nil {
			return err
		}

		// 5. The object goes once, before the first atomic write, and is not
		// re-issued on the retry.
		if attempt == 0 {
			if err := h.app.store.Delete(ctx, img.UploadBucket, img.UploadKey); err != nil {
				return err
			}
		}

		// 6. Compact and write atomically.
		compacted, err := domain.CompactDisplayOrder(photos, imageID)
		if err != nil {
			return err
		}
		err = h.app.images.HardDeleteAndRenumber(ctx, itemID, imageID, idsOfImages(photos), compacted)
		if err == nil {
			return nil
		}
		if !errors.Is(err, domain.ErrStalePhotoSet) || attempt >= 1 {
			return err
		}
		// The one permitted re-read-and-recompute (I-9): loop once.
		attempt++
	}
}

// applyChangeStatus is a thin simulation of the status move (E6) on the harness
// repo, until T4-T6/T10 can call app.UpdateItem. Only the status field and its
// listing timestamps move.
func (h *harness) applyChangeStatus(ctx context.Context, itemID string, to domain.Status) error {
	state, err := h.items.StatusState(ctx, itemID)
	if err != nil {
		return err
	}
	stamp, err := domain.PlanStatusChange(to, state, false, fakes.FixedTime)
	if err != nil {
		return err
	}
	_, err = h.items.Update(ctx, itemID, domain.ItemPatch{
		Name:          h.state(itemID).item.Name,
		Status:        &to,
		ListedAt:      stamp.ListedAt,
		FirstListedAt: stamp.FirstListedAt,
		ClearListedAt: stamp.ClearListedAt,
	})
	return err
}

// applyViewSurfaces reads the item back through the surfaces that observe
// post-delete state (E12): the admin item view, the photo list, and — when the
// item is listed — the public catalog and its photo route.
func (h *harness) applyViewSurfaces(ctx context.Context, itemID string) error {
	if _, err := h.app.GetItem(ctx, itemID); err != nil {
		return err
	}
	if _, err := h.app.ListItemImages(ctx, itemID); err != nil {
		return err
	}
	if _, err := h.app.CatalogImages(ctx, itemID); err != nil {
		return err
	}
	return nil
}

// ---- Injection seams. ----

// stageOnObjectDelete installs a callback that fires while the named photo's
// object is being removed (before or after, per the boolean) and clears it
// afterwards, so a test can commit a concurrent request at that point.
func (h *harness) stageOnObjectDelete(before bool, fn func()) {
	if before {
		h.store.BeforeDelete = func(string, string) { fn() }
	} else {
		h.store.AfterDelete = func(string, string) { fn() }
	}
}

// clearObjectDeleteHooks removes the object-delete staging.
func (h *harness) clearObjectDeleteHooks() {
	h.store.BeforeDelete, h.store.AfterDelete = nil, nil
}

// stageConcurrentUpload simulates another request's upload committing while
// this one holds a lock: a row appears at the item's live count, bypassing the
// lock on purpose.
func (h *harness) stageConcurrentUpload(itemID string) {
	order := len(h.images.LiveForItem(itemID))
	h.images.Add(domain.ItemImage{ItemID: itemID, UploadKey: itemID + "/raced", DisplayOrder: order})
}

// stageConcurrentUploadOnce installs a one-shot concurrent-upload staging on
// the repo's under-lock re-read hook: the competing request commits once, so
// the caller's input goes stale once and its single permitted retry then sees a
// stable set (S-26, S-27, S-28). For S-37's doubly-stale case, use
// stageConcurrentUploadOnReRead instead.
func (h *harness) stageConcurrentUploadOnce() {
	fired := false
	h.images.OnRenumberReRead = func(itemID string) {
		if fired {
			return
		}
		fired = true
		h.stageConcurrentUpload(itemID)
	}
}

// stageConcurrentUploadOnReRead stages the competing request on every attempt,
// so the input goes stale again under the single retry (S-37).
func (h *harness) stageConcurrentUploadOnReRead() {
	h.images.OnRenumberReRead = func(itemID string) { h.stageConcurrentUpload(itemID) }
}

// clearReReadHooks removes the under-lock staging.
func (h *harness) clearReReadHooks() { h.images.OnRenumberReRead = nil }

// ---- Invariant checkers. ----

// assertContiguousOrders asserts I-1 for one item: its live rows carry unique,
// contiguous display_order values 0..n-1.
func assertContiguousOrders(t *testing.T, images []domain.ItemImage) {
	t.Helper()
	if err := checkContiguousOrders(images); err != nil {
		t.Fatalf("%v", err)
	}
}

// checkContiguousOrders is the assertion behind assertContiguousOrders, as an
// error, so a test can prove the checker rejects a seeded gap or duplicate
// without the checker itself failing the test.
func checkContiguousOrders(images []domain.ItemImage) error {
	seen := make(map[int]bool, len(images))
	for _, img := range images {
		if seen[img.DisplayOrder] {
			return fmt.Errorf("I-1: display_order %d held by two live rows among %v", img.DisplayOrder, ordersOf(images))
		}
		seen[img.DisplayOrder] = true
	}
	for want := 0; want < len(images); want++ {
		if !seen[want] {
			return fmt.Errorf("I-1: display_order %d missing among %d live rows %v", want, len(images), ordersOf(images))
		}
	}
	return nil
}

// assertDeterministicCover asserts I-2 for one item: the same cover on repeated
// reads, and no cover at all at zero photos.
func assertDeterministicCover(t *testing.T, h *harness, itemID string) {
	t.Helper()
	if err := checkDeterministicCover(h, itemID); err != nil {
		t.Fatalf("%v", err)
	}
}

// checkDeterministicCover is assertDeterministicCover as an error, for the same
// reason checkContiguousOrders is separate.
func checkDeterministicCover(h *harness, itemID string) error {
	ctx := context.Background()

	first, err := h.app.GetItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("GetItem: %w", err)
	}
	second, err := h.app.GetItem(ctx, itemID)
	if err != nil {
		return fmt.Errorf("second GetItem: %w", err)
	}

	live := h.liveImages(itemID)
	cover, ok := domain.Cover(live)
	if len(live) == 0 {
		if ok {
			return fmt.Errorf("I-2: a zero-photo item has a cover %s", cover.ID)
		}
		if first.CoverImageURL != nil || second.CoverImageURL != nil {
			return fmt.Errorf("I-2: a zero-photo item presigned a cover URL")
		}
		return nil
	}

	if !ok {
		return fmt.Errorf("I-2: %d live rows but no cover", len(live))
	}
	// I-2 says the cover is the UNIQUE minimum-order row. Two rows sharing the
	// minimum makes the cover ambiguous even when the repository's sort happens
	// to be stable, so the checker rejects it here.
	minOrder := cover.DisplayOrder
	atMin := 0
	for _, img := range live {
		if img.DisplayOrder == minOrder {
			atMin++
		}
	}
	if atMin != 1 {
		return fmt.Errorf("I-2: %d live rows share the minimum display_order %d %v", atMin, minOrder, ordersOf(live))
	}
	wantURL := "https://storage.test/" + cover.UploadBucket + "/" + cover.UploadKey
	if first.CoverImageURL == nil || *first.CoverImageURL != wantURL {
		return fmt.Errorf("I-2: cover url = %v, want the minimum-order row's %q", first.CoverImageURL, wantURL)
	}
	if second.CoverImageURL == nil || *second.CoverImageURL != *first.CoverImageURL {
		return fmt.Errorf("I-2: cover changed between reads: %v then %v", first.CoverImageURL, second.CoverImageURL)
	}
	return nil
}

// ---- Bounded randomized sequence runner. ----

// runRandomSequences applies nSteps random interleaved delete/upload/status
// events over one item and asserts the invariants after every step. It returns
// when the sequence completes; the invariant checkers fail the test on any
// violation. seeded with the spec's initial state.
func (h *harness) runRandomSequences(t *testing.T, seed int64, itemID string, steps int) {
	t.Helper()
	ctx := context.Background()
	rng := rand.New(rand.NewSource(seed))

	for step := 0; step < steps; step++ {
		switch rng.Intn(3) {
		case 0: // E5 UploadPhoto.
			_ = h.Apply(ctx, UploadPhoto{ItemID: itemID, Key: itemID + "/up"})
		case 1: // E4 DeletePhoto of a random live row, with a concurrent upload
			// staged under the write sometimes.
			live := h.liveImages(itemID)
			if len(live) == 0 {
				continue
			}
			target := live[rng.Intn(len(live))]
			if rng.Intn(2) == 0 {
				h.stageConcurrentUploadOnce()
			}
			_ = h.applyDeletePhoto(ctx, itemID, target.ID)
			h.clearReReadHooks()
		case 2: // E6/other status moves are exercised by T10; here a no-op keeps
			// the sequence focused on ordering.
		}

		assertContiguousOrders(t, h.liveImages(itemID))
		assertDeterministicCover(t, h, itemID)
	}
}

// ---- Local helpers. ----

func findImage(images []domain.ItemImage, id string) (domain.ItemImage, bool) {
	for _, img := range images {
		if img.ID == id {
			return img, true
		}
	}
	return domain.ItemImage{}, false
}

func idsOfImages(images []domain.ItemImage) []string {
	out := make([]string, 0, len(images))
	for _, img := range images {
		out = append(out, img.ID)
	}
	return out
}

func ordersOf(images []domain.ItemImage) []int {
	out := make([]int, 0, len(images))
	for _, img := range images {
		out = append(out, img.DisplayOrder)
	}
	sort.Ints(out)
	return out
}
