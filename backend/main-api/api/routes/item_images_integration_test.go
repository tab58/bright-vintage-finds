//go:build integration

// Integration tests for the photo routes. Unlike the rest of this suite they
// drive a real net/http server through the **humago** adapter, because that is
// the adapter the service runs on (`tab58/huma-http-server` wires
// `humago.New`) and multipart buffering is adapter-specific: `humatest` uses
// `humaflow`, whose `MultipartMaxMemory` is a different variable entirely. A
// humatest upload would pass while production still 422'd.
package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"

	db_platform "main-api/db"
	"main-api/db/generated"
	"main-api/internal/app"
	"main-api/internal/app/domain"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/stretchr/testify/require"
)

// imageServer starts the photo routes on the production adapter and returns
// the base URL plus the bytes the store received.
func imageServer(t *testing.T, client *db_platform.Client) (string, *[]byte) {
	t.Helper()
	uploaded := &[]byte{}
	store := recordingStore{
		stubStore: stubStore{url: "https://storage.example"},
		uploaded:  uploaded,
	}
	return serveImageRoutes(t, newApp(client, store)), uploaded
}

func serveImageRoutes(t *testing.T, application *app.Application) string {
	t.Helper()
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("test", "1.0.0"))
	RegisterItemCRUD(api, application)
	RegisterItemImageRoutes(api, application)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// recordingStore keeps the uploaded bytes so a test can prove the whole file
// reached the object store, not just the first 8 KiB.
type recordingStore struct {
	stubStore
	uploaded *[]byte
}

func (s recordingStore) UploadFile(_ context.Context, _, _ string, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	*s.uploaded = b
	return nil
}

// photoBody builds a real multipart body the way a browser does, including the
// per-part Content-Type the route's schema requires.
func photoBody(t *testing.T, filename, contentType string, size int) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	require.NoError(t, err)

	// Recognisable bytes, so a truncated upload is visible in the assertion.
	_, err = part.Write(bytes.Repeat([]byte("vintage!"), size/8))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return &buf, w.FormDataContentType()
}

// postPhoto returns the status and the body together: a response body can only
// be read once, and an assertion message that reads it would eat it.
func postPhoto(t *testing.T, base, itemID, filename, contentType string, size int) (int, []byte) {
	t.Helper()
	body, ct := photoBody(t, filename, contentType, size)
	req, err := http.NewRequest(http.MethodPost, base+"/admin/items/"+itemID+"/images", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", ct)

	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()

	out, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, out
}

// seedItem creates one item straight through Ent, for tests whose subject is
// the photo route rather than item creation.
func seedItem(t *testing.T, gen *generated.Client, name string) string {
	t.Helper()
	ctx := context.Background()
	owner, err := ensureOwner(ctx, gen)
	require.NoError(t, err)
	it, err := gen.Item.Create().SetName(name).SetOwnerID(owner).Save(ctx)
	require.NoError(t, err)
	return it.ID
}

// The route accepts a real multipart photo, stores the object and answers with
// the stored row. This is the whole point of BR-PHOTO-014: nothing else in the
// suite ever registered these routes.
func TestUploadItemImageOverHTTP(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base, uploaded := imageServer(t, client)
	itemID := seedItem(t, gen, "jadeite mug")

	status, body := postPhoto(t, base, itemID, "bowl.jpg", "image/jpeg", 4096)
	require.Equal(t, http.StatusOK, status, "body: %s", body)

	var out ItemImageOutput
	require.NoError(t, json.Unmarshal(body, &out))
	require.Equal(t, "bucket", out.UploadBucket)
	require.True(t, strings.HasPrefix(out.UploadKey, "items/"+itemID+"/"), "key is scoped to the item: %s", out.UploadKey)
	require.Equal(t, ".jpg", filepath.Ext(out.UploadKey), "the filename's extension wins")
	require.Equal(t, "bowl.jpg", out.Filename)
	require.Equal(t, "image/jpeg", out.ContentType)
	require.Equal(t, 0, out.DisplayOrder)
	require.Empty(t, out.URL, "the upload response carries no view URL; the client already has the bytes")

	require.Len(t, *uploaded, 4096, "the whole file reached the object store")

	rows, err := gen.ItemImage.Query().All(context.Background())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, out.UploadKey, rows[0].UploadKey)
}

