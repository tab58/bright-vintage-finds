package whatnot

import (
	"context"
	"fmt"
	"math"
	"net/http"
)

const (
	maxInventoryItems    = 10  // items per inventory request
	maxIdempotencyKeyLen = 255 // characters
)

// InventoryStatus is what happened to one item of an inventory write.
type InventoryStatus string

const (
	InventoryApplied         InventoryStatus = "applied"
	InventoryAlreadyApplied  InventoryStatus = "already_applied" // same idempotency key seen before
	InventoryVariantNotFound InventoryStatus = "variant_not_found"
	InventoryLevelNotFound   InventoryStatus = "inventory_level_not_found"
	InventoryNotSupported    InventoryStatus = "inventory_not_supported"
	InventoryNotEditable     InventoryStatus = "not_editable"
)

// WarningClampedToZero is the one documented InventoryResult warning: an
// adjustment would have gone below zero and was floored at 0.
const WarningClampedToZero = "result_clamped_to_zero"

// SetInventoryItem sets a variant's available quantity. IdempotencyKey makes a
// retry safe: the same key applies at most once (use a fresh UUID per write).
type SetInventoryItem struct {
	VariantID      string `json:"variant_id"`
	Quantity       int    `json:"quantity"`
	IdempotencyKey string `json:"idempotency_key"`
}

// AdjustInventoryItem changes a variant's available quantity by Delta. A
// result below zero is floored at 0.
type AdjustInventoryItem struct {
	VariantID      string `json:"variant_id"`
	Delta          int    `json:"delta"`
	IdempotencyKey string `json:"idempotency_key"`
}

// InventoryResult is the outcome for one item. The quantities are nil when the
// item was not applied.
type InventoryResult struct {
	VariantID        string          `json:"variant_id"`
	IdempotencyKey   string          `json:"idempotency_key"`
	Status           InventoryStatus `json:"status"`
	PreviousQuantity *int            `json:"previous_quantity"`
	NewQuantity      *int            `json:"new_quantity"`
	Warnings         []string        `json:"warnings"`
}

// OK reports whether the item took effect, now or on an earlier attempt.
func (r InventoryResult) OK() bool {
	return r.Status == InventoryApplied || r.Status == InventoryAlreadyApplied
}

type inventoryRequest[T any] struct {
	Items []T `json:"items"`
}

type inventoryBatchResult struct {
	Results []InventoryResult `json:"results"`
}

// SetInventory sets the available quantity of up to 10 variants. Items apply
// independently: a nil error means the request was accepted, not that every
// item applied, so check each result's OK. Results are in input order.
// Scope: write:inventory.
func (c *Client) SetInventory(ctx context.Context, items []SetInventoryItem) ([]InventoryResult, error) {
	if err := checkBatchSize(len(items)); err != nil {
		return nil, err
	}
	for i, it := range items {
		if err := checkInventoryItem(i, it.VariantID, it.IdempotencyKey); err != nil {
			return nil, err
		}
		if it.Quantity < 0 || it.Quantity > math.MaxInt32 {
			return nil, fmt.Errorf("whatnot: inventory item %d: quantity %d is out of range", i, it.Quantity)
		}
	}
	return c.writeInventory(ctx, "/inventory/set", inventoryRequest[SetInventoryItem]{Items: items})
}

// AdjustInventory changes the available quantity of up to 10 variants by a
// delta. The same per-item semantics as SetInventory. Scope: write:inventory.
func (c *Client) AdjustInventory(ctx context.Context, items []AdjustInventoryItem) ([]InventoryResult, error) {
	if err := checkBatchSize(len(items)); err != nil {
		return nil, err
	}
	for i, it := range items {
		if err := checkInventoryItem(i, it.VariantID, it.IdempotencyKey); err != nil {
			return nil, err
		}
		if it.Delta < -math.MaxInt32 || it.Delta > math.MaxInt32 {
			return nil, fmt.Errorf("whatnot: inventory item %d: delta %d is out of range", i, it.Delta)
		}
	}
	return c.writeInventory(ctx, "/inventory/adjust", inventoryRequest[AdjustInventoryItem]{Items: items})
}

func (c *Client) writeInventory(ctx context.Context, path string, body any) ([]InventoryResult, error) {
	var out inventoryBatchResult
	if err := c.do(ctx, http.MethodPost, path, nil, body, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func checkBatchSize(n int) error {
	if n < 1 || n > maxInventoryItems {
		return fmt.Errorf("whatnot: an inventory request takes 1-%d items, got %d", maxInventoryItems, n)
	}
	return nil
}

func checkInventoryItem(i int, variantID, key string) error {
	if variantID == "" {
		return fmt.Errorf("whatnot: inventory item %d: variant id is required", i)
	}
	if n := len([]rune(key)); n < 1 || n > maxIdempotencyKeyLen {
		return fmt.Errorf("whatnot: inventory item %d: idempotency key must be 1-%d characters", i, maxIdempotencyKeyLen)
	}
	return nil
}
