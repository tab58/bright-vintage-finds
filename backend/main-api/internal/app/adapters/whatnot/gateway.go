// Package whatnot implements ports.WhatnotGateway over the Whatnot Seller API
// client. It is the only place that turns the application's idea of a product
// into Whatnot's request shapes.
package whatnot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports"
	client "main-api/internal/clients/whatnot"
)

var _ ports.WhatnotGateway = (*Gateway)(nil)

// Gateway pushes products through a Whatnot client.
type Gateway struct {
	client *client.Client
}

// New returns a gateway over the given client.
func New(c *client.Client) *Gateway { return &Gateway{client: c} }

func (g *Gateway) CreateProduct(ctx context.Context, d domain.WhatnotDraft) (ports.WhatnotProduct, error) {
	media := make([]client.Media, 0, len(d.ImageURLs))
	for _, u := range d.ImageURLs {
		media = append(media, client.Media{URL: u, Alt: d.Title})
	}
	// A weight is always sent; a size only when the item has one. Whatnot's
	// own profiles for this seller are weight-only.
	profile := client.DimensionProfile{
		Weight: &client.Weight{Value: d.WeightOz, Unit: client.WeightOunce},
	}
	if d.HasDimensions {
		unit := client.DimensionInch
		if d.Unit == domain.UnitCm {
			unit = client.DimensionCentimeter
		}
		profile.Dimensions = &client.Dimensions{Length: d.Length, Width: d.Width, Height: d.Height, Unit: unit}
	}

	product, err := g.client.CreateProduct(ctx, client.CreateProductRequest{
		Title:            d.Title,
		Description:      d.Description,
		ExternalID:       d.ExternalID,
		Category:         client.Category{ID: d.CategoryID},
		Media:            media,
		DimensionProfile: profile,
	})
	if err != nil {
		return ports.WhatnotProduct{}, fmt.Errorf("creating the product: %w", err)
	}
	if product.ID == "" {
		return ports.WhatnotProduct{}, errors.New("creating the product: Whatnot returned no product id")
	}
	return ports.WhatnotProduct{ID: product.ID, URL: product.URL, Raw: raw(product)}, nil
}

func (g *Gateway) FirstVariant(ctx context.Context, productID string) (ports.WhatnotVariant, error) {
	page, err := g.client.ListVariants(ctx, productID, client.ListParams{})
	if err != nil {
		return ports.WhatnotVariant{}, fmt.Errorf("reading the product's variant: %w", err)
	}
	if len(page.Data) == 0 || page.Data[0].ID == "" {
		return ports.WhatnotVariant{}, errors.New("reading the product's variant: Whatnot lists none yet; retry in a moment")
	}
	return ports.WhatnotVariant{ID: page.Data[0].ID, Raw: raw(page.Data[0])}, nil
}

func (g *Gateway) SetPrice(ctx context.Context, productID, variantID string, cents int64) (ports.WhatnotVariant, error) {
	result, err := g.client.UpdateVariants(ctx, productID, client.UpdateVariantsRequest{
		Variants: []client.VariantPatch{{
			ID:    variantID,
			Price: &client.Money{Amount: fmt.Sprintf("%d.%02d", cents/100, cents%100), Currency: "USD"},
		}},
	})
	if err != nil {
		return ports.WhatnotVariant{}, fmt.Errorf("setting the price: %w", err)
	}
	if len(result.Errors) > 0 {
		return ports.WhatnotVariant{}, fmt.Errorf("setting the price: %s (%s)", result.Errors[0].Message, result.Errors[0].Code)
	}
	variant := ports.WhatnotVariant{ID: variantID}
	if len(result.Variants) > 0 {
		variant.Raw = raw(result.Variants[0])
	}
	return variant, nil
}

func (g *Gateway) SetStock(ctx context.Context, variantID string, quantity int, idempotencyKey string) error {
	results, err := g.client.SetInventory(ctx, []client.SetInventoryItem{{
		VariantID:      variantID,
		Quantity:       quantity,
		IdempotencyKey: idempotencyKey,
	}})
	if err != nil {
		return fmt.Errorf("setting the stock: %w", err)
	}
	if len(results) == 0 || !results[0].OK() {
		status := client.InventoryStatus("no result")
		if len(results) > 0 {
			status = results[0].Status
		}
		return fmt.Errorf("setting the stock: Whatnot answered %q", status)
	}
	return nil
}

// raw re-encodes a decoded reply for storage. Marshalling a struct the client
// just decoded cannot fail; a nil result simply stores nothing.
func raw(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
