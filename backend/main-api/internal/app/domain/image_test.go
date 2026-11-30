package domain

import (
	"fmt"
	"math/rand"
	"testing"
)

func TestValidateUpload(t *testing.T) {
	tests := []struct {
		name        string
		size        int64
		contentType string
		wantExt     string
		wantErr     string
		wantKind    Kind
	}{
		{name: "jpeg", size: 1000, contentType: "image/jpeg", wantExt: ".jpg"},
		{name: "png", size: 1000, contentType: "image/png", wantExt: ".png"},
		{name: "webp", size: 1000, contentType: "image/webp", wantExt: ".webp"},
		{name: "content type is matched case-insensitively", size: 1, contentType: "IMAGE/JPEG", wantExt: ".jpg"},
		{name: "at the cap is allowed", size: MaxImageBytes, contentType: "image/png", wantExt: ".png"},
		{
			name: "over the cap", size: MaxImageBytes + 1, contentType: "image/png",
			wantErr: "image exceeds 15 MB", wantKind: KindTooLarge,
		},
		{
			name: "unsupported type", size: 10, contentType: "image/gif",
			wantErr: `unsupported image type "image/gif"`, wantKind: KindInvalid,
		},
		{
			// Size is checked first: an oversized GIF reports the size, matching
			// the order the handler used.
			name: "size is checked before type", size: MaxImageBytes + 1, contentType: "image/gif",
			wantErr: "image exceeds 15 MB", wantKind: KindTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ext, err := ValidateUpload(tt.size, tt.contentType)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("want error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("message = %q, want %q", err.Error(), tt.wantErr)
				}
				if KindOf(err) != tt.wantKind {
					t.Errorf("kind = %d, want %d", KindOf(err), tt.wantKind)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ext != tt.wantExt {
				t.Errorf("ext = %q, want %q", ext, tt.wantExt)
			}
		})
	}
}

