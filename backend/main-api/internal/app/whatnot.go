package app

import (
	"context"

	"main-api/internal/app/domain"
)

// whatnotEnabled reports whether this deployment pushes listings to Whatnot:
// it needs the gateway and somewhere to record the outcome.
func (a *Application) whatnotEnabled() bool {
	return a.whatnot != nil && a.whatnotRows != nil
}

// PushItemToWhatnot pushes a listed item to Whatnot on the owner's request:
// the retry after a failed push, or the first push for an item that had
// Whatnot ticked only after it was listed.
func (a *Application) PushItemToWhatnot(ctx context.Context, id string) (ItemView, error) {
	if !a.whatnotEnabled() {
		return ItemView{}, domain.Unavailable("Whatnot is not configured")
	}
	item, err := a.items.Get(ctx, id)
	if err != nil {
		return ItemView{}, err
	}
	if item.Status != domain.StatusListed {
		return ItemView{}, domain.Conflict("only a listed item can be pushed to Whatnot")
	}
	if !item.SellsOnWhatnot() {
		return ItemView{}, domain.Conflict("tick Whatnot as a selling place first")
	}
	if err := a.pushToWhatnot(ctx, item); err != nil {
		return ItemView{}, err
	}
	return a.view(ctx, item)
}

// pushOnListing pushes an item that has just become listed, when it sells on
// Whatnot and the deployment has Whatnot at all.
func (a *Application) pushOnListing(ctx context.Context, item domain.Item) error {
	if !a.whatnotEnabled() || !item.SellsOnWhatnot() {
		return nil
	}
	return a.pushToWhatnot(ctx, item)
}

// pushToWhatnot creates the item's product on Whatnot, prices it and sets its
// stock to one, recording how far it got after every step. A step Whatnot
// refuses ends the push with the listing marked failed and the reason stored;
// that is not an error to the caller, because the item is listed here either
// way. Only failing to record the outcome is. A repeat resumes at the first
// step that has not succeeded, so a product is never created twice, and a
// listing that is already synced is left alone.
func (a *Application) pushToWhatnot(ctx context.Context, item domain.Item) error {
	listing, found, err := a.whatnotRows.GetForItem(ctx, item.ID)
	if err != nil {
		return err
	}
	if !found {
		listing = domain.WhatnotListing{ItemID: item.ID, CategoryID: domain.WhatnotCategoryID}
	}
	if listing.Status == domain.WhatnotSynced {
		return nil
	}
	listing.Status = domain.WhatnotPending

	if stepErr := a.runWhatnotSteps(ctx, item, &listing); stepErr != nil {
		return a.whatnotRows.Save(ctx, listing.Failed(stepErr.Error()))
	}

	now := a.now()
	listing.Status = domain.WhatnotSynced
	listing.LastError = ""
	listing.SyncedAt = &now
	return a.whatnotRows.Save(ctx, listing)
}

// runWhatnotSteps performs the steps the listing still lacks, saving after
// each one that yields an id so a crash or a later failure cannot lose it.
// The returned error is the reason the push stopped.
func (a *Application) runWhatnotSteps(ctx context.Context, item domain.Item, listing *domain.WhatnotListing) error {
	urls, err := a.whatnotImageURLs(ctx, item.ID)
	if err != nil {
		return err
	}
	draft, err := domain.NewWhatnotDraft(item, listing.CategoryID, urls)
	if err != nil {
		return err
	}

	if listing.ProductID == "" {
		product, err := a.whatnot.CreateProduct(ctx, draft)
		if err != nil {
			return err
		}
		listing.ProductID = product.ID
		listing.ProductURL = product.URL
		listing.ProductJSON = product.Raw
		listing.PushedTitle = draft.Title
		if err := a.whatnotRows.Save(ctx, *listing); err != nil {
			return err
		}
	}

	if listing.VariantID == "" {
		variant, err := a.whatnot.FirstVariant(ctx, listing.ProductID)
		if err != nil {
			return err
		}
		listing.VariantID = variant.ID
		listing.VariantJSON = variant.Raw
		if err := a.whatnotRows.Save(ctx, *listing); err != nil {
			return err
		}
	}

	// Price and stock are plain sets, so repeating them on a retry is safe.
	variant, err := a.whatnot.SetPrice(ctx, listing.ProductID, listing.VariantID, draft.PriceCents)
	if err != nil {
		return err
	}
	listing.VariantJSON = variant.Raw
	listing.PushedPriceCents = &draft.PriceCents

	return a.whatnot.SetStock(ctx, listing.VariantID, 1, a.newID())
}

// whatnotImageURLs returns links Whatnot can download the item's photos
// from, in display order. A deployment without storage has no photos to send.
func (a *Application) whatnotImageURLs(ctx context.Context, itemID string) ([]string, error) {
	if a.store == nil {
		return nil, nil
	}
	images, err := a.images.ListForItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	urls := make([]string, 0, len(images))
	for _, img := range images {
		url, err := a.store.ViewURL(ctx, img.UploadBucket, img.UploadKey, domain.WhatnotMediaTTL)
		if err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}
