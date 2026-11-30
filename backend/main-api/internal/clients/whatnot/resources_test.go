package whatnot

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

func TestCreateProduct(t *testing.T) {
	c, rec := newTestClient(t, http.StatusCreated, `{
		"id": "99", "title": "Jadeite bowl", "description": null, "external_id": "item_1",
		"url": "https://www.whatnot.com/dashboard/inventory/99",
		"category": {"id": "7", "name": "Kitchen"},
		"attributes": [{"id": "3", "name": "Era", "value": "1950s"}],
		"options": [], "media": [{"id": "m1", "url": "https://cdn/x.jpg", "alt": null}],
		"dimension_profile": {"id": "5", "weight": {"value": 2.5, "unit": "pound"}, "active": true},
		"hazardous_material": "not_hazardous",
		"created_at": "2026-11-29T10:11:12.000Z", "updated_at": null
	}`)

	got, err := c.CreateProduct(context.Background(), CreateProductRequest{
		Title:      "Jadeite bowl",
		ExternalID: "item_1",
		Category:   Category{ID: "7"},
		Media:      []Media{{URL: "https://example.com/x.jpg"}},
		DimensionProfile: DimensionProfile{
			Weight:     &Weight{Value: 2.5, Unit: WeightPound},
			Dimensions: &Dimensions{Length: 10, Width: 8, Height: 6, Unit: DimensionInch},
		},
	})
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"title": "Jadeite bowl", "external_id": "item_1", "category": {"id": "7"},
		"media": [{"url": "https://example.com/x.jpg"}],
		"dimension_profile": {
			"weight": {"value": 2.5, "unit": "pound"},
			"dimensions": {"length": 10, "width": 8, "height": 6, "unit": "inch"}
		}
	}`, rec.body)

	assert.Equal(t, "99", got.ID)
	assert.Equal(t, "", got.Description)
	assert.Equal(t, "Kitchen", got.Category.Name)
	assert.Equal(t, "1950s", got.Attributes[0].Value)
	assert.Equal(t, "https://cdn/x.jpg", got.Media[0].URL)
	assert.Equal(t, WeightPound, got.DimensionProfile.Weight.Unit)
	assert.Equal(t, HazmatNotHazardous, got.HazardousMaterial)
	assert.Equal(t, time.Date(2026, 11, 29, 10, 11, 12, 0, time.UTC), *got.CreatedAt)
	assert.Nil(t, got.UpdatedAt)
}

func TestCreateProductNeedsATitleAndCategory(t *testing.T) {
	tests := []struct {
		name string
		req  CreateProductRequest
	}{
		{"no title", CreateProductRequest{Category: Category{ID: "7"}}},
		{"no category", CreateProductRequest{Title: "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusCreated, `{}`)
			_, err := c.CreateProduct(context.Background(), tt.req)
			require.Error(t, err)
			assert.Zero(t, rec.calls)
		})
	}
}

func TestUpdateProductSendsOnlySetFields(t *testing.T) {
	tests := []struct {
		name     string
		req      UpdateProductRequest
		wantBody string
	}{
		{"nothing set", UpdateProductRequest{}, `{}`},
		{"title only", UpdateProductRequest{Title: ptr("New")}, `{"title":"New"}`},
		{"empty description is sent", UpdateProductRequest{Description: ptr("")}, `{"description":""}`},
		{"empty media clears", UpdateProductRequest{Media: []Media{}}, `{"media":[]}`},
		{"nil media keeps", UpdateProductRequest{Media: nil, Title: ptr("t")}, `{"title":"t"}`},
		{"category and hazmat", UpdateProductRequest{Category: &Category{ID: "8"}, HazardousMaterial: HazmatStandard},
			`{"category":{"id":"8"},"hazardous_material":"standard"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusOK, `{"title":"x"}`)
			_, err := c.UpdateProduct(context.Background(), "12", tt.req)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantBody, rec.body)
		})
	}
}

func TestListProductsDecodesAPage(t *testing.T) {
	c, _ := newTestClient(t, http.StatusOK, `{"data":[{"id":"1","title":"a"},{"id":"2","title":"b"}],"next_cursor":"abc"}`)
	page, err := c.ListProducts(context.Background(), ListParams{})
	require.NoError(t, err)
	require.Len(t, page.Data, 2)
	assert.Equal(t, "b", page.Data[1].Title)
	assert.Equal(t, "abc", page.NextCursor)

	c, _ = newTestClient(t, http.StatusOK, `{"data":[],"next_cursor":null}`)
	page, err = c.ListProducts(context.Background(), ListParams{})
	require.NoError(t, err)
	assert.Empty(t, page.NextCursor, "a null cursor is the last page")
}

