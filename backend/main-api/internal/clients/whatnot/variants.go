package whatnot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

const maxVariantPatches = 10 // patches per variant update

// Money is an amount in major currency units, e.g. {"42.00", "USD"}. The
// amount is a decimal string so no precision is lost in transit.
type Money struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"` // ISO 4217
}

// SelectedOption is one option value a variant stands for, e.g. Color: Green.
type SelectedOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	ValueID string `json:"value_id"`
	Value   string `json:"value"`
}

// VariantInventory is a variant's stock at the default location.
type VariantInventory struct {
	AvailableQuantity int `json:"available_quantity"`
}

// ProductVariant is one sellable combination of a product's options. Its ID is
// what SetInventory and AdjustInventory address, and Inventory is the only
// place the API reports stock.
type ProductVariant struct {
	ID              string           `json:"id"`
	ProductID       string           `json:"product_id"`
	SKU             string           `json:"sku"`
	ExternalID      string           `json:"external_id"`
	SelectedOptions []SelectedOption `json:"selected_options"`
	// Price is nil until the variant is priced. It applies under the
	// product's transaction type (buy-it-now price or auction start price).
	Price           *Money           `json:"price"`
	CountryOfOrigin string           `json:"country_of_origin"`
	Inventory       VariantInventory `json:"inventory"`
	Media           []Media          `json:"media"`
}

// VariantPatch is a partial update of one variant: a nil or empty field is
// left unchanged. SKU and ExternalID (max 255 characters) are cleared by
// pointing them at an empty string, which is sent as null.
type VariantPatch struct {
	ID         string
	SKU        *string
	ExternalID *string
	Price      *Money
	// CountryOfOrigin is ISO 3166-1 alpha-2.
	CountryOfOrigin string
	// Media replaces the variant's image; send one item. A variant image
	// cannot be removed, and a new one is ingested asynchronously.
	Media []Media
}

// MarshalJSON writes only the fields that were set, turning an empty SKU or
// ExternalID into the null Whatnot reads as "clear".
func (p VariantPatch) MarshalJSON() ([]byte, error) {
	m := map[string]any{"id": p.ID}
	if p.SKU != nil {
		m["sku"] = nullIfEmpty(*p.SKU)
	}
	if p.ExternalID != nil {
		m["external_id"] = nullIfEmpty(*p.ExternalID)
	}
	if p.Price != nil {
		m["price"] = p.Price
	}
	if p.CountryOfOrigin != "" {
		m["country_of_origin"] = p.CountryOfOrigin
	}
	if len(p.Media) > 0 {
		m["media"] = p.Media
	}
	return json.Marshal(m)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// UpdateVariantsRequest patches up to 10 of a product's variants, each id at
// most once.
type UpdateVariantsRequest struct {
	Variants []VariantPatch `json:"variants"`
	// AllowPartialUpdates applies the valid patches and reports the rest in
	// VariantBatchResult.Errors. When false, one invalid patch rejects the
	// whole batch with a 422 and nothing is written.
	AllowPartialUpdates bool `json:"allow_partial_updates,omitempty"`
}

// VariantErrorCode is why a variant patch was not applied.
type VariantErrorCode string

const (
	VariantNotFound            VariantErrorCode = "variant_not_found"
	VariantNotEditable         VariantErrorCode = "variant_not_editable"
	VariantsNotSupported       VariantErrorCode = "variants_not_supported"
	VariantPricingTypeMismatch VariantErrorCode = "pricing_transaction_type_mismatch"
)

// VariantError is one patch that was not applied.
type VariantError struct {
	ID      string           `json:"id"`
	Code    VariantErrorCode `json:"code"`
	Message string           `json:"message"`
}

// VariantBatchResult is the outcome of UpdateVariants. Variants holds the
// updated variants in input order; Errors is only ever filled when
// AllowPartialUpdates was set.
type VariantBatchResult struct {
	Variants []ProductVariant `json:"variants"`
	Errors   []VariantError   `json:"errors"`
}

// ListVariants returns one page of a product's variants, with each variant's
// price and available quantity. Scope: read:inventory.
func (c *Client) ListVariants(ctx context.Context, productID string, params ListParams) (Page[ProductVariant], error) {
	var out Page[ProductVariant]
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	q, err := params.query()
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/products/"+id+"/variants", q, nil, &out)
	return out, err
}

// GetVariant returns one variant. Scope: read:inventory.
func (c *Client) GetVariant(ctx context.Context, productID, variantID string) (ProductVariant, error) {
	var out ProductVariant
	pid, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	vid, err := pathID("variant id", variantID)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/products/"+pid+"/variants/"+vid, nil, nil, &out)
	return out, err
}

// UpdateVariants patches a product's variants (price, SKU, external id,
// country of origin, image). With AllowPartialUpdates a nil error means the
// request was accepted, not that every patch applied: check the result's
// Errors. Scope: write:inventory.
func (c *Client) UpdateVariants(ctx context.Context, productID string, req UpdateVariantsRequest) (VariantBatchResult, error) {
	var out VariantBatchResult
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	if n := len(req.Variants); n < 1 || n > maxVariantPatches {
		return out, fmt.Errorf("whatnot: a variant update takes 1-%d patches, got %d", maxVariantPatches, n)
	}
	seen := make(map[string]bool, len(req.Variants))
	for i, p := range req.Variants {
		if p.ID == "" {
			return out, fmt.Errorf("whatnot: variant patch %d: id is required", i)
		}
		if seen[p.ID] {
			return out, errors.New("whatnot: variant id " + p.ID + " is patched more than once")
		}
		seen[p.ID] = true
	}
	err = c.do(ctx, http.MethodPatch, "/products/"+id+"/variants", nil, req, &out)
	return out, err
}
