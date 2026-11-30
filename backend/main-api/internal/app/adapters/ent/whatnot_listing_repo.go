package ent

import (
	"context"
	"encoding/json"

	"main-api/db/generated"
	"main-api/db/generated/item"
	"main-api/db/generated/whatnotproduct"
	"main-api/internal/app/domain"
	"main-api/internal/app/ports"
)

var _ ports.WhatnotListingRepository = (*WhatnotListingRepo)(nil)

// WhatnotListingRepo stores Whatnot listings in Postgres through Ent.
type WhatnotListingRepo struct {
	client *generated.Client
}

// NewWhatnotListingRepo returns a Whatnot listing repository over the given
// Ent client.
func NewWhatnotListingRepo(client *generated.Client) *WhatnotListingRepo {
	return &WhatnotListingRepo{client: client}
}

func (r *WhatnotListingRepo) GetForItem(ctx context.Context, itemID string) (domain.WhatnotListing, bool, error) {
	row, err := r.forItem(ctx, itemID)
	if generated.IsNotFound(err) {
		return domain.WhatnotListing{}, false, nil
	}
	if err != nil {
		return domain.WhatnotListing{}, false, domain.Internal("loading Whatnot listing", err)
	}
	return toWhatnotListing(itemID, row), true, nil
}

func (r *WhatnotListingRepo) Save(ctx context.Context, l domain.WhatnotListing) error {
	row, err := r.forItem(ctx, l.ItemID)
	if generated.IsNotFound(err) {
		row, err = r.client.WhatnotProduct.Create().
			SetItemID(l.ItemID).
			SetCategoryID(l.CategoryID).
			Save(ctx)
	}
	if err != nil {
		return domain.Internal("saving Whatnot listing", err)
	}

	// Every column is rewritten from the listing: an empty value clears, so a
	// success wipes the previous failure's text.
	update := r.client.WhatnotProduct.UpdateOneID(row.ID).
		SetStatus(whatnotproduct.Status(l.Status)).
		SetCategoryID(l.CategoryID).
		SetNillableSyncedAt(l.SyncedAt).
		SetNillablePushedPriceCents(l.PushedPriceCents)
	setOrClear(l.ProductID, update.SetProductID, update.ClearProductID)
	setOrClear(l.VariantID, update.SetVariantID, update.ClearVariantID)
	setOrClear(l.ProductURL, update.SetProductURL, update.ClearProductURL)
	setOrClear(l.PushedTitle, update.SetPushedTitle, update.ClearPushedTitle)
	setOrClear(l.LastError, update.SetLastError, update.ClearLastError)
	if len(l.ProductJSON) > 0 {
		update.SetProductJSON(json.RawMessage(l.ProductJSON))
	}
	if len(l.VariantJSON) > 0 {
		update.SetVariantJSON(json.RawMessage(l.VariantJSON))
	}
	if err := update.Exec(ctx); err != nil {
		return domain.Internal("saving Whatnot listing", err)
	}
	return nil
}

func (r *WhatnotListingRepo) forItem(ctx context.Context, itemID string) (*generated.WhatnotProduct, error) {
	return r.client.WhatnotProduct.Query().
		Where(whatnotproduct.HasItemWith(item.ID(itemID))).
		Only(ctx)
}

// setOrClear writes a non-empty string and clears the column otherwise.
func setOrClear[U any](v string, set func(string) U, clear func() U) {
	if v == "" {
		clear()
		return
	}
	set(v)
}

func toWhatnotListing(itemID string, row *generated.WhatnotProduct) domain.WhatnotListing {
	return domain.WhatnotListing{
		ItemID:           itemID,
		Status:           domain.WhatnotStatus(row.Status),
		ProductID:        deref(row.ProductID),
		VariantID:        deref(row.VariantID),
		ProductURL:       deref(row.ProductURL),
		CategoryID:       row.CategoryID,
		PushedTitle:      deref(row.PushedTitle),
		PushedPriceCents: row.PushedPriceCents,
		LastError:        deref(row.LastError),
		SyncedAt:         row.SyncedAt,
		ProductJSON:      row.ProductJSON,
		VariantJSON:      row.VariantJSON,
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
