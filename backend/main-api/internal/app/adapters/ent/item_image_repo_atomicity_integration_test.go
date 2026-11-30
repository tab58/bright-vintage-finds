//go:build integration

// The forced mid-transition failure the atomicity requirement binds: the row
// delete and the renumber are one transaction, so when the write cannot commit
// neither half is observable. There is no constraint on item_images.display_order
// to trip deliberately, so the failure is forced the way a real one would be: a
// second connection holds a row lock on a surviving sibling, which makes the
// renumber UPDATE fail while the row delete has already run inside the same
// transaction. The stored state must then be exactly what it was before.
package ent

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"main-api/internal/app/domain"

	"github.com/stretchr/testify/require"
)

func TestHardDeleteAndRenumberRollsBackWhenTheRenumberCannotCommit(t *testing.T) {
	client := testDB(t)
	truncateImages(t, client)
	ctx := context.Background()
	gen := client.GetDBFromContext(ctx)
	itemID := seedItem(t, gen, seedOwner(t, gen))
	a := seedPhoto(t, gen, itemID, 0)
	b := seedPhoto(t, gen, itemID, 1)

	// A sibling row is locked by another connection, so this transaction's
	// renumber UPDATE of that row cannot proceed and fails on the deadline.
	holder, err := client.Raw().BeginTx(ctx, &sql.TxOptions{})
	require.NoError(t, err)
	defer func() { _ = holder.Rollback() }()
	_, err = holder.ExecContext(ctx, `SELECT id FROM item_images WHERE id = $1 FOR UPDATE`, b)
	require.NoError(t, err, "holder could not take the sibling's row lock")

	repo := NewItemImageRepo(gen)
	blockedCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	err = repo.HardDeleteAndRenumber(blockedCtx, itemID, a,
		[]string{a, b}, []domain.ImageOrder{{ImageID: b, DisplayOrder: 0}})
	require.Error(t, err, "the atomic write reported success without committing the renumber")
	// A renumber failure is an internal failure, which is what the route layer
	// maps to the 500-class answer of S-22.
	require.Equal(t, domain.KindInternal, domain.KindOf(err))

	// Fully before, not half after: the row delete that ran inside the failed
	// transaction rolled back with it, and every order is as it was (S-22).
	require.ElementsMatch(t, []string{a, b}, liveIDs(t, gen, itemID))
	require.Equal(t, 0, orderOf(t, gen, a))
	require.Equal(t, 1, orderOf(t, gen, b))

	// The same request then completes, leaving a gap-free sequence (S-23).
	require.NoError(t, holder.Rollback())
	require.NoError(t, repo.HardDeleteAndRenumber(ctx, itemID, a,
		[]string{a, b}, []domain.ImageOrder{{ImageID: b, DisplayOrder: 0}}))
	require.ElementsMatch(t, []string{b}, liveIDs(t, gen, itemID))
	require.Equal(t, 0, orderOf(t, gen, b))
}
