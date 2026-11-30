//go:build integration

package routes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// N-7's behavioural half, which needs real rows: the delete operation is scoped
// by BOTH path ids, so a request naming one item and another item's photo
// removes nothing from either. Written from spec.json's security criterion
// (N-7, and I-5's "a photo row belongs to exactly one item"), not from the
// implementation.
//
// The route's registration under the Access-guarded /admin prefix — and its
// two-required-path-parameter shape — is asserted without a database in
// item_images_delete_t7_test.go; this file supplies the row-level proof.

// TestN7ADeleteNamingOneItemCannotRemoveAnotherItemsPhoto issues a DELETE
// naming item A — a live draft, so neither the liveness check nor the draft
// gate would refuse it — with item B's photo id. The operation is scoped by
// both ids, so B's photo is not resolvable from A's own photo sequence: the
// answer is the same not-found a nonexistent id gives, and neither item's rows
// move.
func TestN7ADeleteNamingOneItemCannotRemoveAnotherItemsPhoto(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	gen := client.GetDBFromContext(context.Background())

	base, _ := imageServer(t, client)

	itemA := seedItem(t, gen, "item A")
	itemB := seedItem(t, gen, "item B")

	// A live draft, so the request would otherwise be allowed through.
	setStatus(t, gen, itemA, "draft")
	aPhoto := seedPhoto(t, gen, itemA, "items/a.jpg", 0)

	// B's photo: the id under test.
	bPhoto := seedPhoto(t, gen, itemB, "items/b.jpg", 0)

	status, detail := deletePhoto(t, base, itemA, bPhoto)
	require.Equal(t, http.StatusNotFound, status,
		"a foreign photo id must read as not-found, never as a refusal that shows it exists elsewhere")
	require.Equal(t, "photo not found", detail)

	require.Equal(t, []string{bPhoto}, liveIDs(t, gen, itemB),
		"the request naming item A removed item B's photo")
	require.Equal(t, []string{aPhoto}, liveIDs(t, gen, itemA),
		"the request removed a row from the item it named")
}

// t7ListPhotos reads the item's photo strip over the wire: the list route's
// output, which is the client's view of the live sequence.
func t7ListPhotos(t *testing.T, base, itemID string) []ItemImageOutput {
	t.Helper()
	res, err := http.Get(base + "/admin/items/" + itemID + "/images")
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	var listed []ItemImageOutput
	require.NoError(t, json.Unmarshal(body, &listed))
	return listed
}

// t7CoverURL reads the admin item view's cover URL, the surface the shop front
// and inventory list derive their thumbnail from.
func t7CoverURL(t *testing.T, base, itemID string) *string {
	t.Helper()
	res, err := http.Get(base + "/admin/items/" + itemID)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	var out ItemOutput
	require.NoError(t, json.Unmarshal(body, &out))
	return out.CoverImageURL
}

// t7AssertContiguous asserts I-1 over the wire: the strip the client reads back
// holds unique, contiguous display_order values 0..n-1.
func t7AssertContiguous(t *testing.T, listed []ItemImageOutput) {
	t.Helper()
	orders := make([]int, 0, len(listed))
	for _, img := range listed {
		orders = append(orders, img.DisplayOrder)
	}
	sort.Ints(orders)
	require.Equal(t, len(listed), len(orders))
	for i, want := range orders {
		require.Equal(t, i, want,
			"I-1 over the wire: live orders are %v, want 0..%d", orders, len(listed)-1)
	}
}

// I-1, I-2 and S-36 hold over the HTTP surface, not just at the app layer: a
// fixed script of four deletes against a four-photo draft, reading the strip
// and the cover back over the wire after each one. Deterministic by design —
// the randomized interleavings are T6's, at the application layer; T7's claim
// is that the HTTP adapter preserves the invariant the app layer guarantees.
func TestT7I1I2AndS36HoldOverTheWire(t *testing.T) {
	client := testDB(t)
	truncate(t, client)
	ctx := context.Background()
	gen := client.GetDBFromContext(ctx)

	base, _ := imageServer(t, client)
	itemID := seedItem(t, gen, "wire invariants")

	// Four live photos at orders 0..3; the order-0 row is the cover.
	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		ids = append(ids, seedPhoto(t, gen, itemID, "items/"+string(rune('a'+i))+".jpg", i))
	}

	t7AssertContiguous(t, t7ListPhotos(t, base, itemID))

	// The cover URL is stable across repeated reads of the same state (I-2).
	cover := t7CoverURL(t, base, itemID)
	require.NotNil(t, cover, "a four-photo item has a cover")
	require.Equal(t, cover, t7CoverURL(t, base, itemID), "I-2: the cover changed between reads")

	// Delete the cover, then a middle row, then the maximum-order row: every
	// renumber boundary the app layer owns. After each, exactly one row is gone
	// (S-36) and the remaining orders are contiguous (I-1).
	for step, target := range []string{ids[0], ids[2], ids[3]} {
		status, detail := deletePhoto(t, base, itemID, target)
		require.Equal(t, http.StatusNoContent, status, "step %d detail: %s", step, detail)

		listed := t7ListPhotos(t, base, itemID)
		require.Len(t, listed, 4-(step+1),
			"S-36: a single request must remove exactly one photo")
		t7AssertContiguous(t, listed)
		for _, img := range listed {
			require.NotEqual(t, target, img.ID, "the named photo survived the delete")
		}

		// Two further reads must return the same cover (I-2).
		first := t7CoverURL(t, base, itemID)
		require.Equal(t, first, t7CoverURL(t, base, itemID),
			"I-2: the cover is not deterministic after step %d", step)
		require.NotNil(t, first, "a non-empty item still has a cover")
	}

	// The last delete leaves zero photos: no cover, and the strip reads empty.
	status, _ := deletePhoto(t, base, itemID, ids[1])
	require.Equal(t, http.StatusNoContent, status)
	require.Empty(t, t7ListPhotos(t, base, itemID))
	require.Nil(t, t7CoverURL(t, base, itemID), "I-2: a zero-photo item has no cover")
}
