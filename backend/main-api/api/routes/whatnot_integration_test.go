//go:build integration

// Integration tests for the Whatnot push: the real listing repository against
// Postgres, driven through the registered handlers, with only Whatnot itself
// replaced by the in-memory gateway.
package routes

import (
	"context"
	"errors"
	"net/http"
	"testing"

	db_platform "main-api/db"
	"main-api/db/generated/whatnotproduct"
	"main-api/internal/app"
	entadapter "main-api/internal/app/adapters/ent"
	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

func whatnotAPI(t *testing.T, client *db_platform.Client, gateway *fakes.FakeWhatnotGateway) humatest.TestAPI {
	t.Helper()
	gen := client.GetDBFromContext(context.Background())
	application := app.New(app.Config{
		Items:           entadapter.NewItemRepo(gen),
		Images:          entadapter.NewItemImageRepo(gen),
		Labels:          entadapter.NewLabelRepo(gen),
		Places:          entadapter.NewSellingPlaceRepo(gen),
		Owner:           entadapter.NewOwnerRepo(gen),
		Whatnot:         gateway,
		WhatnotListings: entadapter.NewWhatnotListingRepo(gen),
	})
	_, api := humatest.New(t, huma.DefaultConfig("test", "1.0.0"))
	RegisterItemCRUD(api, application)
	RegisterSellingPlaces(api, application)
	return api
}

func TestListingPushesToWhatnotAndRecordsTheOutcome(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	ctx := context.Background()
	gen := client.GetDBFromContext(ctx)
	gateway := fakes.NewWhatnotGateway()
	api := whatnotAPI(t, client, gateway)

	placeID := decodeID(t, api.Post("/admin/selling-places", map[string]any{"name": "Whatnot"}))
	duck := decodeItem(t, api.Post("/admin/items", map[string]any{
		"name": "little wooden duck", "length": 6, "width": 3, "height": 4, "weight_lbs": 1,
		"selling_place_ids": []string{placeID},
	}).Body.Bytes())
	require.Nil(t, duck.Whatnot, "a draft has not been pushed")

	// Whatnot refuses the first attempt: the item is listed regardless.
	gateway.PriceErr = errors.New("setting the price: 422")
	res := api.Patch("/admin/items/"+duck.ID, map[string]any{
		"name": duck.Name, "status": "listed", "listing_price_cents": 4500,
	})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	listed := decodeItem(t, res.Body.Bytes())
	require.Equal(t, "listed", listed.Status)
	require.NotNil(t, listed.Whatnot)
	require.Equal(t, "failed", listed.Whatnot.Status)
	require.Equal(t, "setting the price: 422", listed.Whatnot.LastError)
	require.Equal(t, "wnp1", listed.Whatnot.ProductID, "the product id survives a later step failing")

	// The retry resumes without creating a second product, and clears the error.
	gateway.PriceErr = nil
	res = api.Post("/admin/items/" + duck.ID + "/whatnot/push")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	synced := decodeItem(t, res.Body.Bytes())
	require.Equal(t, "synced", synced.Whatnot.Status)
	require.Empty(t, synced.Whatnot.LastError)
	require.NotNil(t, synced.Whatnot.SyncedAt)
	require.Len(t, gateway.Drafts, 1)
	require.Equal(t, synced.Title, gateway.Drafts[0].Title)

	// What landed in the table, raw replies included.
	row, err := gen.WhatnotProduct.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, whatnotproduct.StatusSynced, row.Status)
	require.Equal(t, domain.WhatnotCategoryID, row.CategoryID)
	require.Equal(t, "wnp1-v1", *row.VariantID)
	require.Equal(t, int64(4500), *row.PushedPriceCents)
	require.Nil(t, row.LastError)
	require.JSONEq(t, `{"id":"wnp1"}`, string(row.ProductJSON))
	require.JSONEq(t, `{"id":"wnp1-v1","priced":true}`, string(row.VariantJSON))

	// The list carries the status too, and a draft cannot be pushed by hand.
	require.Equal(t, http.StatusOK, api.Patch("/admin/items/"+duck.ID, map[string]any{"name": duck.Name, "status": "draft"}).Code)
	require.Equal(t, http.StatusConflict, api.Post("/admin/items/"+duck.ID+"/whatnot/push").Code)
}