func TestSetInventory(t *testing.T) {
	c, rec := newTestClient(t, http.StatusMultiStatus, `{"results":[
		{"variant_id":"v1","idempotency_key":"k1","status":"applied","previous_quantity":3,"new_quantity":0,"warnings":[]},
		{"variant_id":"v2","idempotency_key":"k2","status":"variant_not_found","previous_quantity":null,"new_quantity":null,"warnings":[]}
	]}`)

	got, err := c.SetInventory(context.Background(), []SetInventoryItem{
		{VariantID: "v1", Quantity: 0, IdempotencyKey: "k1"},
		{VariantID: "v2", Quantity: 4, IdempotencyKey: "k2"},
	})
	require.NoError(t, err, "a 207 with a failed item is not a client error")

	assert.JSONEq(t, `{"items":[
		{"variant_id":"v1","quantity":0,"idempotency_key":"k1"},
		{"variant_id":"v2","quantity":4,"idempotency_key":"k2"}
	]}`, rec.body)

	require.Len(t, got, 2)
	assert.True(t, got[0].OK())
	assert.Equal(t, 3, *got[0].PreviousQuantity)
	assert.Equal(t, 0, *got[0].NewQuantity)
	assert.False(t, got[1].OK())
	assert.Equal(t, InventoryVariantNotFound, got[1].Status)
	assert.Nil(t, got[1].NewQuantity)
}

