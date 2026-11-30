//go:build integration

// Integration tests for the photo repository's locking writes. They run
// against the local Docker Postgres (task up) and skip cleanly when the
// database is unreachable.
package ent

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	db_platform "main-api/db"
	"main-api/db/generated"
	"main-api/db/generated/item"
	"main-api/db/generated/itemimage"
	"main-api/internal/app/domain"

	"github.com/stretchr/testify/require"
)

const localDBURL = "postgres://postgres:postgres@localhost:5432/maindb?sslmode=disable"

// testDB opens the local integration database or skips when it is not up.
func testDB(t *testing.T) *db_platform.Client {
	t.Helper()
	url := os.Getenv("MAIN_DB_URL")
	if url == "" {
		url = localDBURL
	}
	client, err := db_platform.NewClient(db_platform.ClientConfig{ConnectionString: url})
	require.NoError(t, err, "cannot open DB; is the local docker stack up? (task up)")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Raw().PingContext(ctx); err != nil {
		t.Skipf("database unreachable, skipping integration test: %v", err)
	}
	t.Cleanup(func() { _ = client.Raw().Close() })
	return client
}

func truncateImages(t *testing.T, client *db_platform.Client) {
	t.Helper()
	_, err := client.Raw().Exec(`TRUNCATE items, item_images, labels, item_labels, selling_places, item_selling_places, users CASCADE`)
	require.NoError(t, err)
}

func seedItem(t *testing.T, gen *generated.Client, ownerID string) string {
	t.Helper()
	row, err := gen.Item.Create().
		SetNumber(1).
		SetOwnerID(ownerID).
		SetName("vase").
		SetDescription("a vase").
		SetCategory("Decor").
		SetCondition("Good").
		SetAcquisitionCostCents(100).
		SetListingPriceCents(200).
		SetStatus("draft").
		Save(context.Background())
	require.NoError(t, err)
	return row.ID
}

func seedOwner(t *testing.T, gen *generated.Client) string {
	t.Helper()
	id, err := NewOwnerRepo(gen).EnsureBuiltinOwner(context.Background())
	require.NoError(t, err)
	return id
}

func seedPhoto(t *testing.T, gen *generated.Client, itemID string, order int) string {
	t.Helper()
	row, err := gen.ItemImage.Create().
		SetItemID(itemID).
		SetUploadBucket("bucket").
		SetUploadKey("items/" + itemID + "/k").
		SetContentType("image/jpeg").
		SetDisplayOrder(order).
		Save(context.Background())
	require.NoError(t, err)
	return row.ID
}

