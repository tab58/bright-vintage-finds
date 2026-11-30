package domain

import (
	"path/filepath"
	"strings"
	"time"
)

// MaxImageBytes caps a single image upload at 15 MB — generous for phone
// photos, small enough to bound request bodies.
const MaxImageBytes = 15 << 20

// PresignTTL is how long an image view URL stays valid.
const PresignTTL = 15 * time.Minute

// allowedImageTypes maps an accepted content type to its file extension.
var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// ItemImage is one stored photo of an item.
type ItemImage struct {
	ID           string
	ItemID       string
	UploadBucket string
	UploadKey    string
	Filename     *string
	ContentType  *string
	DisplayOrder int
}

// NewItemImage is everything needed to record an uploaded photo.
type NewItemImage struct {
	ItemID       string
	UploadBucket string
	UploadKey    string
	Filename     *string
	ContentType  string
	DisplayOrder int
}

// ValidateUpload checks a proposed upload against the size cap and the
// accepted types, returning the extension to store it under.
func ValidateUpload(size int64, contentType string) (string, error) {
	if size > MaxImageBytes {
		return "", TooLarge("image exceeds 15 MB")
	}
	ext, ok := allowedImageTypes[strings.ToLower(contentType)]
	if !ok {
		return "", Invalidf("unsupported image type %q", contentType)
	}
	return ext, nil
}

// ObjectKey is where an item's photo lives in the bucket. unique is an
// opaque per-object id supplied by the caller, keeping id generation out of
// the domain.
func ObjectKey(itemID, unique, defaultExt, filename string) string {
	return "items/" + itemID + "/" + unique + extOrDefault(defaultExt, filename)
}

// extOrDefault prefers the uploaded filename's own extension, falling back to
// the one implied by the content type.
func extOrDefault(defaultExt, filename string) string {
	if e := strings.ToLower(filepath.Ext(filename)); e != "" {
		return e
	}
	return defaultExt
}

// FilenameOrNil drops an empty filename so it is never stored as "".
func FilenameOrNil(name string) *string {
	if name == "" {
		return nil
	}
	return &name
}

// ImageOrder is one display_order assignment: the new order for a surviving
// photo row, by id.
type ImageOrder struct {
	ImageID      string
	DisplayOrder int
}

// CompactDisplayOrder is the single source of truth for an item's post-delete
// sequence. Given the item's live photos (in display order, as the repository
// returns them) and the id to remove, it returns one assignment per surviving
// row, renumbered 0..n-2 and preserving their relative order, so the sequence
// is gap-free and unique again. It is pure: no database, no storage, no lock;
// the caller passes the result to the atomic port write. A future reorder
// feature calls the same operation with a different permutation.
//
// The removed row must be present; its absence is NotFound, so the function
// cannot silently renumber a stale set.
func CompactDisplayOrder(images []ItemImage, removed string) ([]ImageOrder, error) {
	found := false
	for _, img := range images {
		if img.ID == removed {
			found = true
			break
		}
	}
	if !found {
		return nil, NotFound("photo not found")
	}

	compacted := make([]ImageOrder, 0, len(images)-1)
	order := 0
	for _, img := range images {
		if img.ID == removed {
			continue
		}
		compacted = append(compacted, ImageOrder{ImageID: img.ID, DisplayOrder: order})
		order++
	}
	return compacted, nil
}

// Cover is the photo a list view shows for an item: the first in display
// order. Images are expected in display order, as the repository returns them.
func Cover(images []ItemImage) (ItemImage, bool) {
	if len(images) == 0 {
		return ItemImage{}, false
	}
	return images[0], true
}
