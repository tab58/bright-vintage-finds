package api

import (
	"sort"
	"testing"

	"main-api/internal/app"
	"main-api/internal/app/ports"
	"main-api/internal/app/ports/fakes"

	server "github.com/tab58/huma-http-server"
	hconfig "github.com/tab58/huma-http-server/config"
	"github.com/tab58/huma-http-server/router"
)

func testConfig() server.ServerConfig {
	return server.ServerConfig{
		ServiceName:        "main-api",
		ServiceVersion:     "1.0.0",
		ServiceDescription: "test",
		Environment:        hconfig.AppModeDevelopment,
	}
}

// paths returns the registered OpenAPI paths, sorted, so a test can state
// exactly what a given wiring serves.
func paths(t *testing.T, a *app.Application) []string {
	t.Helper()
	srv := NewServer(testConfig(), router.MapAuthInfoBuilder, a)
	out := []string{}
	for path := range srv.API().OpenAPI().Paths {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func contains(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

// inventoryApp wires an application over the in-memory fakes, with object
// storage only when a store is given.
func inventoryApp(store ports.ImageStore) *app.Application {
	return app.New(app.Config{
		Items:  fakes.NewItemRepo(),
		Images: fakes.NewItemImageRepo(),
		Labels: fakes.NewLabelRepo(),
		Places: fakes.NewSellingPlaceRepo(),
		Owner:  fakes.NewOwnerRepo(),
		Store:  store,
	})
}

// Without a database there is no application at all: the server still boots,
// and serves only the platform healthcheck.
func TestWithoutAnApplicationOnlyPlatformRoutesAreServed(t *testing.T) {
	got := paths(t, nil)

	if len(got) != 1 || got[0] != "/healthz" {
		t.Fatalf("paths = %v, want only /healthz", got)
	}
}

// The photo routes are registered only when object storage is configured —
// the rest of the inventory API does not depend on it. The delete route lives
// on this same gate: without storage the router has no handler for it and
// answers 404 (S-19).
func TestImageRoutesAreRegisteredOnlyWithStorage(t *testing.T) {
	const upload = "/admin/items/{id}/images"
	const remove = "/admin/items/{id}/images/{image_id}"

	withStorage := paths(t, inventoryApp(fakes.NewImageStore("https://storage.example")))
	if !contains(withStorage, upload) {
		t.Errorf("paths with storage = %v, want %s registered", withStorage, upload)
	}
	if !contains(withStorage, remove) {
		t.Errorf("paths with storage = %v, want %s registered", withStorage, remove)
	}

	withoutStorage := paths(t, inventoryApp(nil))
	if contains(withoutStorage, upload) {
		t.Errorf("paths without storage = %v, want %s skipped", withoutStorage, upload)
	}
	if contains(withoutStorage, remove) {
		t.Errorf("paths without storage = %v, want %s skipped", withoutStorage, remove)
	}

	// Everything else is there either way.
	for _, want := range []string{"/healthz", "/admin/items", "/admin/items/{id}", "/admin/selling-places", "/admin/labels", "/public/items", "/public/filters"} {
		if !contains(withoutStorage, want) {
			t.Errorf("paths without storage = %v, want %s registered", withoutStorage, want)
		}
	}
}
