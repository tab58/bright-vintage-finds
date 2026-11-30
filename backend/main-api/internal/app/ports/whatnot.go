package ports

import (
	"context"

	"main-api/internal/app/domain"
)

// WhatnotListingRepository stores each item's counterpart on Whatnot.
type WhatnotListingRepository interface {
	// GetForItem returns the item's listing; found is false when the item has
	// never been pushed.
	GetForItem(ctx context.Context, itemID string) (listing domain.WhatnotListing, found bool, err error)
	// Save writes the listing for l.ItemID, creating the row on first use.
	Save(ctx context.Context, l domain.WhatnotListing) error
}

// WhatnotProduct is what creating a product on Whatnot yields.
type WhatnotProduct struct {
	ID  string
	URL string
	// Raw is Whatnot's reply, verbatim JSON.
	Raw []byte
}

// WhatnotVariant is the sellable unit of a product: the thing that carries
// the price and the stock.
type WhatnotVariant struct {
	ID string
	// Raw is Whatnot's description of the variant, verbatim JSON.
	Raw []byte
}

// WhatnotGateway is the Whatnot Seller API as the push needs it. It is
// optional: a deployment without a Whatnot token has none, and listings are
// then simply not pushed. Every method reports failure as a plain error whose
// text is fit to show the owner.
type WhatnotGateway interface {
	// CreateProduct creates a draft product, with its photos and package
	// size. The product is not for sale until it is published on Whatnot.
	CreateProduct(ctx context.Context, d domain.WhatnotDraft) (WhatnotProduct, error)
	// FirstVariant returns the product's variant. A product pushed from here
	// has no options, so it has exactly one.
	FirstVariant(ctx context.Context, productID string) (WhatnotVariant, error)
	// SetPrice prices the variant in USD cents and returns it as Whatnot now
	// has it.
	SetPrice(ctx context.Context, productID, variantID string, cents int64) (WhatnotVariant, error)
	// SetStock sets the variant's available quantity. The idempotency key
	// makes a repeat of the same call apply once.
	SetStock(ctx context.Context, variantID string, quantity int, idempotencyKey string) error
}
