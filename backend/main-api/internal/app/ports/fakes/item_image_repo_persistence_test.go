package fakes

import (
	"context"
	"errors"
	"math/rand"
	"testing"

	"main-api/internal/app/domain"
)

// The write path is where I-1 is enforced: the row delete and the compacted
// renumber commit together, under a per-item lock, and the atomic write refuses
// an assignment computed from a read that is no longer the state the lock
// guards. These tests exercise that contract at the repository boundary — the
// only boundary of the delete path that exists before the use case (T4-T6).

// TestI1LiveOrdersStayContiguousAndUniqueUnderRandomWrites is the invariant
// property test for the repository's write path. From the spec's initial state
// it applies a random sequence of the events this task implements — E5
// UploadPhoto (AppendForItem), E4 DeletePhoto (HardDeleteAndRenumber, with the
// caller's bounded re-read-and-recompute reaction to E13) and E7 DeleteItem
// (HardDeleteForItem) — and asserts I-1 after every step. Concurrent writes are
// staged deterministically by committing another request's effect at the point
// the lock is taken, so the interleaving is chosen, not raced.
func TestI1LiveOrdersStayContiguousAndUniqueUnderRandomWrites(t *testing.T) {
	ctx := context.Background()

	for seed := int64(1); seed <= 25; seed++ {
		rng := rand.New(rand.NewSource(seed))
		repo := NewItemImageRepo()
		items := []string{"i1", "i2"}

		// The spec's initial_state: a live item with a positive photo count.
		for _, id := range items {
			if _, err := repo.AppendForItem(ctx, id, newPhoto(id)); err != nil {
				t.Fatalf("seed %d: initial append: %v", seed, err)
			}
		}

		for step := 0; step < 60; step++ {
			itemID := items[rng.Intn(len(items))]

			switch rng.Intn(4) {
			case 0: // E5 UploadPhoto.
				if _, err := repo.AppendForItem(ctx, itemID, newPhoto(itemID)); err != nil {
					t.Fatalf("seed %d step %d: AppendForItem: %v", seed, step, err)
				}

			case 1: // E4 DeletePhoto with a stable live set.
				target, ok := pickLive(repo, itemID, rng)
				if !ok {
					continue
				}
				if err := deleteThroughRepo(ctx, repo, itemID, target, nil); err != nil {
					t.Fatalf("seed %d step %d: delete: %v", seed, step, err)
				}

			case 2: // E4 DeletePhoto racing a concurrent upload that commits
				// while the lock is held (S-27, S-28).
				target, ok := pickLive(repo, itemID, rng)
				if !ok {
					continue
				}
				stage := func(id string) {
					stageConcurrentUpload(repo, id)
				}
				if err := deleteThroughRepo(ctx, repo, itemID, target, stage); err != nil {
					t.Fatalf("seed %d step %d: delete racing an upload: %v", seed, step, err)
				}

			case 3: // E7 DeleteItem clears the item's rows.
				if rng.Intn(4) == 0 {
					if err := repo.HardDeleteForItem(ctx, itemID); err != nil {
						t.Fatalf("seed %d step %d: HardDeleteForItem: %v", seed, step, err)
					}
				}
			}

			for _, id := range items {
				assertContiguousLiveOrders(t, repo, id)
			}
		}
	}
}

