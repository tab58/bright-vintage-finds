package whatnot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"main-api/internal/app/domain"
	client "main-api/internal/clients/whatnot"
)

// call is one request the stand-in Whatnot received.
type call struct {
	method, path string
	body         map[string]any
}

// standIn serves canned replies per "METHOD path" and records every request.
// Whatnot documents no sandbox, so this is as close as a test gets.
func standIn(t *testing.T, replies map[string]string) (*Gateway, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := call{method: r.Method, path: r.URL.Path}
		_ = json.Unmarshal(raw, &c.body)
		calls = append(calls, c)

		reply, ok := replies[r.Method+" "+r.URL.Path]
		if !ok {
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)

	c, err := client.New(srv.URL, "wn_pat_tk_test", nil)
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	return New(c), &calls
}

func TestCreateProductSendsTheDraftInWhatnotsShape(t *testing.T) {
	g, calls := standIn(t, map[string]string{
		"POST /products": `{"id":"prod_1","url":"https://whatnot.example/p/prod_1","title":"5. duck"}`,
	})

	got, err := g.CreateProduct(context.Background(), domain.WhatnotDraft{
		Title:         "5. duck",
		Description:   "hand carved",
		ExternalID:    "itm_1",
		CategoryID:    "cat_1",
		ImageURLs:     []string{"https://storage.test/a.jpg", "https://storage.test/b.jpg"},
		HasDimensions: true,
		Length:        6, Width: 3, Height: 4,
		Unit:     domain.UnitCm,
		WeightOz: 18.5,
	})
	if err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	if got.ID != "prod_1" || got.URL != "https://whatnot.example/p/prod_1" || !strings.Contains(string(got.Raw), `"prod_1"`) {
		t.Errorf("product = %+v raw=%s", got, got.Raw)
	}

	body := (*calls)[0].body
	if body["title"] != "5. duck" || body["description"] != "hand carved" || body["external_id"] != "itm_1" {
		t.Errorf("body = %v", body)
	}
	if id := body["category"].(map[string]any)["id"]; id != "cat_1" {
		t.Errorf("category id = %v", id)
	}
	media := body["media"].([]any)
	if len(media) != 2 || media[0].(map[string]any)["url"] != "https://storage.test/a.jpg" {
		t.Errorf("media = %v, want both photos, cover first", media)
	}
	profile := body["dimension_profile"].(map[string]any)
	weight, dims := profile["weight"].(map[string]any), profile["dimensions"].(map[string]any)
	if weight["value"] != 18.5 || weight["unit"] != "ounce" {
		t.Errorf("weight = %v", weight)
	}
	if dims["length"] != 6.0 || dims["width"] != 3.0 || dims["height"] != 4.0 || dims["unit"] != "centimeter" {
		t.Errorf("dimensions = %v", dims)
	}
}

func TestCreateProductDefaultsToInches(t *testing.T) {
	g, calls := standIn(t, map[string]string{"POST /products": `{"id":"prod_1"}`})
	if _, err := g.CreateProduct(context.Background(), domain.WhatnotDraft{
		Title: "t", CategoryID: "c", HasDimensions: true, Length: 1, Width: 1, Height: 1, Unit: domain.UnitInch, WeightOz: 1,
	}); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	dims := (*calls)[0].body["dimension_profile"].(map[string]any)["dimensions"].(map[string]any)
	if dims["unit"] != "inch" {
		t.Errorf("unit = %v, want inch", dims["unit"])
	}
	if _, sent := (*calls)[0].body["media"]; sent {
		t.Error("an item with no photos should send no media")
	}
}

func TestCreateProductWithoutDimensionsSendsOnlyTheWeight(t *testing.T) {
	g, calls := standIn(t, map[string]string{"POST /products": `{"id":"prod_1"}`})
	if _, err := g.CreateProduct(context.Background(), domain.WhatnotDraft{
		Title: "t", CategoryID: "c", Unit: domain.UnitInch, WeightOz: 8,
	}); err != nil {
		t.Fatalf("CreateProduct: %v", err)
	}
	profile := (*calls)[0].body["dimension_profile"].(map[string]any)
	if weight := profile["weight"].(map[string]any); weight["value"] != 8.0 || weight["unit"] != "ounce" {
		t.Errorf("weight = %v", weight)
	}
	// Not a box of zeros: the key is absent, which is how Whatnot's own
	// weight-only profiles look.
	if _, sent := profile["dimensions"]; sent {
		t.Errorf("dimensions sent for an item that has none: %v", profile["dimensions"])
	}
}

