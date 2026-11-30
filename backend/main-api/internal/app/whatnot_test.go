package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"
)

// whatnotHarness is a harness whose application pushes to a fake Whatnot.
type whatnotHarness struct {
	*harness
	gateway  *fakes.FakeWhatnotGateway
	listings *fakes.FakeWhatnotListingRepo
	whatnot  domain.SellingPlace
}

func newWhatnotHarness(t *testing.T) *whatnotHarness {
	t.Helper()
	h := newHarness(t)
	w := &whatnotHarness{
		harness:  h,
		gateway:  fakes.NewWhatnotGateway(),
		listings: fakes.NewWhatnotListingRepo(),
		whatnot:  h.places.Add(domain.WhatnotPlaceName),
	}
	h.app.whatnot = w.gateway
	h.app.whatnotRows = w.listings
	return w
}

// draft creates a draft with everything a push needs, offered at the given
// places.
func (w *whatnotHarness) draft(t *testing.T, placeIDs ...string) string {
	t.Helper()
	v, err := w.app.CreateItem(context.Background(), ItemInput{
		Name:              "little wooden duck",
		Description:       ptr("hand carved"),
		Length:            ptr(6.0),
		Width:             ptr(3.0),
		Height:            ptr(4.0),
		WeightLbs:         ptr(1),
		ListingPriceCents: ptr(int64(4500)),
		SellingPlaceIDs:   placeIDs,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	return v.Item.ID
}

func (w *whatnotHarness) setStatus(t *testing.T, id, status string) ItemView {
	t.Helper()
	v, err := w.app.UpdateItem(context.Background(), id, ItemInput{Name: "little wooden duck", Status: ptr(status)})
	if err != nil {
		t.Fatalf("UpdateItem(%s): %v", status, err)
	}
	return v
}

func TestListingAnItemOnWhatnotPushesIt(t *testing.T) {
	w := newWhatnotHarness(t)
	id := w.draft(t, w.whatnot.ID)
	w.addPhoto(id, "items/cover.jpg", 0)
	w.addPhoto(id, "items/back.jpg", 1)

	v := w.setStatus(t, id, "listed")

	got := v.Whatnot
	if got == nil || got.Status != domain.WhatnotSynced {
		t.Fatalf("whatnot listing = %+v, want synced", got)
	}
	if got.ProductID != "wnp1" || got.VariantID != "wnp1-v1" || got.ProductURL == "" {
		t.Errorf("ids = %q / %q / %q", got.ProductID, got.VariantID, got.ProductURL)
	}
	if got.CategoryID != domain.WhatnotCategoryID || got.PushedTitle != "1. little wooden duck" ||
		got.PushedPriceCents == nil || *got.PushedPriceCents != 4500 {
		t.Errorf("recorded push = %+v", got)
	}
	if got.SyncedAt == nil || !got.SyncedAt.Equal(fakes.FixedTime) || got.LastError != "" {
		t.Errorf("synced_at = %v, last_error = %q", got.SyncedAt, got.LastError)
	}
	if len(got.ProductJSON) == 0 || !strings.Contains(string(got.VariantJSON), "priced") {
		t.Errorf("raw replies not kept: product=%s variant=%s", got.ProductJSON, got.VariantJSON)
	}

	if len(w.gateway.Drafts) != 1 {
		t.Fatalf("products created = %d, want 1", len(w.gateway.Drafts))
	}
	d := w.gateway.Drafts[0]
	if d.Title != "1. little wooden duck" || d.ExternalID != id || d.CategoryID != domain.WhatnotCategoryID || d.WeightOz != 16 {
		t.Errorf("draft = %+v", d)
	}
	wantURLs := []string{"https://storage.test/uploads/items/cover.jpg", "https://storage.test/uploads/items/back.jpg"}
	if strings.Join(d.ImageURLs, ",") != strings.Join(wantURLs, ",") {
		t.Errorf("image urls = %v, want cover first: %v", d.ImageURLs, wantURLs)
	}
	if w.gateway.Prices["wnp1-v1"] != 4500 || w.gateway.Stock["wnp1-v1"] != 1 {
		t.Errorf("price = %d, stock = %d", w.gateway.Prices["wnp1-v1"], w.gateway.Stock["wnp1-v1"])
	}
}

func TestListingWithoutWhatnotTickedPushesNothing(t *testing.T) {
	w := newWhatnotHarness(t)
	store := w.places.Add("Local store")
	id := w.draft(t, store.ID)

	v := w.setStatus(t, id, "listed")

	if v.Whatnot != nil || len(w.gateway.Drafts) != 0 || w.listings.Saves != 0 {
		t.Errorf("pushed anyway: listing=%+v drafts=%d saves=%d", v.Whatnot, len(w.gateway.Drafts), w.listings.Saves)
	}
}

func TestListingWithoutWhatnotConfiguredPushesNothing(t *testing.T) {
	w := newWhatnotHarness(t)
	w.app.whatnot = nil
	id := w.draft(t, w.whatnot.ID)

	v := w.setStatus(t, id, "listed")

	if v.Item.Status != domain.StatusListed || v.Whatnot != nil || w.listings.Saves != 0 {
		t.Errorf("status = %q, listing = %+v, saves = %d", v.Item.Status, v.Whatnot, w.listings.Saves)
	}
	if _, err := w.app.PushItemToWhatnot(context.Background(), id); domain.KindOf(err) != domain.KindUnavailable {
		t.Errorf("manual push err = %v, want unavailable", err)
	}
}

func TestAWhatnotFailureNeverBlocksTheListing(t *testing.T) {
	steps := []struct {
		name        string
		fail        func(*fakes.FakeWhatnotGateway)
		wantProduct bool
	}{
		{"create", func(g *fakes.FakeWhatnotGateway) { g.CreateErr = errors.New("creating the product: 503") }, false},
		{"variant", func(g *fakes.FakeWhatnotGateway) { g.VariantErr = errors.New("reading the variant: 503") }, true},
		{"price", func(g *fakes.FakeWhatnotGateway) { g.PriceErr = errors.New("setting the price: 422") }, true},
		{"stock", func(g *fakes.FakeWhatnotGateway) { g.StockErr = errors.New("setting the stock: 500") }, true},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			w := newWhatnotHarness(t)
			step.fail(w.gateway)
			id := w.draft(t, w.whatnot.ID)

			v := w.setStatus(t, id, "listed")

			if v.Item.Status != domain.StatusListed || v.Item.ListedAt == nil {
				t.Fatalf("item not listed: %+v", v.Item)
			}
			got := v.Whatnot
			if got == nil || got.Status != domain.WhatnotFailed || got.LastError == "" || got.SyncedAt != nil {
				t.Fatalf("listing = %+v, want failed with a reason", got)
			}
			if (got.ProductID != "") != step.wantProduct {
				t.Errorf("product id = %q, want kept = %v", got.ProductID, step.wantProduct)
			}

			// The retry resumes: whatever step failed, the product is created
			// exactly once.
			*w.gateway = *fakes.NewWhatnotGateway()
			retried, err := w.app.PushItemToWhatnot(context.Background(), id)
			if err != nil {
				t.Fatalf("retry: %v", err)
			}
			if retried.Whatnot.Status != domain.WhatnotSynced || retried.Whatnot.LastError != "" {
				t.Errorf("after retry = %+v", retried.Whatnot)
			}
			wantCreates := 1
			if step.wantProduct {
				wantCreates = 0
			}
			if len(w.gateway.Drafts) != wantCreates {
				t.Errorf("creates on retry = %d, want %d", len(w.gateway.Drafts), wantCreates)
			}
		})
	}
}