// TestPersistStaleCompactionIsRefusedAndNothingIsWritten attempts the
// un-persistable combination the data requirements name: an assignment derived
// from a read that is no longer the state under the lock. Both directions of
// staleness are attempted, because either can produce a duplicate order or a
// gap if written.
func TestPersistStaleCompactionIsRefusedAndNothingIsWritten(t *testing.T) {
	ctx := context.Background()

	t.Run("the live set grew after the caller's read", func(t *testing.T) {
		repo := NewItemImageRepo()
		a := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "a", DisplayOrder: 0})
		b := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "b", DisplayOrder: 1})

		// The caller reads {a, b} and compacts for b's removal...
		compacted, err := domain.CompactDisplayOrder([]domain.ItemImage{a, b}, b.ID)
		if err != nil {
			t.Fatalf("CompactDisplayOrder: %v", err)
		}
		// ...then another request's upload commits, so the live set is {a, b, c}.
		c := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "c", DisplayOrder: 2})

		before := ordersByID(repo)
		err = repo.HardDeleteAndRenumber(ctx, "i1", b.ID, []string{a.ID, b.ID}, compacted)
		if !errors.Is(err, domain.ErrStalePhotoSet) {
			t.Fatalf("err = %v, want the stale photo set", err)
		}
		if domain.KindOf(err) != domain.KindConflict {
			t.Errorf("kind = %v, want a conflict", domain.KindOf(err))
		}
		assertOrdersUnchanged(t, repo, before)
		if len(repo.Remaining()) != 3 || orderOf(repo, c.ID) != 2 {
			t.Errorf("state after a refused write = %v, want all three rows untouched", ordersByID(repo))
		}
	})

	t.Run("the live set shrank after the caller's read", func(t *testing.T) {
		repo := NewItemImageRepo()
		a := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "a", DisplayOrder: 0})
		b := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "b", DisplayOrder: 1})
		c := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "c", DisplayOrder: 2})

		// This request targets c and compacted {a: 0, b: 1} from a read of the
		// full set...
		compacted, err := domain.CompactDisplayOrder([]domain.ItemImage{a, b, c}, c.ID)
		if err != nil {
			t.Fatalf("CompactDisplayOrder: %v", err)
		}
		// ...but another device's delete of b already committed, leaving {a, c}
		// at 0 and 1. Writing the stale assignment would put a second row at 1.
		commitConcurrentDelete(repo, "i1", b.ID)

		before := ordersByID(repo)
		err = repo.HardDeleteAndRenumber(ctx, "i1", c.ID, []string{a.ID, b.ID, c.ID}, compacted)
		if !errors.Is(err, domain.ErrStalePhotoSet) {
			t.Fatalf("err = %v, want the stale photo set", err)
		}
		assertOrdersUnchanged(t, repo, before)

		// The caller re-reads, recomputes once and the same request completes.
		if err := deleteThroughRepo(ctx, repo, "i1", c.ID, nil); err != nil {
			t.Fatalf("retry after the refusal: %v", err)
		}
		assertContiguousLiveOrders(t, repo, "i1")
		if got := repo.forItem("i1", false); len(got) != 1 || got[0].ID != a.ID {
			t.Errorf("live photos = %v, want only a", idsOf(got))
		}
	})
}

// TestPersistTheStaleRefusalIsNeverRetriedPastTheBound applies the caller's
// reaction to E13 with the live set changing under the lock twice, which is the
// state S-37 describes: the second refusal ends the request and no third write
// is attempted (I-9's bound, at the boundary this task owns).
func TestPersistTheStaleRefusalIsNeverRetriedPastTheBound(t *testing.T) {
	ctx := context.Background()
	repo := NewItemImageRepo()
	a := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "a", DisplayOrder: 0})
	b := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "b", DisplayOrder: 1})

	// A concurrent upload commits on every attempt, so the caller's input is
	// stale again on its single retry.
	repo.OnLockItem = func(itemID string) { stageConcurrentUpload(repo, itemID) }

	live, err := repo.ListForItem(ctx, "i1")
	if err != nil {
		t.Fatalf("ListForItem: %v", err)
	}
	compacted, err := domain.CompactDisplayOrder(live, b.ID)
	if err != nil {
		t.Fatalf("CompactDisplayOrder: %v", err)
	}
	err = repo.HardDeleteAndRenumber(ctx, "i1", b.ID, idsOf(live), compacted)
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		t.Fatalf("first attempt err = %v, want the stale photo set", err)
	}

	// The one permitted re-read-and-recompute, against a set that goes stale
	// again under the lock.
	before := ordersByID(repo)
	live, err = repo.ListForItem(ctx, "i1")
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	compacted, err = domain.CompactDisplayOrder(live, b.ID)
	if err != nil {
		t.Fatalf("recompute: %v", err)
	}
	err = repo.HardDeleteAndRenumber(ctx, "i1", b.ID, idsOf(live), compacted)
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		t.Fatalf("second attempt err = %v, want the stale photo set", err)
	}
	if got := repo.HardDeleteAndRenumberCalls; got != 2 {
		t.Errorf("atomic write calls = %d, want exactly 2 (one attempt plus one retry, no third)", got)
	}

	// The request stopped: the row is live with its order, and every sibling's,
	// exactly as it was.
	repo.OnLockItem = nil
	after := ordersByID(repo)
	if _, live := after[b.ID]; !live {
		t.Fatalf("the refused row is gone: %v", after)
	}
	if _, live := after[a.ID]; !live {
		t.Fatalf("a sibling was removed by a refused write: %v", after)
	}
	for id, order := range before {
		if after[id] != order {
			t.Errorf("row %s order = %d, want %d unchanged by a refused write", id, after[id], order)
		}
	}
	assertContiguousLiveOrders(t, repo, "i1", "i2")
}

