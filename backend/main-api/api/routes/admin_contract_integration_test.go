//go:build integration

// Integration tests for the admin API's wire contract: the filters the
// inventory list sends, the shapes the schema refuses, the status codes a
// duplicate name gets, and the bodies every create answers with. They run
// through the registered handlers against the local Postgres, not against
// hand-written Ent queries — the point is the transcription in between.
package routes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"net/http/httptest"

	"github.com/stretchr/testify/require"
)

func TestAdminListFiltersThroughTheAPI(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	placeID := decodeID(t, api.Post("/admin/selling-places", map[string]any{"name": "Whatnot"}))
	otherPlace := decodeID(t, api.Post("/admin/selling-places", map[string]any{"name": "Local store"}))
	labelID := decodeID(t, api.Post("/admin/labels", map[string]any{"name": "Glassware"}))

	bowl := decodeItem(t, api.Post("/admin/items", map[string]any{
		"name":              "jadeite mixing bowl",
		"selling_place_ids": []string{placeID},
		"label_ids":         []string{labelID},
	}).Body.Bytes())
	lamp := decodeItem(t, api.Post("/admin/items", map[string]any{
		"name":              "brass lamp",
		"selling_place_ids": []string{otherPlace},
	}).Body.Bytes())
	require.Equal(t, 200, api.Patch("/admin/items/"+lamp.ID, map[string]any{
		"name": lamp.Name, "status": "listed",
	}).Code)

	list := func(query string) []ItemOutput {
		t.Helper()
		res := api.Get("/admin/items" + query)
		require.Equal(t, http.StatusOK, res.Code, "body: %s", res.Body.String())
		var out []ItemOutput
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
		return out
	}

	names := func(items []ItemOutput) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.Name)
		}
		return out
	}

	require.ElementsMatch(t, []string{"jadeite mixing bowl", "brass lamp"}, names(list("")))
	require.Equal(t, []string{"jadeite mixing bowl"}, names(list("?query=jadeite")))
	require.Equal(t, []string{"jadeite mixing bowl"}, names(list("?place_id="+placeID)))
	require.Equal(t, []string{"jadeite mixing bowl"}, names(list("?label_id="+labelID)))
	require.Equal(t, []string{"jadeite mixing bowl"}, names(list(fmt.Sprintf("?number=%d", bowl.Number))))
	require.Equal(t, fmt.Sprintf("%d. jadeite mixing bowl", bowl.Number), bowl.Title)
	require.Equal(t, []string{"brass lamp"}, names(list("?status=listed")))
	require.Equal(t, []string{"jadeite mixing bowl"}, names(list("?status=draft")))
	require.Empty(t, list("?place_id="+placeID+"&status=listed"), "filters narrow together")
	require.Empty(t, list("?query=nothing-like-this"))

	// Newest first, the order the list groups rely on.
	both := list("")
	require.Equal(t, lamp.ID, both[0].ID, "newest first")
	require.Equal(t, bowl.ID, both[1].ID)

	// An unparseable status is refused by the schema before it reaches the repo.
	require.Equal(t, http.StatusUnprocessableEntity, api.Get("/admin/items?status=pending").Code)
}

// The one field intake insists on, enforced by the route schema.
func TestItemNameIsRequiredAndBounded(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	require.Equal(t, http.StatusUnprocessableEntity,
		api.Post("/admin/items", map[string]any{"name": ""}).Code, "an empty name is refused")
	require.Equal(t, http.StatusUnprocessableEntity,
		api.Post("/admin/items", map[string]any{}).Code, "a missing name is refused")
	require.Equal(t, http.StatusUnprocessableEntity,
		api.Post("/admin/items", map[string]any{"name": strings.Repeat("x", 301)}).Code,
		"301 characters is over the limit")

	ok := api.Post("/admin/items", map[string]any{"name": strings.Repeat("x", 300)})
	require.Equal(t, http.StatusOK, ok.Code, "300 characters is the limit, not past it")
}

// Money crosses the wire as USD cents, as an integer. A fractional cent is not
// a rounding question here — the schema refuses it outright.
func TestMoneyIsIntegerCents(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	created := decodeItem(t, api.Post("/admin/items", map[string]any{
		"name":                   "jadeite mug",
		"acquisition_cost_cents": 1250,
		"listing_price_cents":    4599,
	}).Body.Bytes())
	require.EqualValues(t, 1250, *created.AcquisitionCostCents)
	require.EqualValues(t, 4599, *created.ListingPriceCents)

	// Read it back: still cents, not a float that lost a penny on the way.
	fetched := decodeItem(t, api.Get("/admin/items/"+created.ID).Body.Bytes())
	require.EqualValues(t, 4599, *fetched.ListingPriceCents)

	require.Equal(t, http.StatusUnprocessableEntity, api.Post("/admin/items", map[string]any{
		"name": "fractional", "listing_price_cents": 45.99,
	}).Code, "a float price is refused rather than silently truncated")
}

