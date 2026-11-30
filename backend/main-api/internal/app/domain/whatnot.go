package domain

import (
	"strings"
	"time"
)

// WhatnotPlaceName is the builtin selling place that marks an item as sold on
// Whatnot. Ticking it is what sends a listing there.
const WhatnotPlaceName = "Whatnot"

// WhatnotCategoryID is the Whatnot category every pushed product is filed
// under: "Vintage Decor". The id is Whatnot's, read off the seller account's
// existing products; it changes only if Whatnot renumbers its categories.
const WhatnotCategoryID = "306"

// WhatnotMediaTTL is how long the photo links handed to Whatnot stay valid.
// Whatnot downloads each picture from its link some time after the product is
// created, so the catalog's 15 minutes would be too tight.
const WhatnotMediaTTL = 24 * time.Hour

// maxWhatnotError bounds the failure text kept on a listing; an upstream
// error body can run to kilobytes.
const maxWhatnotError = 1000

// WhatnotStatus is how far an item's push to Whatnot got.
type WhatnotStatus string

const (
	// WhatnotPending means a push started and has not finished or failed yet.
	WhatnotPending WhatnotStatus = "pending"
	// WhatnotSynced means the product exists on Whatnot with its price and
	// stock set.
	WhatnotSynced WhatnotStatus = "synced"
	// WhatnotFailed means the last push stopped; LastError says why.
	WhatnotFailed WhatnotStatus = "failed"
)

// WhatnotListing is an item's counterpart on Whatnot. There is at most one per
// item, and it outlives an unlist, so a relist reuses the product instead of
// creating a second one.
type WhatnotListing struct {
	ItemID string
	Status WhatnotStatus
	// ProductID and VariantID are Whatnot's ids, each empty until the step
	// that yields it has succeeded. A retry resumes at the first empty one.
	ProductID string
	VariantID string
	// ProductURL is the product in the Whatnot seller dashboard.
	ProductURL string
	// CategoryID, PushedTitle and PushedPriceCents record what was sent.
	CategoryID       string
	PushedTitle      string
	PushedPriceCents *int64
	// LastError is why the last push stopped, in words the owner can act on.
	LastError string
	SyncedAt  *time.Time
	// ProductJSON and VariantJSON are Whatnot's replies, verbatim, as of the
	// push.
	ProductJSON []byte
	VariantJSON []byte
}

// Failed returns the listing marked failed with the reason, trimmed to a
// length worth storing.
func (l WhatnotListing) Failed(reason string) WhatnotListing {
	if len(reason) > maxWhatnotError {
		reason = reason[:maxWhatnotError]
	}
	l.Status = WhatnotFailed
	l.LastError = reason
	return l
}

// WhatnotDraft is the product a push creates on Whatnot.
type WhatnotDraft struct {
	Title       string
	Description string
	// ExternalID is our item id, so a product can be traced back from Whatnot.
	ExternalID string
	CategoryID string
	// ImageURLs are links Whatnot downloads the photos from, cover first.
	ImageURLs []string
	// Length, Width and Height are in Unit, and are sent as the size of the
	// package. They are optional and all-or-nothing: HasDimensions is false,
	// and they are zero, unless the item has all three.
	HasDimensions         bool
	Length, Width, Height float64
	Unit                  MeasurementUnit
	WeightOz              float64
	PriceCents            int64
}

// SellsOnWhatnot reports whether the item's selling places include Whatnot.
func (i Item) SellsOnWhatnot() bool {
	for _, sp := range i.SellingPlaces {
		if sp.Name == WhatnotPlaceName {
			return true
		}
	}
	return false
}

// NewWhatnotDraft builds the product to push for an item. Whatnot needs a
// weight for shipping, and a price is what the push sets on the variant, so
// an item missing either is rejected here with the list of what to fill in
// rather than by Whatnot with a schema error. Dimensions are optional: the
// seller's products on Whatnot carry a weight and no size, so they are sent
// only when the item has all three.
func NewWhatnotDraft(item Item, categoryID string, imageURLs []string) (WhatnotDraft, error) {
	var missing []string
	weightOz := 0.0
	if item.WeightLbs != nil {
		weightOz += float64(*item.WeightLbs) * 16
	}
	if item.WeightOz != nil {
		weightOz += *item.WeightOz
	}
	if weightOz <= 0 {
		missing = append(missing, "weight")
	}
	if item.ListingPriceCents == nil || *item.ListingPriceCents <= 0 {
		missing = append(missing, "list price")
	}
	if len(missing) > 0 {
		return WhatnotDraft{}, Invalidf("Whatnot needs the item's %s; add it and retry", strings.Join(missing, " and "))
	}

	draft := WhatnotDraft{
		Title:      item.Title(),
		ExternalID: item.ID,
		CategoryID: categoryID,
		ImageURLs:  imageURLs,
		Unit:       item.MeasurementUnit,
		WeightOz:   weightOz,
		PriceCents: *item.ListingPriceCents,
	}
	if positive(item.Length) && positive(item.Width) && positive(item.Height) {
		draft.HasDimensions = true
		draft.Length, draft.Width, draft.Height = *item.Length, *item.Width, *item.Height
	}
	if item.Description != nil {
		draft.Description = *item.Description
	}
	return draft, nil
}

func positive(v *float64) bool { return v != nil && *v > 0 }