// TestAtomicRowWriteFailureLeavesTheStateFullyBeforeAndARetryCompletes is the
// atomicity requirement: on a mid-transition failure the stored state is either
// fully before or fully after. The fake's FailOnWrite is the failure seam; the
// assertion is that not one row and not one display_order moved, and that the
// same input then completes on a retry (S-22, S-23).
func TestAtomicRowWriteFailureLeavesTheStateFullyBeforeAndARetryCompletes(t *testing.T) {
	ctx := context.Background()
	repo := NewItemImageRepo()
	a := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "a", DisplayOrder: 0})
	b := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "b", DisplayOrder: 1})
	c := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "c", DisplayOrder: 2})
	d := repo.Add(domain.ItemImage{ItemID: "i2", UploadKey: "d", DisplayOrder: 0})

	boom := errors.New("row write failed")
	repo.FailOnWrite = boom

	compacted, err := domain.CompactDisplayOrder([]domain.ItemImage{a, b, c}, b.ID)
	if err != nil {
		t.Fatalf("CompactDisplayOrder: %v", err)
	}
	before := ordersByID(repo)
	err = repo.HardDeleteAndRenumber(ctx, "i1", b.ID, []string{a.ID, b.ID, c.ID}, compacted)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the injected row-write failure", err)
	}
	assertOrdersUnchanged(t, repo, before)
	if len(repo.Remaining()) != 4 {
		t.Errorf("rows = %d, want all four after the failed write", len(repo.Remaining()))
	}
	if got := orderOf(repo, d.ID); got != 0 {
		t.Errorf("another item's row moved: order = %d, want 0", got)
	}

	// The failure is lossless: the identical request completes once the
	// database is healthy again, leaving a gap-free sequence.
	repo.FailOnWrite = nil
	if err := repo.HardDeleteAndRenumber(ctx, "i1", b.ID, []string{a.ID, b.ID, c.ID}, compacted); err != nil {
		t.Fatalf("retry after the failed write: %v", err)
	}
	assertContiguousLiveOrders(t, repo, "i1")
	if got := orderOf(repo, c.ID); got != 1 {
		t.Errorf("c order after the retry = %d, want 1", got)
	}
}

// TestN6EachWriteIsOnePerItemLockedTransaction pins the cost side of the write
// path (N-6): a delete is one transaction holding the per-item lock, an upload
// is one transaction holding the same lock, and neither leaves the lock held
// afterwards. It is the port-level half of the requirement; the object delete
// that makes a delete "one object delete plus at most two transactions" lives
// in the use case (T5).
func TestN6EachWriteIsOnePerItemLockedTransaction(t *testing.T) {
	ctx := context.Background()
	repo := NewItemImageRepo()
	a := repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "a", DisplayOrder: 0})
	repo.Add(domain.ItemImage{ItemID: "i1", UploadKey: "b", DisplayOrder: 1})
	repo.Add(domain.ItemImage{ItemID: "i2", UploadKey: "c", DisplayOrder: 0})

	compacted, err := domain.CompactDisplayOrder(repo.forItem("i1", false), a.ID)
	if err != nil {
		t.Fatalf("CompactDisplayOrder: %v", err)
	}
	if err := repo.HardDeleteAndRenumber(ctx, "i1", a.ID, idsOf(repo.forItem("i1", false)), compacted); err != nil {
		t.Fatalf("HardDeleteAndRenumber: %v", err)
	}
	if got := len(repo.LockedItems); got != 1 {
		t.Errorf("locks taken by one delete = %d, want 1", got)
	}
	if got := repo.HardDeleteAndRenumberCalls; got != 1 {
		t.Errorf("atomic write calls by one delete = %d, want 1 (no retry when the live set is stable)", got)
	}

	if _, err := repo.AppendForItem(ctx, "i2", newPhoto("i2")); err != nil {
		t.Fatalf("AppendForItem: %v", err)
	}
	if got := len(repo.LockedItems); got != 2 || repo.LockedItems[1] != "i2" {
		t.Errorf("locks after the upload = %v, want one more, on i2", repo.LockedItems)
	}
	// The count that decides the new order is read under that lock, not before.
	if got := orderOf(repo, idsOf(repo.forItem("i2", false))[1]); got != 1 {
		t.Errorf("appended order = %d, want the live count under the lock", got)
	}

	if len(repo.held) != 0 {
		t.Errorf("locks still held = %v, want every lock released", repo.held)
	}
	assertContiguousLiveOrders(t, repo, "i1", "i2")
}