// The regression this rule exists for. humago buffers only 8 KiB by default
// and spills the rest to a temp file; the production image is FROM scratch and
// has no /tmp, so every real photo failed with 422 "cannot read multipart
// form". Pointing TMPDIR at a directory that does not exist reproduces that
// filesystem exactly: this passes only while the whole upload stays in memory.
func TestUploadLargePhotoNeverTouchesTheFilesystem(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base, uploaded := imageServer(t, client)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "no-such-dir"))
	itemID := seedItem(t, gen, "brass lamp")

	// Far over humago's 8 KiB default, far under the 15 MB cap.
	const size = 512 << 10
	status, body := postPhoto(t, base, itemID, "lamp.jpg", "image/jpeg", size)
	require.Equal(t, http.StatusOK, status,
		"a spill to a non-existent /tmp would 422 here; body: %s", body)
	require.Len(t, *uploaded, size)

	require.EqualValues(t, domain.MaxImageBytes, humago.MultipartMaxMemory,
		"registering the routes raises the adapter's in-memory limit to the upload cap")
}

// Uploads queue behind each other: the second photo takes the next display
// order, and the list route hands both back with fresh presigned URLs.
func TestUploadedPhotosListInDisplayOrderWithURLs(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base, _ := imageServer(t, client)
	itemID := seedItem(t, gen, "oak chair")

	status, body := postPhoto(t, base, itemID, "one.jpg", "image/jpeg", 1024)
	require.Equal(t, http.StatusOK, status, "body: %s", body)
	status, body = postPhoto(t, base, itemID, "two.png", "image/png", 1024)
	require.Equal(t, http.StatusOK, status, "body: %s", body)

	res, err := http.Get(base + "/admin/items/" + itemID + "/images")
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	listBody, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	var listed []ItemImageOutput
	require.NoError(t, json.Unmarshal(listBody, &listed))

	require.Len(t, listed, 2)
	require.Equal(t, 0, listed[0].DisplayOrder)
	require.Equal(t, 1, listed[1].DisplayOrder)
	require.Equal(t, ".png", filepath.Ext(listed[1].UploadKey))
	for _, img := range listed {
		require.Equal(t, "https://storage.example/"+img.UploadKey, img.URL,
			"every listed photo carries a presigned view URL")
	}
}

// An upload against an item that does not exist is refused before any storage
// is spent.
func TestUploadToAMissingItemIsRefusedBeforeStorage(t *testing.T) {
	client := testDB(t)
	truncate(t, client)

	base, uploaded := imageServer(t, client)

	status, body := postPhoto(t, base, "2abcNoSuchItemKSUID000000", "ghost.jpg", "image/jpeg", 1024)
	require.Equal(t, http.StatusNotFound, status, "body: %s", body)
	require.Empty(t, *uploaded, "no object is written for an item that is not there")
}

// The 413 and 503 kinds are the two the HTTP layer never proved it maps: every
// other status is asserted somewhere in this suite. Both live on this route.
func TestUploadOverTheCapIs413(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base, uploaded := imageServer(t, client)
	itemID := seedItem(t, gen, "oversize photo")

	status, body := postPhoto(t, base, itemID, "huge.jpg", "image/jpeg", domain.MaxImageBytes+8)
	require.Equal(t, http.StatusRequestEntityTooLarge, status, "body: %s", body)
	require.Contains(t, string(body), "image exceeds 15 MB",
		"the wording comes from the domain, not from huma")
	require.Empty(t, *uploaded, "an oversize upload never reaches the store")
}

// Without object storage the photo use cases answer 503 rather than
// dereferencing a nil store. Production never registers these routes in that
// state (BR-OPS-005), so this wires them deliberately: the rule under test is
// the domain-kind → status mapping, not the registration.
func TestPhotoRoutesWithoutStorageAre503(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base := serveImageRoutes(t, newApp(client, nil))
	itemID := seedItem(t, gen, "no storage")

	status, body := postPhoto(t, base, itemID, "bowl.jpg", "image/jpeg", 1024)
	require.Equal(t, http.StatusServiceUnavailable, status, "body: %s", body)
	require.Contains(t, string(body), "object storage is not configured")

	res, err := http.Get(base + "/admin/items/" + itemID + "/images")
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
}