// Place and label names are unique, and the API says so with a 409 rather than
// leaking a constraint error as a 500.
func TestDuplicateTaxonomyNameIs409(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	require.Equal(t, http.StatusOK, api.Post("/admin/selling-places", map[string]any{"name": "Flea market"}).Code)
	dup := api.Post("/admin/selling-places", map[string]any{"name": "Flea market"})
	require.Equal(t, http.StatusConflict, dup.Code, "body: %s", dup.Body.String())
	require.Contains(t, dup.Body.String(), "already exists")

	require.Equal(t, http.StatusOK, api.Post("/admin/labels", map[string]any{"name": "Glassware"}).Code)
	dupLabel := api.Post("/admin/labels", map[string]any{"name": "Glassware"})
	require.Equal(t, http.StatusConflict, dupLabel.Code, "body: %s", dupLabel.Body.String())
	require.Contains(t, dupLabel.Body.String(), "already exists")
}

// A bodyless huma response 204s and returns the fields as headers, which once
// broke every inline "Add place/label". Every create the PWA reads answers
// with a JSON body.
func TestEveryCreateReturnsAJSONBody(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	placeID := decodeID(t, api.Post("/admin/selling-places", map[string]any{"name": "Whatnot"}))

	item := api.Post("/admin/items", map[string]any{"name": "jadeite mug"})
	require.Equal(t, http.StatusOK, item.Code)
	require.NotEmpty(t, item.Body.Bytes(), "the item create carries a body")
	created := decodeItem(t, item.Body.Bytes())
	require.NotEmpty(t, created.ID)

	sold := api.Post("/admin/items/"+created.ID+"/sold", map[string]any{
		"sold_at":          "2026-03-04T00:00:00Z",
		"sold_price_cents": 4500,
		"sold_place_id":    placeID,
	})
	require.Equal(t, http.StatusOK, sold.Code, "body: %s", sold.Body.String())
	require.NotEmpty(t, sold.Body.Bytes(), "the mark-sold response carries a body")
	require.Equal(t, "sold", decodeItem(t, sold.Body.Bytes()).Status)
}

// decodeID reads the id out of a create response.
func decodeID(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
	require.NotEmpty(t, out.ID, "create response carried no id: %s", res.Body.String())
	return out.ID
}

// BR-SALE-005, the known bug: creating an item directly as `sold` validates
// that a place was given but never stores it. This test asserts today's
// divergent behaviour on purpose — so the divergence is visible, and so
// fixing it fails here first and the registry row gets updated with it.
func TestCreateAsSoldValidatesThePlaceButDoesNotStoreIt(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	placeID := decodeID(t, api.Post("/admin/selling-places", map[string]any{"name": "Whatnot"}))

	created := decodeItem(t, api.Post("/admin/items", map[string]any{
		"name":             "sold before intake",
		"status":           "sold",
		"sold_place_id":    placeID,
		"sold_price_cents": 4500,
	}).Body.Bytes())
	require.Equal(t, "sold", created.Status)

	fetched := decodeItem(t, api.Get("/admin/items/"+created.ID).Body.Bytes())
	require.Nil(t, fetched.SoldPlaceID,
		"known bug (BR-SALE-005): the place is validated for presence and then dropped")
	require.Nil(t, fetched.SoldPlace)

	// The validation half of the rule does work: without a place it is a 400.
	missing := api.Post("/admin/items", map[string]any{
		"name": "no place", "status": "sold",
	})
	require.Equal(t, http.StatusBadRequest, missing.Code, "body: %s", missing.Body.String())
}

// Anything that is not a domain error is a 500 with no detail: a dead database
// must not spill its driver error onto the wire. Closing the pool underneath a
// live server is the cheapest way to produce a genuine repository failure.
func TestRepositoryFailureIs500WithoutDetail(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	api := testAPI(t, client)

	// Prove the wiring works before breaking it, so a 500 below is the closed
	// pool and not a mistake in the setup.
	require.Equal(t, http.StatusOK, api.Get("/admin/items").Code)
	require.NoError(t, client.Raw().Close())

	res := api.Get("/admin/items")
	require.Equal(t, http.StatusInternalServerError, res.Code, "body: %s", res.Body.String())

	body := res.Body.String()
	require.Contains(t, body, "unexpected error occurred", "the client still gets a usable error")
	for _, leak := range []string{"sql:", "pgx", "postgres", "database is closed", "listing items"} {
		require.NotContains(t, strings.ToLower(body), leak,
			"the 500 body leaks the underlying failure: %s", body)
	}
}