// deleteThroughRepo performs one E4 DeletePhoto as the use case does: read the
// item's live sequence, compact it, and call the atomic write; on the stale
// refusal, re-read and recompute exactly once. stage, when set, is installed as
// the lock hook for the first attempt only.
func deleteThroughRepo(ctx context.Context, repo *FakeItemImageRepo, itemID, imageID string, stage func(itemID string)) error {
	repo.OnLockItem = stage
	defer func() { repo.OnLockItem = nil }()

	live, err := repo.ListForItem(ctx, itemID)
	if err != nil {
		return err
	}
	compacted, err := domain.CompactDisplayOrder(live, imageID)
	if err != nil {
		return err
	}
	err = repo.HardDeleteAndRenumber(ctx, itemID, imageID, idsOf(live), compacted)
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		return err
	}

	// The one permitted re-read-and-recompute (E13, I-9).
	repo.OnLockItem = nil
	live, err = repo.ListForItem(ctx, itemID)
	if err != nil {
		return err
	}
	compacted, err = domain.CompactDisplayOrder(live, imageID)
	if err != nil {
		return err
	}
	return repo.HardDeleteAndRenumber(ctx, itemID, imageID, idsOf(live), compacted)
}

// stageConcurrentUpload commits, at the lock hook, what another request's
// upload would have committed had it got the lock first: a row appended at that
// item's live count. The hook runs under the fake's lock, so it must not call a
// locking method; this writes the row directly.
func stageConcurrentUpload(repo *FakeItemImageRepo, itemID string) {
	order := len(repo.forItem(itemID, false))
	repo.Add(domain.ItemImage{ItemID: itemID, UploadKey: itemID + "/raced", DisplayOrder: order})
}

// commitConcurrentDelete commits, directly, what another request's atomic write
// would have committed: the row removed and its live siblings renumbered
// 0..n-2. It bypasses the fake's lock on purpose — the point is to model a
// write that already committed before this request took it.
func commitConcurrentDelete(repo *FakeItemImageRepo, itemID, imageID string) {
	live := repo.forItem(itemID, false)
	next := make([]domain.ItemImage, 0, len(repo.images))
	for _, img := range repo.images {
		if img.ID != imageID {
			next = append(next, img)
		}
	}
	order := 0
	for _, img := range live {
		if img.ID == imageID {
			continue
		}
		for i := range next {
			if next[i].ID == img.ID {
				next[i].DisplayOrder = order
			}
		}
		order++
	}
	repo.images = next
}

// newPhoto is one upload's input, as the app builds it for AppendForItem.
func newPhoto(itemID string) domain.NewItemImage {
	return domain.NewItemImage{
		ItemID:       itemID,
		UploadBucket: "uploads",
		UploadKey:    itemID + "/photo",
		ContentType:  "image/jpeg",
	}
}

// pickLive returns a random live row of an item, reporting false when it has
// none left.
func pickLive(repo *FakeItemImageRepo, itemID string, rng *rand.Rand) (string, bool) {
	live := repo.forItem(itemID, false)
	if len(live) == 0 {
		return "", false
	}
	return live[rng.Intn(len(live))].ID, true
}

// assertContiguousLiveOrders asserts I-1 for the named items: each one's live
// rows are exactly the contiguous, unique set 0..n-1.
func assertContiguousLiveOrders(t *testing.T, repo *FakeItemImageRepo, itemIDs ...string) {
	t.Helper()
	for _, itemID := range itemIDs {
		live := repo.forItem(itemID, false)
		seen := make(map[int]bool, len(live))
		for _, img := range live {
			if seen[img.DisplayOrder] {
				t.Fatalf("item %s: display_order %d held by two live rows (%v)", itemID, img.DisplayOrder, ordersByID(repo))
			}
			seen[img.DisplayOrder] = true
		}
		for want := 0; want < len(live); want++ {
			if !seen[want] {
				t.Fatalf("item %s: display_order %d missing among %d live rows (%v)", itemID, want, len(live), ordersByID(repo))
			}
		}
	}
}

// ordersByID snapshots every stored row's order, so a test can show that a
// refused or failed write moved nothing.
func ordersByID(repo *FakeItemImageRepo) map[string]int {
	out := make(map[string]int, len(repo.images))
	for _, img := range repo.images {
		out[img.ID] = img.DisplayOrder
	}
	return out
}

func assertOrdersUnchanged(t *testing.T, repo *FakeItemImageRepo, before map[string]int) {
	t.Helper()
	after := ordersByID(repo)
	if len(after) != len(before) {
		t.Fatalf("rows = %d, want the %d rows there were before", len(after), len(before))
	}
	for id, order := range before {
		if after[id] != order {
			t.Errorf("row %s order = %d, want %d unchanged", id, after[id], order)
		}
	}
}