func TestAnItemWithoutDimensionsIsStillPushed(t *testing.T) {
	w := newWhatnotHarness(t)
	v, _ := w.app.CreateItem(context.Background(), ItemInput{
		Name: "duck", WeightOz: ptr(8.0), ListingPriceCents: ptr(int64(4500)), SellingPlaceIDs: []string{w.whatnot.ID},
	})

	listed, err := w.app.UpdateItem(context.Background(), v.Item.ID, ItemInput{Name: "duck", Status: ptr("listed")})
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	if listed.Whatnot == nil || listed.Whatnot.Status != domain.WhatnotSynced {
		t.Fatalf("listing = %+v, want synced", listed.Whatnot)
	}
	if d := w.gateway.Drafts[0]; d.HasDimensions || d.WeightOz != 8 {
		t.Errorf("draft = %+v, want a weight and no dimensions", d)
	}
}

func TestAnItemMissingItsWeightIsListedButNotPushed(t *testing.T) {
	w := newWhatnotHarness(t)
	v, _ := w.app.CreateItem(context.Background(), ItemInput{
		Name: "duck", Length: ptr(6.0), Width: ptr(3.0), Height: ptr(4.0),
		ListingPriceCents: ptr(int64(4500)), SellingPlaceIDs: []string{w.whatnot.ID},
	})

	listed, err := w.app.UpdateItem(context.Background(), v.Item.ID, ItemInput{Name: "duck", Status: ptr("listed")})
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	got := listed.Whatnot
	if got == nil || got.Status != domain.WhatnotFailed || !strings.Contains(got.LastError, "Whatnot needs the item's weight") {
		t.Errorf("listing = %+v, want failed naming the missing weight", got)
	}
	if len(w.gateway.Drafts) != 0 {
		t.Error("Whatnot was called for an item it would refuse")
	}
}

