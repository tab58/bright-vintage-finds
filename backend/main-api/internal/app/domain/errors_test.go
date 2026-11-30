package domain

import (
	"errors"
	"fmt"
	"testing"
)

func TestKindOf(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Kind
	}{
		{"invalid", Invalid("bad"), KindInvalid},
		{"not found", NotFound("gone"), KindNotFound},
		{"conflict", Conflict("taken"), KindConflict},
		{"too large", TooLarge("big"), KindTooLarge},
		{"unavailable", Unavailable("off"), KindUnavailable},
		{"internal", Internal("boom", errors.New("cause")), KindInternal},
		{"foreign error defaults to internal", errors.New("whoops"), KindInternal},
		{"wrapped domain error keeps its kind", fmt.Errorf("ctx: %w", NotFound("gone")), KindNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := KindOf(tt.err); got != tt.want {
				t.Errorf("KindOf(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestErrorIsMatchesOnKind(t *testing.T) {
	if !errors.Is(NotFound("item not found"), ErrNotFound) {
		t.Error("NotFound should match ErrNotFound")
	}
	if errors.Is(NotFound("item not found"), ErrConflict) {
		t.Error("NotFound should not match ErrConflict")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", Conflict("dupe")), ErrConflict) {
		t.Error("wrapping should not hide the kind")
	}
}

func TestErrStalePhotoSetMatchesOnKindAndMessage(t *testing.T) {
	// The refusal carries the pinned detail, so a producer that returns the
	// sentinel verbatim puts the right message on the wire and the caller can
	// match it by kind+message.
	if KindOf(ErrStalePhotoSet) != KindConflict {
		t.Errorf("kind = %d, want KindConflict", KindOf(ErrStalePhotoSet))
	}
	if ErrStalePhotoSet.Error() != MsgStalePhotoSet {
		t.Errorf("message = %q, want %q", ErrStalePhotoSet.Error(), MsgStalePhotoSet)
	}
	if !errors.Is(Conflict(MsgStalePhotoSet), ErrStalePhotoSet) {
		t.Error("an error carrying the pinned message should match ErrStalePhotoSet")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", ErrStalePhotoSet), ErrStalePhotoSet) {
		t.Error("wrapping should not hide the stale refusal")
	}
	// The discriminating negative: the draft-gate conflict is the same kind
	// but a different message, so it must NOT select the stale branch.
	if errors.Is(Conflict(MsgPhotoNotDraft), ErrStalePhotoSet) {
		t.Error("a different Conflict message must not match ErrStalePhotoSet")
	}
	// The bare sentinel still matches any conflict, including the stale one,
	// so the kind-only contract is unchanged.
	if !errors.Is(ErrStalePhotoSet, ErrConflict) {
		t.Error("ErrStalePhotoSet should still match ErrConflict")
	}
}

func TestConflictDiscriminatorIsThePinnedMessage(t *testing.T) {
	// The two 409 causes (the draft gate and the stale refusal) share a Kind
	// and are told apart on the wire only by their detail string (S-4b vs
	// S-37). The sentinels must therefore separate them in both directions:
	// the draft gate's own Conflict must NOT read as the stale refusal, and
	// the stale sentinel must NOT read as the draft gate.
	draftGate := CanDeletePhoto(StatusListed)
	if KindOf(draftGate) != KindConflict {
		t.Fatalf("draft gate kind = %d, want KindConflict", KindOf(draftGate))
	}
	if errors.Is(draftGate, ErrStalePhotoSet) {
		t.Error("the draft-gate Conflict must not match ErrStalePhotoSet")
	}
	if !errors.Is(draftGate, ErrConflict) {
		t.Error("the draft-gate Conflict must still match the bare ErrConflict")
	}
	if errors.Is(ErrStalePhotoSet, draftGate) {
		t.Error("ErrStalePhotoSet must not match the draft-gate Conflict by message")
	}
	if !errors.Is(ErrStalePhotoSet, ErrStalePhotoSet) {
		t.Error("ErrStalePhotoSet must match itself")
	}
	// The pinned detail strings are the contract; assert them verbatim,
	// including the ASCII apostrophe in the stale string.
	if got := ErrStalePhotoSet.Error(); got != "the item's photos changed; try again" {
		t.Errorf("stale refusal detail = %q, want the pinned ASCII-apostrophe string", got)
	}
	if got := draftGate.Error(); got != "photos can only be deleted while the item is a draft" {
		t.Errorf("draft-gate detail = %q, want the pinned string", got)
	}
}

func TestErrorMessage(t *testing.T) {
	// The message is the API contract, so it must survive verbatim.
	if got := Invalid("measurement_unit must be inch or cm").Error(); got != "measurement_unit must be inch or cm" {
		t.Errorf("Error() = %q", got)
	}
	cause := errors.New("pq: timeout")
	wrapped := Internal("loading item", cause)
	if got := wrapped.Error(); got != "loading item: pq: timeout" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(wrapped, cause) {
		t.Error("Internal should unwrap to its cause")
	}
}
