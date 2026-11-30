package fakes

import (
	"context"
	"strconv"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports"
)

var (
	_ ports.WhatnotListingRepository = (*FakeWhatnotListingRepo)(nil)
	_ ports.WhatnotGateway           = (*FakeWhatnotGateway)(nil)
)

// FakeWhatnotListingRepo is an in-memory ports.WhatnotListingRepository.
type FakeWhatnotListingRepo struct {
	Err error
	// Saves counts writes, so a test can tell a resumed push from a fresh one.
	Saves int

	rows map[string]domain.WhatnotListing
}

// NewWhatnotListingRepo returns an empty listing repository.
func NewWhatnotListingRepo() *FakeWhatnotListingRepo {
	return &FakeWhatnotListingRepo{rows: map[string]domain.WhatnotListing{}}
}

func (r *FakeWhatnotListingRepo) GetForItem(_ context.Context, itemID string) (domain.WhatnotListing, bool, error) {
	if r.Err != nil {
		return domain.WhatnotListing{}, false, r.Err
	}
	l, ok := r.rows[itemID]
	return l, ok, nil
}

func (r *FakeWhatnotListingRepo) Save(_ context.Context, l domain.WhatnotListing) error {
	if r.Err != nil {
		return r.Err
	}
	r.Saves++
	r.rows[l.ItemID] = l
	return nil
}

// FakeWhatnotGateway is an in-memory ports.WhatnotGateway. Each step can be
// made to fail on its own, and every call is recorded.
type FakeWhatnotGateway struct {
	CreateErr, VariantErr, PriceErr, StockErr error

	// Drafts are the products CreateProduct was asked for, in order.
	Drafts []domain.WhatnotDraft
	// Prices and Stock record the last value set per variant id.
	Prices map[string]int64
	Stock  map[string]int
	// StockKeys are the idempotency keys SetStock saw, in order.
	StockKeys []string
}

// NewWhatnotGateway returns a gateway on which every step succeeds.
func NewWhatnotGateway() *FakeWhatnotGateway {
	return &FakeWhatnotGateway{Prices: map[string]int64{}, Stock: map[string]int{}}
}

func (g *FakeWhatnotGateway) CreateProduct(_ context.Context, d domain.WhatnotDraft) (ports.WhatnotProduct, error) {
	if g.CreateErr != nil {
		return ports.WhatnotProduct{}, g.CreateErr
	}
	g.Drafts = append(g.Drafts, d)
	id := "wnp" + strconv.Itoa(len(g.Drafts))
	return ports.WhatnotProduct{
		ID:  id,
		URL: "https://whatnot.example/products/" + id,
		Raw: []byte(`{"id":"` + id + `"}`),
	}, nil
}

func (g *FakeWhatnotGateway) FirstVariant(_ context.Context, productID string) (ports.WhatnotVariant, error) {
	if g.VariantErr != nil {
		return ports.WhatnotVariant{}, g.VariantErr
	}
	id := productID + "-v1"
	return ports.WhatnotVariant{ID: id, Raw: []byte(`{"id":"` + id + `"}`)}, nil
}

func (g *FakeWhatnotGateway) SetPrice(_ context.Context, _, variantID string, cents int64) (ports.WhatnotVariant, error) {
	if g.PriceErr != nil {
		return ports.WhatnotVariant{}, g.PriceErr
	}
	g.Prices[variantID] = cents
	return ports.WhatnotVariant{ID: variantID, Raw: []byte(`{"id":"` + variantID + `","priced":true}`)}, nil
}

func (g *FakeWhatnotGateway) SetStock(_ context.Context, variantID string, quantity int, key string) error {
	if g.StockErr != nil {
		return g.StockErr
	}
	g.Stock[variantID] = quantity
	g.StockKeys = append(g.StockKeys, key)
	return nil
}