func TestRelistingReusesTheWhatnotProduct(t *testing.T) {
	w := newWhatnotHarness(t)
	id := w.draft(t, w.whatnot.ID)
	w.setStatus(t, id, "listed")
	w.setStatus(t, id, "draft")

	v := w.setStatus(t, id, "listed")

	if len(w.gateway.Drafts) != 1 {
		t.Errorf("products created = %d, want 1 across a relist", len(w.gateway.Drafts))
	}
	if v.Whatnot == nil || v.Whatnot.ProductID != "wnp1" || v.Whatnot.Status != domain.WhatnotSynced {
		t.Errorf("listing after relist = %+v", v.Whatnot)
	}

	// Saving a listed item again is not a new listing.
	saves := w.listings.Saves
	w.setStatus(t, id, "listed")
	if w.listings.Saves != saves {
		t.Error("re-sending listed pushed again")
	}
}

func TestManualPushRules(t *testing.T) {
	ctx := context.Background()
	w := newWhatnotHarness(t)
	store := w.places.Add("Local store")

	draft := w.draft(t, w.whatnot.ID)
	if _, err := w.app.PushItemToWhatnot(ctx, draft); domain.KindOf(err) != domain.KindConflict {
		t.Errorf("draft: err = %v, want conflict", err)
	}

	elsewhere := w.draft(t, store.ID)
	w.setStatus(t, elsewhere, "listed")
	if _, err := w.app.PushItemToWhatnot(ctx, elsewhere); domain.KindOf(err) != domain.KindConflict {
		t.Errorf("not on Whatnot: err = %v, want conflict", err)
	}

	if _, err := w.app.PushItemToWhatnot(ctx, "nope"); domain.KindOf(err) != domain.KindNotFound {
		t.Errorf("missing item: err = %v, want not found", err)
	}

	// Whatnot ticked only after listing: the manual push is the first push.
	if _, err := w.app.UpdateItem(ctx, elsewhere, ItemInput{Name: "little wooden duck", SellingPlaceIDs: []string{w.whatnot.ID}}); err != nil {
		t.Fatalf("ticking Whatnot: %v", err)
	}
	v, err := w.app.PushItemToWhatnot(ctx, elsewhere)
	if err != nil || v.Whatnot == nil || v.Whatnot.Status != domain.WhatnotSynced {
		t.Errorf("late push: listing = %+v, err = %v", v.Whatnot, err)
	}
}

func TestFailingToRecordThePushIsAnError(t *testing.T) {
	w := newWhatnotHarness(t)
	id := w.draft(t, w.whatnot.ID)
	w.listings.Err = domain.Internal("saving Whatnot listing", errors.New("db down"))

	_, err := w.app.UpdateItem(context.Background(), id, ItemInput{Name: "little wooden duck", Status: ptr("listed")})
	if domain.KindOf(err) != domain.KindInternal {
		t.Errorf("err = %v, want the storage failure surfaced", err)
	}
}