func TestCreateProductFailures(t *testing.T) {
	draft := domain.WhatnotDraft{Title: "t", CategoryID: "c"}

	g, _ := standIn(t, nil)
	if _, err := g.CreateProduct(context.Background(), draft); err == nil || !strings.Contains(err.Error(), "creating the product") {
		t.Errorf("upstream 500: err = %v", err)
	}

	g, _ = standIn(t, map[string]string{"POST /products": `{}`})
	if _, err := g.CreateProduct(context.Background(), draft); err == nil || !strings.Contains(err.Error(), "no product id") {
		t.Errorf("empty reply: err = %v", err)
	}
}

func TestFirstVariant(t *testing.T) {
	g, _ := standIn(t, map[string]string{
		"GET /products/prod_1/variants": `{"data":[{"id":"var_1","product_id":"prod_1"}]}`,
	})
	got, err := g.FirstVariant(context.Background(), "prod_1")
	if err != nil || got.ID != "var_1" || !strings.Contains(string(got.Raw), `"var_1"`) {
		t.Errorf("variant = %+v, err = %v", got, err)
	}

	g, _ = standIn(t, map[string]string{"GET /products/prod_1/variants": `{"data":[]}`})
	if _, err := g.FirstVariant(context.Background(), "prod_1"); err == nil || !strings.Contains(err.Error(), "lists none yet") {
		t.Errorf("no variants: err = %v", err)
	}
}

func TestSetPriceSendsDollarsAsADecimalString(t *testing.T) {
	g, calls := standIn(t, map[string]string{
		"PATCH /products/prod_1/variants": `{"variants":[{"id":"var_1","price":{"amount":"45.05","currency":"USD"}}],"errors":[]}`,
	})
	got, err := g.SetPrice(context.Background(), "prod_1", "var_1", 4505)
	if err != nil || got.ID != "var_1" || !strings.Contains(string(got.Raw), "45.05") {
		t.Fatalf("variant = %+v raw=%s err=%v", got, got.Raw, err)
	}
	patch := (*calls)[0].body["variants"].([]any)[0].(map[string]any)
	price := patch["price"].(map[string]any)
	if patch["id"] != "var_1" || price["amount"] != "45.05" || price["currency"] != "USD" {
		t.Errorf("patch = %v", patch)
	}

	g, _ = standIn(t, map[string]string{
		"PATCH /products/prod_1/variants": `{"variants":[],"errors":[{"id":"var_1","code":"variant_not_editable","message":"locked"}]}`,
	})
	if _, err := g.SetPrice(context.Background(), "prod_1", "var_1", 100); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("refused patch: err = %v", err)
	}
}

func TestSetStock(t *testing.T) {
	g, calls := standIn(t, map[string]string{
		"POST /inventory/set": `{"results":[{"variant_id":"var_1","idempotency_key":"k1","status":"applied"}]}`,
	})
	if err := g.SetStock(context.Background(), "var_1", 1, "k1"); err != nil {
		t.Fatalf("SetStock: %v", err)
	}
	item := (*calls)[0].body["items"].([]any)[0].(map[string]any)
	if item["variant_id"] != "var_1" || item["quantity"] != 1.0 || item["idempotency_key"] != "k1" {
		t.Errorf("item = %v", item)
	}

	g, _ = standIn(t, map[string]string{
		"POST /inventory/set": `{"results":[{"variant_id":"var_1","status":"not_editable"}]}`,
	})
	if err := g.SetStock(context.Background(), "var_1", 1, "k1"); err == nil || !strings.Contains(err.Error(), "not_editable") {
		t.Errorf("refused: err = %v", err)
	}
}
