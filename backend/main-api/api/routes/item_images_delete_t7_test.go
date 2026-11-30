package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"main-api/internal/app"
	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/stretchr/testify/require"
)

// T7 review-layer tests for the HTTP surface of the single-photo delete,
// written from spec.json (S-19 and the non-behavioral criteria N-7 and N-8),
// not from the implementation. They need no database: S-19 is a route
// registration fact and N-7/N-8 are facts about the operation's shape on the
// wire, so the whole file drives the in-memory fakes.
//
// N-7's behavioural half — that a request naming one item and another item's
// photo removes nothing — needs real rows and lives in the integration-tagged
// sibling, item_images_delete_t7_integration_test.go.

// t7Wiring is the in-memory application plus the concrete fakes a test reads
// back, so an assertion can prove nothing was looked up or written.
type t7Wiring struct {
	app    *app.Application
	items  *fakes.FakeItemRepo
	images *fakes.FakeItemImageRepo
}

// t7NewWiring wires the application over the in-memory fakes, with object
// storage only when a store is given — exactly the two shapes api/register.go
// distinguishes on a.HasImageStore().
func t7NewWiring(store *fakes.FakeImageStore) t7Wiring {
	items := fakes.NewItemRepo()
	images := fakes.NewItemImageRepo()
	cfg := app.Config{
		Items:  items,
		Images: images,
		Labels: fakes.NewLabelRepo(),
		Places: fakes.NewSellingPlaceRepo(),
		Owner:  fakes.NewOwnerRepo(),
	}
	if store != nil {
		cfg.Store = store
	}
	return t7Wiring{app: app.New(cfg), items: items, images: images}
}

// t7Serve starts the given registration function on the production adapter
// (humago over a ServeMux), the same adapter the photo suite drives.
func t7Serve(t *testing.T, register func(huma.API, *app.Application), w t7Wiring) (huma.API, string) {
	t.Helper()
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("test", "1.0.0"))
	register(api, w.app)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return api, srv.URL
}

const t7DeletePath = "/admin/items/{id}/images/{image_id}"

// t7Document is the generated OpenAPI document as JSON, so the assertions read
// the same wire contract the web client's contract test reads rather than
// depending on huma's own Go types.
func t7Document(t *testing.T, api huma.API) map[string]any {
	t.Helper()
	raw, err := api.OpenAPI().MarshalJSON()
	require.NoError(t, err, "marshal the generated OpenAPI document")
	return t7Decode(t, raw)
}

// t7Decode decodes a JSON document, failing the test rather than returning an
// error, so an assertion reads as one statement.
func t7Decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc), "decode the OpenAPI document")
	return doc
}

// t7Paths returns a document's paths object.
func t7Paths(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	paths, ok := doc["paths"].(map[string]any)
	require.True(t, ok, "the document has no paths object: %v", doc)
	return paths
}

// t7Operation returns one operation out of a document.
func t7Operation(t *testing.T, doc map[string]any, path, method string) map[string]any {
	t.Helper()
	item, ok := t7Paths(t, doc)[path].(map[string]any)
	require.True(t, ok, "%s is missing from the document; paths: %v", path, t7PathNames(t, doc))
	op, ok := item[method].(map[string]any)
	require.True(t, ok, "%s %s is missing; the path declares: %v", method, path, t7MethodNames(t, item))
	return op
}

func t7PathNames(t *testing.T, doc map[string]any) []string {
	t.Helper()
	out := make([]string, 0)
	for name := range t7Paths(t, doc) {
		out = append(out, name)
	}
	return out
}

func t7MethodNames(t *testing.T, pathItem map[string]any) []string {
	t.Helper()
	out := make([]string, 0)
	for name := range pathItem {
		out = append(out, name)
	}
	return out
}

