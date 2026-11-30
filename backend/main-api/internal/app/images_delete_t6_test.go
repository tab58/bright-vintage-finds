package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"testing"

	"main-api/internal/app/domain"
)

// T6 review-layer tests for the stale-snapshot retry bound and the concurrency
// interleavings, written from spec.json (S-25..S-28, S-37 and invariants I-1,
// I-9), not from the implementation.
//
// The Implementer's own T6 tests (images_test.go, the TestT6* block) cover the
// scenario Thens directly over the same harness; these sit beside them and add
// the two things the plan's T6 verification names but the Implementer's tests
// leave to the harness: (1) I-1 and the I-9 bound asserted over random
// interleaved sequences driven through the REAL app.DeleteItemImage rather than
// through harness_test.go's applyDeletePhoto simulation, which duplicates the
// retry logic independently of the shipped method; and (2) S-37's stated side
// effect that the refusal is retryable and lossless on the row side (a later
// request over a stable live set completes per S-3). No test here weakens an
// Implementer assertion.

// TestT6I1AndI9HoldThroughTheRealDeletePathUnderStagedInterleavings is the
// I-1/I-9 property test the plan names for this task: random sequences of the
// spec's events over one item from the spec's initial state (a live draft with a
// positive photo count), with E4 DeletePhoto driven through the real
// app.DeleteItemImage at each of the spec's staged interleavings (no contention,
// one concurrent upload under the write, a mutation that keeps landing on every
// attempt). After every step I-1 (live orders unique and contiguous 0..n-1) and
// I-2 (a deterministic cover on repeated reads, absent at zero photos) hold; and
// each individual delete request performs at most two atomic writes — one
// attempt plus at most one retry, never a third (I-9) — and always ends with a
// definite answer.
func TestT6I1AndI9HoldThroughTheRealDeletePathUnderStagedInterleavings(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			ctx := context.Background()
			h := newHarness(t)
			id := h.seedDraft()
			h.seedPhotos(id, 3)
			rng := rand.New(rand.NewSource(seed))

			for step := 0; step < 50; step++ {
				switch rng.Intn(3) {
				case 0: // E5 UploadPhoto: a concurrent mutation of the same item.
					_ = h.Apply(ctx, UploadPhoto{ItemID: id, Key: id + "/up"})
				case 1, 2: // E4 DeletePhoto through the real use case.
					live := h.liveImages(id)
					if len(live) == 0 {
						break
					}
					target := live[rng.Intn(len(live))]

					// Stage the interleaving the spec names, then measure the
					// atomic writes this one request issued.
					switch rng.Intn(3) {
					case 0: // no contention: one write
					case 1: // one concurrent upload under the write: one retry, then success
						h.stageConcurrentUploadOnce()
					case 2: // the set keeps changing: the request stops at the bound
						h.stageConcurrentUploadOnReRead()
					}
					before := h.images.HardDeleteAndRenumberCalls
					err := h.app.DeleteItemImage(ctx, id, target.ID)
					attempts := h.images.HardDeleteAndRenumberCalls - before
					h.clearReReadHooks()

					// I-9's bound: one attempt plus at most one retry.
					if attempts < 1 || attempts > 2 {
						t.Fatalf("step %d: atomic writes = %d, want 1 or 2 (I-9's bound)", step, attempts)
					}
					// A definite answer: success or a domain error, never a loop.
					if err != nil {
						var de *domain.Error
						if !errors.As(err, &de) {
							t.Fatalf("step %d: err = %v (%T), want a domain error", step, err, err)
						}
					}
				}

				assertContiguousOrders(t, h.liveImages(id)) // I-1
				if h.state(id).itemLive {
					assertDeterministicCover(t, h, id) // I-2
				}
			}
		})
	}
}

// TestT6S37TheStaleRefusalIsRetryableAndLosslessOnTheRowSide asserts the side
// effect S-37 states but does not fold into its Then: after the doubly-stale
// refusal, the row side is untouched (the target is still live at its
// display_order, every sibling unchanged) so a later request over a stable live
// set completes normally per S-3 and leaves a gap-free sequence. The object is
// gone from the first request, which the retry tolerates because DeleteObject of
// an absent key succeeds (S-21). This is the "recoverable by an ordinary retry"
// clause that makes the bounded refusal acceptable rather than a lost request.
func TestT6S37TheStaleRefusalIsRetryableAndLosslessOnTheRowSide(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	id := h.seedDraft()
	photos := h.seedPhotos(id, 3)
	target := photos[1]
	t5PutObjects(h, photos...)

	// First request: the set changes under the write and again under the retry,
	// so it stops as the stale refusal with exactly one retry (S-37, I-9).
	h.stageConcurrentUploadOnReRead()
	err := h.app.DeleteItemImage(ctx, id, target.ID)
	h.clearReReadHooks()
	if !errors.Is(err, domain.ErrStalePhotoSet) {
		t.Fatalf("the doubly-stale request = %v, want the stale photo set", err)
	}

	// Row side untouched: the target is still live, its object already gone.
	stored, ok := findImage(h.liveImages(id), target.ID)
	if !ok {
		t.Fatal("the refused target is no longer live: the refused request touched the row side")
	}
	if stored.DisplayOrder != target.DisplayOrder {
		t.Errorf("target display_order = %d, want %d unchanged", stored.DisplayOrder, target.DisplayOrder)
	}
	if t5ObjectPresent(h, target) {
		t.Error("the target's object is still present, want it already deleted by step 5")
	}

	// The ordinary retry over a now-stable live set completes per S-3.
	if err := h.app.DeleteItemImage(ctx, id, target.ID); err != nil {
		t.Fatalf("retrying after the stale refusal: %v", err)
	}
	if _, ok := findImage(h.liveImages(id), target.ID); ok {
		t.Error("the target is still live after the retry completed")
	}
	if t5ObjectPresent(h, target) {
		t.Error("the target's object is still present after the retry")
	}
	live := h.liveImages(id)
	assertContiguousOrders(t, live) // I-1: gap-free after recovery
	assertDeterministicCover(t, h, id)
}
