package whatnot

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const variantJSON = `{
	"id": "0b1c", "product_id": "12", "sku": "BOWL-GRN", "external_id": null,
	"selected_options": [{"id": "o1", "name": "Color", "value_id": "ov1", "value": "Green"}],
	"price": {"amount": "42.00", "currency": "USD"},
	"country_of_origin": null,
	"inventory": {"available_quantity": 3},
	"media": [{"id": "m1", "url": "https://cdn/v.jpg", "alt": null}]
}`

func assertVariant(t *testing.T, v ProductVariant) {
	t.Helper()
	assert.Equal(t, "0b1c", v.ID)
	assert.Equal(t, "12", v.ProductID)
	assert.Equal(t, "BOWL-GRN", v.SKU)
	assert.Empty(t, v.ExternalID)
	assert.Equal(t, "Green", v.SelectedOptions[0].Value)
	assert.Equal(t, Money{Amount: "42.00", Currency: "USD"}, *v.Price)
	assert.Equal(t, 3, v.Inventory.AvailableQuantity)
	assert.Equal(t, "https://cdn/v.jpg", v.Media[0].URL)
}

func TestListVariants(t *testing.T) {
	c, rec := newTestClient(t, http.StatusOK, `{"data":[`+variantJSON+`],"next_cursor":"next"}`)
	page, err := c.ListVariants(context.Background(), "12", ListParams{Limit: 50, Cursor: "c"})
	require.NoError(t, err)
	assert.Equal(t, "cursor=c&limit=50", rec.query)
	assert.Equal(t, "next", page.NextCursor)
	require.Len(t, page.Data, 1)
	assertVariant(t, page.Data[0])
}

func TestGetVariant(t *testing.T) {
	c, _ := newTestClient(t, http.StatusOK, variantJSON)
	got, err := c.GetVariant(context.Background(), "12", "0b1c")
	require.NoError(t, err)
	assertVariant(t, got)

	c, _ = newTestClient(t, http.StatusOK, `{"id":"v","product_id":"12","sku":null,"external_id":null,
		"selected_options":[],"price":null,"country_of_origin":null,"inventory":{"available_quantity":0},"media":[]}`)
	got, err = c.GetVariant(context.Background(), "12", "v")
	require.NoError(t, err)
	assert.Nil(t, got.Price, "an unpriced variant has no price")
	assert.Zero(t, got.Inventory.AvailableQuantity)
}

func TestUpdateVariantsBody(t *testing.T) {
	tests := []struct {
		name     string
		req      UpdateVariantsRequest
		wantBody string
	}{
		{"id only changes nothing",
			UpdateVariantsRequest{Variants: []VariantPatch{{ID: "v1"}}},
			`{"variants":[{"id":"v1"}]}`},
		{"price and sku",
			UpdateVariantsRequest{Variants: []VariantPatch{{ID: "v1", SKU: ptr("S-1"), Price: &Money{Amount: "42.00", Currency: "USD"}}}},
			`{"variants":[{"id":"v1","sku":"S-1","price":{"amount":"42.00","currency":"USD"}}]}`},
		{"empty sku and external id are cleared with null",
			UpdateVariantsRequest{Variants: []VariantPatch{{ID: "v1", SKU: ptr(""), ExternalID: ptr("")}}},
			`{"variants":[{"id":"v1","sku":null,"external_id":null}]}`},
		{"external id, origin and image",
			UpdateVariantsRequest{Variants: []VariantPatch{{ID: "v1", ExternalID: ptr("item_1"), CountryOfOrigin: "US",
				Media: []Media{{URL: "https://example.com/v.jpg"}}}}},
			`{"variants":[{"id":"v1","external_id":"item_1","country_of_origin":"US","media":[{"url":"https://example.com/v.jpg"}]}]}`},
		{"partial updates across two variants",
			UpdateVariantsRequest{AllowPartialUpdates: true, Variants: []VariantPatch{{ID: "v1", SKU: ptr("a")}, {ID: "v2", SKU: ptr("b")}}},
			`{"variants":[{"id":"v1","sku":"a"},{"id":"v2","sku":"b"}],"allow_partial_updates":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusMultiStatus, `{"variants":[]}`)
			_, err := c.UpdateVariants(context.Background(), "12", tt.req)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantBody, rec.body)
		})
	}
}

func TestUpdateVariantsResult(t *testing.T) {
	c, _ := newTestClient(t, http.StatusMultiStatus, `{"variants":[`+variantJSON+`],"errors":[
		{"id":"gone","code":"variant_not_found","message":"No such variant."}
	]}`)
	got, err := c.UpdateVariants(context.Background(), "12", UpdateVariantsRequest{
		AllowPartialUpdates: true,
		Variants:            []VariantPatch{{ID: "0b1c", SKU: ptr("BOWL-GRN")}, {ID: "gone", SKU: ptr("x")}},
	})
	require.NoError(t, err, "a 207 with a failed patch is not a client error")
	require.Len(t, got.Variants, 1)
	assertVariant(t, got.Variants[0])
	require.Len(t, got.Errors, 1)
	assert.Equal(t, VariantError{ID: "gone", Code: VariantNotFound, Message: "No such variant."}, got.Errors[0])

	c, _ = newTestClient(t, http.StatusMultiStatus, `{"variants":[`+variantJSON+`],"errors":null}`)
	got, err = c.UpdateVariants(context.Background(), "12", UpdateVariantsRequest{Variants: []VariantPatch{{ID: "0b1c"}}})
	require.NoError(t, err)
	assert.Empty(t, got.Errors)
}

func TestVariantPatchesAreValidatedBeforeAnyRequest(t *testing.T) {
	eleven := make([]VariantPatch, 11)
	for i := range eleven {
		eleven[i] = VariantPatch{ID: string(rune('a' + i))}
	}
	tests := []struct {
		name    string
		patches []VariantPatch
		wantErr bool
	}{
		{"no patches", nil, true},
		{"eleven patches", eleven, true},
		{"no id", []VariantPatch{{SKU: ptr("x")}}, true},
		{"the same id twice", []VariantPatch{{ID: "v1"}, {ID: "v1"}}, true},
		{"ten patches", eleven[:10], false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusMultiStatus, `{"variants":[]}`)
			_, err := c.UpdateVariants(context.Background(), "12", UpdateVariantsRequest{Variants: tt.patches})
			if tt.wantErr {
				require.Error(t, err)
				assert.Zero(t, rec.calls)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 1, rec.calls)
		})
	}
}