// S-19: on a storage-less deployment the delete route is not registered at all,
// so the router answers 404 and no handler runs — nothing is looked up and no
// row is touched. This is the HTTP surface's answer; the application-level
// contract for the same condition is S-19a's 503, asserted elsewhere.
func TestS19StorageLessDeploymentDoesNotServeTheDeleteRoute(t *testing.T) {
	ctx := context.Background()

	// The storage-less wiring production uses: the image routes are never
	// registered, so the router has no DELETE handler for the path.
	w := t7NewWiring(nil)
	api, base := t7Serve(t, RegisterItemCRUD, w)

	_, registered := t7Paths(t, t7Document(t, api))[t7DeletePath]
	require.False(t, registered,
		"a storage-less wiring registered %s; it must not be registered at all", t7DeletePath)

	// A live draft with one live photo, so "nothing was read or written" is
	// observable rather than vacuous.
	item := w.items.Add(domain.Item{Name: "no-storage draft", Status: domain.StatusDraft})
	photo := w.images.Add(domain.ItemImage{ItemID: item.ID, UploadKey: "items/a.jpg", DisplayOrder: 0})

	req, err := http.NewRequest(http.MethodDelete,
		base+"/admin/items/"+item.ID+"/images/"+photo.ID, nil)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusNotFound, res.StatusCode,
		"the router answers 404 for the unregistered delete path")

	// No handler ran: the item is still live, the photo is still there, and the
	// photo sequence was never read.
	live, err := w.items.Get(ctx, item.ID)
	require.NoError(t, err, "the delete reached an item handler: %s is no longer live", item.ID)
	require.Equal(t, domain.StatusDraft, live.Status)

	remaining := w.images.Remaining()
	require.Len(t, remaining, 1)
	require.Equal(t, photo.ID, remaining[0].ID, "the photo row was removed by an unregistered route")

	require.Zero(t, w.images.ListForItemCalls,
		"the router looked the item's photos up for an unregistered route")
}

// N-7: the delete operation lives under /admin — the Cloudflare-Access-guarded
// prefix — and is scoped by BOTH path ids, so there is no cross-item deletion
// and no new public surface.
func TestN7TheDeleteRouteIsAdminScopedByBothPathIds(t *testing.T) {
	w := t7NewWiring(fakes.NewImageStore("https://storage.example"))
	api, _ := t7Serve(t, func(a huma.API, app *app.Application) {
		RegisterItemCRUD(a, app)
		RegisterItemImageRoutes(a, app)
	}, w)

	doc := t7Document(t, api)
	del := t7Operation(t, doc, t7DeletePath, "delete")
	require.Equal(t, "delete-item-image", del["operationId"])

	// The operation is where the document actually puts it: under the
	// Access-guarded /admin prefix, found by its operation id rather than by the
	// path constant this lookup already used.
	require.Equal(t, t7DeletePath, t7PathOfOperation(t, doc, "delete-item-image"),
		"the delete operation is not registered at the admin path")

	// Both ids are required in-path parameters, so the operation cannot resolve
	// a photo by image id alone.
	params := t7Params(t, del)
	require.Len(t, params, 2, "the operation takes path parameters beyond the item and photo ids: %v", params)
	for _, want := range []string{"id", "image_id"} {
		p, ok := params[want]
		require.True(t, ok, "%s is not a parameter of the delete operation: %v", want, params)
		require.Equal(t, "path", p["in"], "%s is not an in-path parameter", want)
		require.Equal(t, true, p["required"], "%s is not required", want)
	}

	// No new public surface: the unauthenticated prefix gained no operation
	// scoped by an image id.
	for path := range t7Paths(t, doc) {
		if strings.HasPrefix(path, "/public/") {
			require.NotContains(t, path, "image_id",
				"the delete operation introduced a public surface at %s", path)
		}
	}
}

// N-8: the new operation is additive. The checked-in contract carries the new
// delete operation, and the two pre-existing image operations (the list and the
// upload) keep their operation ids, their parameters and their response shapes.
//
// The comparison is structural rather than against a previous revision of the
// file: a diff against git history would embed a snapshot that drifts the
// moment anything else about the document changes.
func TestN8TheNewOperationIsAdditiveAndTheImageOperationsAreUnchanged(t *testing.T) {
	doc := t7ReadCheckedInSpec(t)

	t.Run("the delete operation is present with its bodiless 204 and the error model", func(t *testing.T) {
		del := t7Operation(t, doc, t7DeletePath, "delete")
		require.Equal(t, "delete-item-image", del["operationId"])
		require.Equal(t, []string{"id", "image_id"}, t7ParamNames(t, del),
			"the operation's path parameters changed")

		responses := t7Responses(t, del)
		require.Contains(t, responses, "204",
			"a successful delete is a bodiless 204: %v", responses)
		t7AssertErrorModel(t, responses)
	})

	t.Run("the list operation is unchanged", func(t *testing.T) {
		get := t7Operation(t, doc, "/admin/items/{id}/images", "get")
		require.Equal(t, "list-item-images", get["operationId"])
		require.Equal(t, []string{"id"}, t7ParamNames(t, get))

		schema := t7ResponseSchema(t, get, "200", "application/json")
		require.Equal(t, []any{"array", "null"}, schema["type"],
			"the list no longer answers with a nullable array of photos")
		require.Equal(t, "#/components/schemas/ItemImageOutput", t7RefItems(t, schema))
	})

	t.Run("the upload operation is unchanged", func(t *testing.T) {
		post := t7Operation(t, doc, "/admin/items/{id}/images", "post")
		require.Equal(t, "upload-item-image", post["operationId"])
		require.Equal(t, []string{"id"}, t7ParamNames(t, post))

		body, ok := post["requestBody"].(map[string]any)
		require.True(t, ok, "the upload no longer takes a request body")
		content, ok := body["content"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, content, "multipart/form-data",
			"the upload body is no longer multipart/form-data: %v", content)

		schema := t7ResponseSchema(t, post, "200", "application/json")
		require.Equal(t, "#/components/schemas/ItemImageOutput", t7Ref(t, schema))
	})
}

