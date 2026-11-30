package whatnot

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

const maxShowIDs = 25 // show ids per merchandising call

// TransactionType is a product's sale format. A merchandising call can set
// buy_it_now or auction; giveaway only ever comes back on reads.
type TransactionType string

const (
	TransactionBuyItNow TransactionType = "buy_it_now"
	TransactionAuction  TransactionType = "auction"
	TransactionGiveaway TransactionType = "giveaway"
)

// ShowStrategy says how ShowsInput.ShowIDs change a product's shows.
type ShowStrategy string

const (
	ShowsAdd     ShowStrategy = "ADD"     // add these, leave the others
	ShowsRemove  ShowStrategy = "REMOVE"  // take it off these
	ShowsReplace ShowStrategy = "REPLACE" // make these its only shows; none removes it from all
)

// ProductMerchandising is how and where a product is currently sold.
type ProductMerchandising struct {
	// TransactionType is empty when the product has no listing.
	TransactionType TransactionType `json:"transaction_type"`
	// ReservedForLive: sold only in live shows. A buy-it-now product that is
	// not reserved for live is listed on the seller's profile shop.
	ReservedForLive bool `json:"reserved_for_live"`
	// SuddenDeath is nil when it does not apply (not an auction).
	SuddenDeath   *bool `json:"sudden_death"`
	ActiveInShows bool  `json:"active_in_shows"`
}

// ShowsInput is a change to which shows a product appears in.
type ShowsInput struct {
	Strategy ShowStrategy `json:"strategy"`
	ShowIDs  []string     `json:"show_ids"` // show UUIDs, at most 25
}

// MerchandiseProductRequest changes how a product is sold. A nil or empty
// field is left unchanged. The first call that sets the sale format, sets
// ReserveForLive, turns on SuddenDeath or adds shows publishes a draft, which
// needs every variant priced, inventory, a description and an image; what is
// missing comes back as a 422.
type MerchandiseProductRequest struct {
	TransactionType TransactionType `json:"transaction_type,omitempty"`
	// ReserveForLive must not be false for an auction.
	ReserveForLive *bool       `json:"reserve_for_live,omitempty"`
	SuddenDeath    *bool       `json:"sudden_death,omitempty"`
	Shows          *ShowsInput `json:"shows,omitempty"`
}

// MerchandiseProductResponse is the product's sale setup after a call.
type MerchandiseProductResponse struct {
	ProductID       string          `json:"product_id"`
	TransactionType TransactionType `json:"transaction_type"`
	ReservedForLive bool            `json:"reserved_for_live"`
	SuddenDeath     *bool           `json:"sudden_death"`
}

// Show is a livestream show.
type Show struct {
	ID               string     `json:"id"`
	Title            string     `json:"title"`
	URL              string     `json:"url"`
	Description      string     `json:"description"`
	Status           string     `json:"status"`     // scheduled, live, stopped, ended, cancelled
	Visibility       string     `json:"visibility"` // public, private
	ScheduledStartAt *time.Time `json:"scheduled_start_at"`
	EndedAt          *time.Time `json:"ended_at"`
	Thumbnail        *Media     `json:"thumbnail"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// GetMerchandising returns how a product is being sold. Scope: read:merchandising.
func (c *Client) GetMerchandising(ctx context.Context, productID string) (ProductMerchandising, error) {
	var out ProductMerchandising
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/merchandising/products/"+id, nil, nil, &out)
	return out, err
}

// MerchandiseProduct sets a product's sale format, sudden death, shows and
// reserve-for-live in one call, publishing a draft. Scope: write:merchandising.
func (c *Client) MerchandiseProduct(ctx context.Context, productID string, req MerchandiseProductRequest) (MerchandiseProductResponse, error) {
	var out MerchandiseProductResponse
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	if req.Shows != nil {
		if len(req.Shows.ShowIDs) > maxShowIDs {
			return out, fmt.Errorf("whatnot: a shows change takes at most %d show ids, got %d", maxShowIDs, len(req.Shows.ShowIDs))
		}
		// A nil slice would encode as null; REPLACE with no shows must be [].
		// Copy rather than touch the caller's struct.
		shows := ShowsInput{Strategy: req.Shows.Strategy, ShowIDs: append([]string{}, req.Shows.ShowIDs...)}
		req.Shows = &shows
	}
	err = c.do(ctx, http.MethodPost, "/merchandising/products/"+id, nil, req, &out)
	return out, err
}

// ListProductShows returns one page of the upcoming or live shows a product is
// assigned to, latest start first unless Ascending. Scopes: read:merchandising
// and read:shows.
func (c *Client) ListProductShows(ctx context.Context, productID string, params ListParams) (Page[Show], error) {
	var out Page[Show]
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	q, err := params.query()
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/merchandising/products/"+id+"/shows", q, nil, &out)
	return out, err
}