func liveIDs(t *testing.T, gen *generated.Client, itemID string) []string {
	t.Helper()
	rows, err := gen.ItemImage.Query().
		Where(itemimage.HasItemWith(item.ID(itemID)), itemimage.DeletedAtIsNil()).
		Order(generated.Asc(itemimage.FieldDisplayOrder)).
		All(context.Background())
	require.NoError(t, err)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func orderOf(t *testing.T, gen *generated.Client, id string) int {
	t.Helper()
	row, err := gen.ItemImage.Get(context.Background(), id)
	require.NoError(t, err)
	return row.DisplayOrder
}

// TestLockItemBlocksASecondWriter proves Postgres really honours the per-item
// lock the adapter takes: while one transaction holds it, the adapter's write
// on another connection cannot proceed. This is the assertion that closes the
// fake/real gap — a fake models the lock, only this shows the real adapter asks
// for it and the database enforces it.
func TestLockItemBlocksASecondWriter(t *testing.T) {
	client := testDB(t)
	truncateImages(t, client)
	ctx := context.Background()
	gen := client.GetDBFromContext(ctx)
	itemID := seedItem(t, gen, seedOwner(t, gen))
	a := seedPhoto(t, gen, itemID, 0)
	b := seedPhoto(t, gen, itemID, 1)

	// A holder transaction takes and keeps the item's lock.
	holder, err := client.Raw().BeginTx(ctx, &sql.TxOptions{})
	require.NoError(t, err)
	defer func() { _ = holder.Rollback() }()
	_, err = holder.ExecContext(ctx, `SELECT id FROM items WHERE id = $1 FOR UPDATE`, itemID)
	require.NoError(t, err, "holder could not take the lock")

	// The adapter's own write opens its own transaction and connection, and
	// blocks on the same lock. A short deadline turns the block into a definite
	// error.
	repo := NewItemImageRepo(gen)
	blockedCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	err = repo.HardDeleteAndRenumber(blockedCtx, itemID, a, []string{a, b},
		[]domain.ImageOrder{{ImageID: b, DisplayOrder: 0}})
	if err == nil {
		t.Fatal("the adapter's write took a lock the holder already held")
	}

	// Nothing was written by the blocked attempt, and releasing the holder lets
	// the same call through.
	require.ElementsMatch(t, []string{a, b}, liveIDs(t, gen, itemID))
	require.NoError(t, holder.Rollback())

	require.NoError(t, repo.HardDeleteAndRenumber(ctx, itemID, a,
		[]string{a, b}, []domain.ImageOrder{{ImageID: b, DisplayOrder: 0}}))
	require.ElementsMatch(t, []string{b}, liveIDs(t, gen, itemID))
	require.Equal(t, 0, orderOf(t, gen, b))
}

// TestHardDeleteAndRenumberRefusesAStaleSnapshot proves the refusal over the
// real adapter: when the live set changes between the caller's read and the
// write, the write changes nothing. This is the atomic half of the validation
// (the re-read happens under the lock, before any write).
func TestHardDeleteAndRenumberRefusesAStaleSnapshot(t *testing.T) {
	client := testDB(t)
	truncateImages(t, client)
	gen := client.GetDBFromContext(context.Background())
	itemID := seedItem(t, gen, seedOwner(t, gen))
	a := seedPhoto(t, gen, itemID, 0)
	b := seedPhoto(t, gen, itemID, 1)

	// Another writer adds a photo after the caller took its snapshot.
	c := seedPhoto(t, gen, itemID, 2)

	repo := NewItemImageRepo(gen)
	err := repo.HardDeleteAndRenumber(context.Background(), itemID, a,
		[]string{a, b}, []domain.ImageOrder{{ImageID: b, DisplayOrder: 0}})
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		t.Fatalf("err = %v, want the stale photo set", err)
	}

	// Nothing was written: every row survives and every order is as it was.
	require.ElementsMatch(t, []string{a, b, c}, liveIDs(t, gen, itemID))
	require.Equal(t, 0, orderOf(t, gen, a))
	require.Equal(t, 1, orderOf(t, gen, b))
	require.Equal(t, 2, orderOf(t, gen, c))
}

// TestHardDeleteAndRenumberCommitsDeleteAndRenumber verifies the happy path
// against Postgres, so the fake's compaction matches real rows.
func TestHardDeleteAndRenumberCommitsDeleteAndRenumber(t *testing.T) {
	client := testDB(t)
	truncateImages(t, client)
	gen := client.GetDBFromContext(context.Background())
	itemID := seedItem(t, gen, seedOwner(t, gen))
	a := seedPhoto(t, gen, itemID, 0)
	b := seedPhoto(t, gen, itemID, 1)
	c := seedPhoto(t, gen, itemID, 2)

	repo := NewItemImageRepo(gen)
	err := repo.HardDeleteAndRenumber(context.Background(), itemID, b,
		[]string{a, b, c},
		[]domain.ImageOrder{{ImageID: a, DisplayOrder: 0}, {ImageID: c, DisplayOrder: 1}},
	)
	require.NoError(t, err)

	require.ElementsMatch(t, []string{a, c}, liveIDs(t, gen, itemID))
	require.Equal(t, 0, orderOf(t, gen, a))
	require.Equal(t, 1, orderOf(t, gen, c))
}