func TestObjectKey(t *testing.T) {
	tests := []struct {
		name       string
		defaultExt string
		filename   string
		want       string
	}{
		{
			name:       "the uploaded filename's extension wins",
			defaultExt: ".jpg", filename: "shot.PNG",
			want: "items/itm1/uniq.png",
		},
		{
			name:       "no filename falls back to the content type",
			defaultExt: ".webp", filename: "",
			want: "items/itm1/uniq.webp",
		},
		{
			name:       "extensionless filename falls back too",
			defaultExt: ".jpg", filename: "IMG_0001",
			want: "items/itm1/uniq.jpg",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ObjectKey("itm1", "uniq", tt.defaultExt, tt.filename); got != tt.want {
				t.Errorf("ObjectKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFilenameOrNil(t *testing.T) {
	if got := FilenameOrNil(""); got != nil {
		t.Errorf("empty filename should not be stored, got %q", *got)
	}
	if got := FilenameOrNil("a.jpg"); got == nil || *got != "a.jpg" {
		t.Errorf("FilenameOrNil(a.jpg) = %v", got)
	}
}

func TestCover(t *testing.T) {
	// The repository returns photos in display order, so the cover is the
	// first element; nothing here re-sorts.
	images := []ItemImage{{ID: "i1", DisplayOrder: 0}, {ID: "i2", DisplayOrder: 1}}

	got, ok := Cover(images)
	if !ok || got.ID != "i1" {
		t.Errorf("Cover() = %v, %v; want i1, true", got.ID, ok)
	}
	if _, ok := Cover(nil); ok {
		t.Error("an item with no photos has no cover")
	}
}

func TestCompactDisplayOrder(t *testing.T) {
	three := []ItemImage{
		{ID: "p0", DisplayOrder: 0},
		{ID: "p1", DisplayOrder: 1},
		{ID: "p2", DisplayOrder: 2},
	}
	one := []ItemImage{{ID: "only", DisplayOrder: 0}}

	tests := []struct {
		name    string
		images  []ItemImage
		removed string
		want    []ImageOrder
	}{
		{
			// S-6: deleting the cover promotes the next photo; survivors
			// renumbered to 0, 1.
			name:    "the cover is removed",
			images:  three,
			removed: "p0",
			want:    []ImageOrder{{"p1", 0}, {"p2", 1}},
		},
		{
			// S-5: deleting a middle photo closes the gap.
			name:    "a middle photo is removed",
			images:  three,
			removed: "p1",
			want:    []ImageOrder{{"p0", 0}, {"p2", 1}},
		},
		{
			// S-5a: the empty-decrement boundary — no sibling sits above the
			// removed row, so each survivor keeps the order it already had.
			name:    "the maximum-order photo is removed",
			images:  three,
			removed: "p2",
			want:    []ImageOrder{{"p0", 0}, {"p1", 1}},
		},
		{
			// S-7: n-1 = 0 survivors, an empty assignment.
			name:    "the only photo is removed",
			images:  one,
			removed: "only",
			want:    []ImageOrder{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CompactDisplayOrder(tt.images, tt.removed)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("assignments = %v, want %v", got, tt.want)
			}
			seenIDs := map[string]bool{}
			seenOrders := map[int]bool{}
			for i, a := range got {
				if a != tt.want[i] {
					t.Errorf("assignment %d = %+v, want %+v", i, a, tt.want[i])
				}
				seenIDs[a.ImageID] = true
				seenOrders[a.DisplayOrder] = true
			}
			// I-1: the assignment is unique and exactly 0..n-2.
			if len(seenIDs) != len(got) {
				t.Errorf("duplicate image id in %v", got)
			}
			for o := 0; o < len(got); o++ {
				if !seenOrders[o] {
					t.Errorf("order %d missing from %v", o, got)
				}
			}
			if seenOrders[len(got)] {
				t.Errorf("order %d beyond 0..n-2 in %v", len(got), got)
			}
			for _, a := range got {
				if a.ImageID == tt.removed {
					t.Errorf("the removed row %q is still assigned in %v", tt.removed, got)
				}
			}
		})
	}
}

func TestCompactDisplayOrderRefusesAbsentPhoto(t *testing.T) {
	images := []ItemImage{{ID: "p0", DisplayOrder: 0}}

	got, err := CompactDisplayOrder(images, "ghost")
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if got != nil {
		t.Errorf("assignments = %v, want nil", got)
	}
	if KindOf(err) != KindNotFound || err.Error() != "photo not found" {
		t.Errorf("err = %v (kind %d), want NotFound %q", err, KindOf(err), "photo not found")
	}
}

// assertContiguousUniqueOrders is the domain-level checker for I-1 over a set
// of live rows: the display_order values must be unique and exactly 0..n-1.
func assertContiguousUniqueOrders(t *testing.T, name string, images []ItemImage) {
	t.Helper()
	seen := map[int]bool{}
	for _, img := range images {
		if seen[img.DisplayOrder] {
			t.Errorf("%s: display_order %d is held by more than one live row in %v", name, img.DisplayOrder, images)
		}
		seen[img.DisplayOrder] = true
	}
	for o := 0; o < len(images); o++ {
		if !seen[o] {
			t.Errorf("%s: display_order %d missing from live rows %v", name, o, images)
		}
	}
}

// TestI1CompactDisplayOrderKeepsLiveOrdersContiguousAndUnique is the I-1
// property test over T1's units: starting from a valid live sequence, applying
// CompactDisplayOrder's assignment and dropping the removed row leaves a
// sequence that is still unique and contiguous, and the returned assignment
// itself is unique and exactly 0..n-2. It is a bounded, seeded randomized run
// so a failure is reproducible.
func TestI1CompactDisplayOrderKeepsLiveOrdersContiguousAndUnique(t *testing.T) {
	rng := rand.New(rand.NewSource(20260304))

	for seq := 0; seq < 200; seq++ {
		n := 1 + rng.Intn(6)
		live := make([]ItemImage, 0, n)
		for i := 0; i < n; i++ {
			live = append(live, ItemImage{ID: fmt.Sprintf("p%d", i), DisplayOrder: i})
		}
		assertContiguousUniqueOrders(t, "seed", live)

		for remaining := n; remaining > 0; remaining-- {
			removed := live[rng.Intn(len(live))].ID

			compacted, err := CompactDisplayOrder(live, removed)
			if err != nil {
				t.Fatalf("seq %d: unexpected error: %v", seq, err)
			}

			// The assignment is unique and exactly 0..n-2.
			assignIDs := map[string]bool{}
			assignOrders := map[int]bool{}
			for _, a := range compacted {
				if assignIDs[a.ImageID] {
					t.Fatalf("seq %d: duplicate image id %q in %v", seq, a.ImageID, compacted)
				}
				assignIDs[a.ImageID] = true
				assignOrders[a.DisplayOrder] = true
			}
			for o := 0; o < len(compacted); o++ {
				if !assignOrders[o] {
					t.Errorf("seq %d: order %d missing from %v", seq, o, compacted)
				}
			}
			if len(compacted) != len(live)-1 {
				t.Fatalf("seq %d: %d assignments, want %d", seq, len(compacted), len(live)-1)
			}

			// The surviving sequence, in its prior relative order, preserves
			// that order and is gap-free after the assignment is applied.
			survivors := make([]ItemImage, 0, len(live)-1)
			for _, img := range live {
				if img.ID == removed {
					continue
				}
				survivors = append(survivors, img)
			}
			for i, a := range compacted {
				if a.ImageID != survivors[i].ID {
					t.Errorf("seq %d: assignment %d names %q, want %q (relative order not preserved)", seq, i, a.ImageID, survivors[i].ID)
				}
			}

			applied := make([]ItemImage, 0, len(survivors))
			orderByID := map[string]int{}
			for _, a := range compacted {
				orderByID[a.ImageID] = a.DisplayOrder
			}
			for _, img := range survivors {
				img.DisplayOrder = orderByID[img.ID]
				applied = append(applied, img)
			}

			assertContiguousUniqueOrders(t, fmt.Sprintf("seq %d after removing %q", seq, removed), applied)

			// I-6: the removed row is never resurrected into the sequence.
			for _, img := range applied {
				if img.ID == removed {
					t.Fatalf("seq %d: removed row %q reappeared in %v", seq, removed, applied)
				}
			}

			live = applied
		}
	}
}

// TestI2CoverIsDeterministicAndAbsentAtZeroPhotos is the I-2 property test
// over T1's units: whatever valid sequence a sequence of compactions leaves,
// repeated reads derive the same cover, and a zero-photo item has none.
func TestI2CoverIsDeterministicAndAbsentAtZeroPhotos(t *testing.T) {
	rng := rand.New(rand.NewSource(7))

	// A zero-photo item has no cover.
	if _, ok := Cover(nil); ok {
		t.Error("an item with zero live photos must have no cover")
	}

	for seq := 0; seq < 100; seq++ {
		n := 1 + rng.Intn(5)
		live := make([]ItemImage, 0, n)
		for i := 0; i < n; i++ {
			live = append(live, ItemImage{ID: fmt.Sprintf("p%d", i), DisplayOrder: i})
		}

		removed := live[rng.Intn(len(live))].ID
		compacted, err := CompactDisplayOrder(live, removed)
		if err != nil {
			t.Fatalf("seq %d: unexpected error: %v", seq, err)
		}
		orderByID := map[string]int{}
		for _, a := range compacted {
			orderByID[a.ImageID] = a.DisplayOrder
		}
		applied := make([]ItemImage, 0, len(compacted))
		for _, img := range live {
			if img.ID == removed {
				continue
			}
			img.DisplayOrder = orderByID[img.ID]
			applied = append(applied, img)
		}

		first, ok := Cover(applied)
		if !ok {
			if len(applied) != 0 {
				t.Fatalf("seq %d: cover missing for %d live rows", seq, len(applied))
			}
			continue
		}
		// Repeated reads return the same row.
		for read := 0; read < 3; read++ {
			again, okAgain := Cover(applied)
			if !okAgain || again.ID != first.ID {
				t.Errorf("seq %d: cover read %d = %q (ok=%v), want %q", seq, read, again.ID, okAgain, first.ID)
			}
		}
		// The cover is the unique minimum-order live row.
		for _, img := range applied {
			if img.DisplayOrder < first.DisplayOrder {
				t.Errorf("seq %d: %q has order %d below the cover's %d", seq, img.ID, img.DisplayOrder, first.DisplayOrder)
			}
			if img.DisplayOrder == first.DisplayOrder && img.ID != first.ID {
				t.Errorf("seq %d: %q shares the cover's order %d", seq, img.ID, first.DisplayOrder)
			}
		}
	}
}

// TestI5CompactionNeverResolvesAnotherItemsPhoto asserts I-5 at the level T1
// owns: the compaction only assigns orders to the rows it was given, so an id
// outside that slice is simply absent and nothing about another item is
// touched.
func TestI5CompactionNeverResolvesAnotherItemsPhoto(t *testing.T) {
	itemB := []ItemImage{
		{ID: "b0", ItemID: "B", DisplayOrder: 0},
		{ID: "b1", ItemID: "B", DisplayOrder: 1},
	}

	got, err := CompactDisplayOrder(itemB, "a0") // a0 belongs to a different item
	if err == nil {
		t.Fatal("want NotFound for a foreign photo id, got nil")
	}
	if got != nil {
		t.Errorf("assignments = %v, want nil", got)
	}
	if KindOf(err) != KindNotFound || err.Error() != "photo not found" {
		t.Errorf("err = %v (kind %d), want NotFound %q", err, KindOf(err), "photo not found")
	}
	// The foreign id is never assigned, and B's own rows are untouched.
	for _, a := range got {
		if a.ImageID == "a0" {
			t.Errorf("a foreign photo id was assigned an order: %v", got)
		}
	}
}

// TestCompactDisplayOrderIsPure asserts the operation is a pure function over
// T1's units (I-6's construction half and the port's "no ordering arithmetic"
// contract): it writes nothing, does not mutate its input, and the removed row
// is absent from the result rather than tombstoned.
func TestCompactDisplayOrderIsPure(t *testing.T) {
	images := []ItemImage{
		{ID: "p0", ItemID: "A", DisplayOrder: 0},
		{ID: "p1", ItemID: "A", DisplayOrder: 1},
		{ID: "p2", ItemID: "A", DisplayOrder: 2},
	}
	before := make([]ItemImage, len(images))
	copy(before, images)

	got, err := CompactDisplayOrder(images, "p1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := range images {
		if images[i] != before[i] {
			t.Errorf("input row %d mutated: %+v, want %+v", i, images[i], before[i])
		}
	}
	if len(got) != 2 {
		t.Fatalf("assignments = %v, want 2 entries", got)
	}
	if got[0].ImageID != "p0" || got[0].DisplayOrder != 0 {
		t.Errorf("assignment 0 = %+v, want {p0 0}", got[0])
	}
	if got[1].ImageID != "p2" || got[1].DisplayOrder != 1 {
		t.Errorf("assignment 1 = %+v, want {p2 1}", got[1])
	}
}
