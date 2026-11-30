package ent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"main-api/db/generated"

	"entgo.io/ent/dialect"
)

// The per-item lock is the whole reason the delete and upload paths cannot
// interleave to a gap or a duplicate display order, and a fake cannot show that
// the real adapter asks Postgres for it. These tests read the SQL the adapter
// emits, so a lost FOR UPDATE fails here rather than in production.

// recordingDriver is a dialect.Driver that captures every query and fails the
// first one, so the lock query is issued and nothing else is attempted.
type recordingDriver struct {
	queries []string
}

func (d *recordingDriver) Tx(context.Context) (dialect.Tx, error) { return d, nil }
func (d *recordingDriver) Close() error                           { return nil }
func (d *recordingDriver) Dialect() string                        { return dialect.Postgres }
func (d *recordingDriver) Commit() error                          { return nil }
func (d *recordingDriver) Rollback() error                        { return nil }
func (d *recordingDriver) Exec(_ context.Context, q string, _ any, _ any) error {
	d.queries = append(d.queries, q)
	return nil
}
func (d *recordingDriver) Query(_ context.Context, q string, _ any, _ any) error {
	d.queries = append(d.queries, q)
	return errors.New("recording driver stops after the query it captured")
}

func TestLockItemSelectsForUpdateOnTheItemRow(t *testing.T) {
	drv := &recordingDriver{}
	client := generated.NewClient(generated.Driver(drv))
	tx, err := client.Tx(context.Background())
	if err != nil {
		t.Fatalf("Tx: %v", err)
	}

	// lockItem is the one helper every locking write calls, so proving it
	// emits FOR UPDATE scoped to the item proves the lock for all of them.
	_ = lockItem(context.Background(), tx, "item-1")

	if len(drv.queries) == 0 {
		t.Fatal("lockItem issued no query")
	}
	sql := drv.queries[0]
	if !strings.Contains(sql, "FOR UPDATE") {
		t.Errorf("lock SQL = %q, want a FOR UPDATE clause", sql)
	}
	if !strings.Contains(sql, `"items"`) {
		t.Errorf("lock SQL = %q, want it to lock the item row", sql)
	}
	// Scoped to the one item, never the whole table.
	if !strings.Contains(sql, "WHERE") {
		t.Errorf("lock SQL = %q, want a WHERE clause scoping the lock", sql)
	}
}