func TestAdjustInventory(t *testing.T) {
	c, rec := newTestClient(t, http.StatusMultiStatus, `{"results":[
		{"variant_id":"v1","idempotency_key":"k1","status":"already_applied","previous_quantity":1,"new_quantity":0,"warnings":["result_clamped_to_zero"]}
	]}`)

	got, err := c.AdjustInventory(context.Background(), []AdjustInventoryItem{{VariantID: "v1", Delta: -5, IdempotencyKey: "k1"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[{"variant_id":"v1","delta":-5,"idempotency_key":"k1"}]}`, rec.body)
	require.Len(t, got, 1)
	assert.True(t, got[0].OK(), "already_applied is a success")
	assert.Equal(t, []string{"result_clamped_to_zero"}, got[0].Warnings)
}

func TestInventoryItemsAreValidatedBeforeAnyRequest(t *testing.T) {
	ok := SetInventoryItem{VariantID: "v", Quantity: 1, IdempotencyKey: "k"}
	eleven := make([]SetInventoryItem, 11)
	for i := range eleven {
		eleven[i] = ok
	}
	tests := []struct {
		name  string
		items []SetInventoryItem
	}{
		{"no items", nil},
		{"eleven items", eleven},
		{"no variant id", []SetInventoryItem{{Quantity: 1, IdempotencyKey: "k"}}},
		{"no idempotency key", []SetInventoryItem{{VariantID: "v", Quantity: 1}}},
		{"idempotency key too long", []SetInventoryItem{{VariantID: "v", IdempotencyKey: strings.Repeat("k", 256)}}},
		{"negative quantity", []SetInventoryItem{{VariantID: "v", Quantity: -1, IdempotencyKey: "k"}}},
	}
	for _, tt := range tests {
		t.Run("set "+tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusMultiStatus, `{"results":[]}`)
			_, err := c.SetInventory(context.Background(), tt.items)
			require.Error(t, err)
			assert.Zero(t, rec.calls)
		})
	}

	adjust := []struct {
		name  string
		items []AdjustInventoryItem
	}{
		{"no items", nil},
		{"eleven items", make([]AdjustInventoryItem, 11)},
		{"no variant id", []AdjustInventoryItem{{Delta: 1, IdempotencyKey: "k"}}},
		{"no idempotency key", []AdjustInventoryItem{{VariantID: "v", Delta: 1}}},
		{"delta out of range", []AdjustInventoryItem{{VariantID: "v", Delta: math.MaxInt32 + 1, IdempotencyKey: "k"}}},
	}
	for _, tt := range adjust {
		t.Run("adjust "+tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusMultiStatus, `{"results":[]}`)
			_, err := c.AdjustInventory(context.Background(), tt.items)
			require.Error(t, err)
			assert.Zero(t, rec.calls)
		})
	}

	t.Run("ten items and a 255-character key are accepted", func(t *testing.T) {
		c, rec := newTestClient(t, http.StatusMultiStatus, `{"results":[]}`)
		ten := make([]SetInventoryItem, 10)
		for i := range ten {
			ten[i] = SetInventoryItem{VariantID: "v", IdempotencyKey: strings.Repeat("k", 255)}
		}
		_, err := c.SetInventory(context.Background(), ten)
		require.NoError(t, err)
		assert.Equal(t, 1, rec.calls)
	})
}

func TestGetMerchandising(t *testing.T) {
	c, _ := newTestClient(t, http.StatusOK, `{"transaction_type":null,"reserved_for_live":false,"sudden_death":null,"active_in_shows":true}`)
	got, err := c.GetMerchandising(context.Background(), "12")
	require.NoError(t, err)
	assert.Empty(t, got.TransactionType, "null when the product has no listing")
	assert.Nil(t, got.SuddenDeath)
	assert.True(t, got.ActiveInShows)
}

func TestMerchandiseProduct(t *testing.T) {
	tests := []struct {
		name     string
		req      MerchandiseProductRequest
		wantBody string
	}{
		{"nothing set", MerchandiseProductRequest{}, `{}`},
		{"buy it now on the profile shop",
			MerchandiseProductRequest{TransactionType: TransactionBuyItNow, ReserveForLive: ptr(false)},
			`{"transaction_type":"buy_it_now","reserve_for_live":false}`},
		{"auction with sudden death in shows",
			MerchandiseProductRequest{TransactionType: TransactionAuction, SuddenDeath: ptr(true),
				Shows: &ShowsInput{Strategy: ShowsAdd, ShowIDs: []string{"s1", "s2"}}},
			`{"transaction_type":"auction","sudden_death":true,"shows":{"strategy":"ADD","show_ids":["s1","s2"]}}`},
		{"replace with nothing sends an empty list",
			MerchandiseProductRequest{Shows: &ShowsInput{Strategy: ShowsReplace}},
			`{"shows":{"strategy":"REPLACE","show_ids":[]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusOK,
				`{"product_id":"12","transaction_type":"auction","reserved_for_live":true,"sudden_death":true}`)
			got, err := c.MerchandiseProduct(context.Background(), "12", tt.req)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantBody, rec.body)
			assert.Equal(t, "12", got.ProductID)
			assert.Equal(t, TransactionAuction, got.TransactionType)
			assert.True(t, got.ReservedForLive)
			assert.True(t, *got.SuddenDeath)
		})
	}

	t.Run("the caller's request is not modified", func(t *testing.T) {
		c, _ := newTestClient(t, http.StatusOK, `{}`)
		shows := &ShowsInput{Strategy: ShowsReplace}
		_, err := c.MerchandiseProduct(context.Background(), "12", MerchandiseProductRequest{Shows: shows})
		require.NoError(t, err)
		assert.Nil(t, shows.ShowIDs)
	})

	t.Run("more than 25 shows is refused before any request", func(t *testing.T) {
		c, rec := newTestClient(t, http.StatusOK, `{}`)
		_, err := c.MerchandiseProduct(context.Background(), "12",
			MerchandiseProductRequest{Shows: &ShowsInput{Strategy: ShowsAdd, ShowIDs: make([]string, 26)}})
		require.Error(t, err)
		assert.Zero(t, rec.calls)
	})
}

func TestListProductShows(t *testing.T) {
	c, rec := newTestClient(t, http.StatusOK, `{"data":[{
		"id":"3f2b","title":"Friday finds","url":"https://www.whatnot.com/dashboard/live/3f2b","description":null,
		"status":"scheduled","visibility":"public","scheduled_start_at":"2026-12-04T19:00:00.000Z","ended_at":null,
		"thumbnail":{"url":"https://cdn/t.jpg"},"created_at":"2026-11-01T00:00:00.000Z","updated_at":"2026-11-02T00:00:00.000Z"
	}],"next_cursor":"next"}`)

	page, err := c.ListProductShows(context.Background(), "12", ListParams{Limit: 5, Ascending: true})
	require.NoError(t, err)
	assert.Equal(t, "limit=5&reverse=false", rec.query)
	assert.Equal(t, "next", page.NextCursor)
	require.Len(t, page.Data, 1)
	show := page.Data[0]
	assert.Equal(t, "Friday finds", show.Title)
	assert.Equal(t, "scheduled", show.Status)
	assert.Equal(t, time.Date(2026, 12, 4, 19, 0, 0, 0, time.UTC), *show.ScheduledStartAt)
	assert.Nil(t, show.EndedAt)
	assert.Equal(t, "https://cdn/t.jpg", show.Thumbnail.URL)
}