// ---- Local helpers. ----

// t7ReadCheckedInSpec reads the checked-in wire contract, the file the web
// client's contract test reads too.
func t7ReadCheckedInSpec(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testing", "openapi.json"))
	require.NoError(t, err, "read testing/openapi.json")
	return t7Decode(t, raw)
}

// t7Params indexes an operation's declared parameters by name.
func t7Params(t *testing.T, op map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := op["parameters"].([]any)
	require.True(t, ok, "the operation declares no parameters: %v", op)
	out := make(map[string]map[string]any, len(raw))
	for _, p := range raw {
		param, ok := p.(map[string]any)
		require.True(t, ok, "a parameter is not an object: %v", p)
		name, _ := param["name"].(string)
		out[name] = param
	}
	return out
}

// t7ParamNames returns an operation's declared parameter names, in the order
// the document lists them.
func t7ParamNames(t *testing.T, op map[string]any) []string {
	t.Helper()
	raw, ok := op["parameters"].([]any)
	require.True(t, ok, "the operation declares no parameters: %v", op)
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		param, ok := p.(map[string]any)
		require.True(t, ok)
		name, _ := param["name"].(string)
		out = append(out, name)
	}
	return out
}

// t7Responses returns an operation's responses object.
func t7Responses(t *testing.T, op map[string]any) map[string]any {
	t.Helper()
	responses, ok := op["responses"].(map[string]any)
	require.True(t, ok, "the operation declares no responses: %v", op)
	return responses
}

// t7ResponseSchema digs out the schema of one response's media type.
func t7ResponseSchema(t *testing.T, op map[string]any, status, mediaType string) map[string]any {
	t.Helper()
	responses := t7Responses(t, op)
	res, ok := responses[status].(map[string]any)
	require.True(t, ok, "no %s response: %v", status, responses)
	content, ok := res["content"].(map[string]any)
	require.True(t, ok, "the %s response has no content", status)
	media, ok := content[mediaType].(map[string]any)
	require.True(t, ok, "the %s response is not %s", status, mediaType)
	schema, ok := media["schema"].(map[string]any)
	require.True(t, ok, "the %s response has no schema", status)
	return schema
}

// t7AssertErrorModel asserts the operation answers errors with this service's
// error model — the shape every route in the document shares, since huma puts
// the error responses under `default`.
func t7AssertErrorModel(t *testing.T, responses map[string]any) {
	t.Helper()
	def, ok := responses["default"].(map[string]any)
	require.True(t, ok, "no default error response: %v", responses)
	content, ok := def["content"].(map[string]any)
	require.True(t, ok)
	problem, ok := content["application/problem+json"].(map[string]any)
	require.True(t, ok, "the error response is not an RFC 7807 problem document")
	schema, ok := problem["schema"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "#/components/schemas/ErrorModel", t7Ref(t, schema))
}

// t7PathOfOperation finds the path an operation id is registered under, so an
// assertion about where an operation lives reads the document rather than
// restating the path constant it looked it up by.
func t7PathOfOperation(t *testing.T, doc map[string]any, operationID string) string {
	t.Helper()
	for path, item := range t7Paths(t, doc) {
		methods, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, op := range methods {
			operation, ok := op.(map[string]any)
			if !ok {
				continue
			}
			if operation["operationId"] == operationID {
				return path
			}
		}
	}
	t.Fatalf("no operation with id %q in the document; paths: %v", operationID, t7PathNames(t, doc))
	return ""
}

// t7Ref reads a schema's $ref.
func t7Ref(t *testing.T, schema map[string]any) string {
	t.Helper()
	ref, ok := schema["$ref"].(string)
	require.True(t, ok, "the schema carries no $ref: %v", schema)
	return ref
}

// t7RefItems reads the element schema's $ref out of an array schema.
func t7RefItems(t *testing.T, schema map[string]any) string {
	t.Helper()
	items, ok := schema["items"].(map[string]any)
	require.True(t, ok, "the array schema has no items: %v", schema)
	return t7Ref(t, items)
}
