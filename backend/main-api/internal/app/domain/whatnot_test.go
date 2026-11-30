package domain

import (
	"strings"
	"testing"
)

func ptrTo[T any](v T) *T { return &v }

// whatnotReady is an item with everything a push needs.
func whatnotReady() Item {
	return Item{
		ID:                "itm_1",
		Number:            5,
		Name:              "little wooden duck",
		Description:       ptrTo("hand carved"),
		Length:            ptrTo(6.0),
		Width:             ptrTo(3.0),
		Height:            ptrTo(4.5),
		MeasurementUnit:   UnitCm,
		WeightLbs:         ptrTo(1),
		WeightOz:          ptrTo(2.5),
		ListingPriceCents: ptrTo(int64(4550)),
		SellingPlaces:     []SellingPlace{{ID: "p1", Name: "Local store"}, {ID: "p2", Name: WhatnotPlaceName}},
	}
}

func TestSellsOnWhatnot(t *testing.T) {
	if !whatnotReady().SellsOnWhatnot() {
		t.Error("an item with the Whatnot place ticked should sell on Whatnot")
	}
	elsewhere := Item{SellingPlaces: []SellingPlace{{Name: "Local store"}, {Name: "whatnot"}}}
	if elsewhere.SellsOnWhatnot() {
		t.Error("only the builtin place's exact name counts")
	}
}

func TestNewWhatnotDraft(t *testing.T) {
	urls := []string{"https://storage.test/a.jpg"}
	got, err := NewWhatnotDraft(whatnotReady(), "cat_1", urls)
	if err != nil {
		t.Fatalf("NewWhatnotDraft: %v", err)
	}
	want := WhatnotDraft{
		Title:         "5. little wooden duck",
		Description:   "hand carved",
		ExternalID:    "itm_1",
		CategoryID:    "cat_1",
		HasDimensions: true,
		Length:        6, Width: 3, Height: 4.5,
		Unit:       UnitCm,
		WeightOz:   18.5, // 1 lb 2.5 oz
		PriceCents: 4550,
	}
	if got.Title != want.Title || got.Description != want.Description ||
		got.ExternalID != want.ExternalID || got.CategoryID != want.CategoryID ||
		got.HasDimensions != want.HasDimensions ||
		got.Length != want.Length || got.Width != want.Width || got.Height != want.Height ||
		got.Unit != want.Unit || got.WeightOz != want.WeightOz || got.PriceCents != want.PriceCents {
		t.Errorf("draft = %+v, want %+v", got, want)
	}
	if len(got.ImageURLs) != 1 || got.ImageURLs[0] != urls[0] {
		t.Errorf("image urls = %v", got.ImageURLs)
	}
}

func TestNewWhatnotDraftNamesWhatIsMissing(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*Item)
		want string
	}{
		{"no weight at all", func(i *Item) { i.WeightLbs, i.WeightOz = nil, nil }, "weight"},
		{"zero weight", func(i *Item) { i.WeightLbs, i.WeightOz = ptrTo(0), ptrTo(0.0) }, "weight"},
		{"no price", func(i *Item) { i.ListingPriceCents = nil }, "list price"},
		{"both at once", func(i *Item) { i.WeightLbs, i.WeightOz, i.ListingPriceCents = nil, nil, nil }, "weight and list price"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := whatnotReady()
			tt.mut(&item)
			_, err := NewWhatnotDraft(item, "cat_1", nil)
			if KindOf(err) != KindInvalid || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want an invalid error naming %q", err, tt.want)
			}
		})
	}

	// Ounces alone are a weight.
	item := whatnotReady()
	item.WeightLbs = nil
	if d, err := NewWhatnotDraft(item, "cat_1", nil); err != nil || d.WeightOz != 2.5 {
		t.Errorf("ounces only: draft weight = %v, err = %v", d.WeightOz, err)
	}
}

func TestNewWhatnotDraftTreatsDimensionsAsOptional(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*Item)
	}{
		{"none at all", func(i *Item) { i.Length, i.Width, i.Height = nil, nil, nil }},
		{"only some", func(i *Item) { i.Height = nil }},
		{"a zero among them", func(i *Item) { i.Width = ptrTo(0.0) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := whatnotReady()
			tt.mut(&item)
			d, err := NewWhatnotDraft(item, "cat_1", nil)
			if err != nil {
				t.Fatalf("NewWhatnotDraft: %v", err)
			}
			// A partial size is no size: sending one side of a box helps nobody.
			if d.HasDimensions || d.Length != 0 || d.Width != 0 || d.Height != 0 {
				t.Errorf("dimensions = %v %v×%v×%v, want none", d.HasDimensions, d.Length, d.Width, d.Height)
			}
			if d.WeightOz != 18.5 {
				t.Errorf("weight = %v, want it kept", d.WeightOz)
			}
		})
	}
}

func TestWhatnotListingFailedTrimsTheReason(t *testing.T) {
	l := WhatnotListing{Status: WhatnotPending}.Failed(strings.Repeat("x", 5000))
	if l.Status != WhatnotFailed || len(l.LastError) != maxWhatnotError {
		t.Errorf("status = %q, len(error) = %d", l.Status, len(l.LastError))
	}
}
