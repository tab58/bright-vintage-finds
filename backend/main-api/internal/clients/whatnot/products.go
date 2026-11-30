package whatnot

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// HazardousMaterial decides the shipping label a product needs.
type HazardousMaterial string

const (
	HazmatNotHazardous   HazardousMaterial = "not_hazardous"
	HazmatStandard       HazardousMaterial = "standard"
	HazmatLithiumBattery HazardousMaterial = "lithium_battery"
)

type WeightUnit string

const (
	WeightOunce    WeightUnit = "ounce"
	WeightPound    WeightUnit = "pound"
	WeightGram     WeightUnit = "gram"
	WeightKilogram WeightUnit = "kilogram"
)

type DimensionUnit string

const (
	DimensionInch       DimensionUnit = "inch"
	DimensionFeet       DimensionUnit = "feet"
	DimensionCentimeter DimensionUnit = "centimeter"
	DimensionMeter      DimensionUnit = "meter"
)

// Category is a Whatnot category. Only ID is sent; Name comes back on reads.
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// ProductAttribute is a category attribute value. Name comes back on reads.
type ProductAttribute struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value"`
}

// ProductOption is one option axis, e.g. Color with values Red and Blue.
// Whatnot creates one variant per combination; at most 3 options. Values must
// be non-nil: the API requires an array.
type ProductOption struct {
	ID     string   `json:"id,omitempty"`
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Media is an image. On create URL is the image to ingest; on read it is the
// CDN URL of the ingested image.
type Media struct {
	ID  string `json:"id,omitempty"`
	URL string `json:"url"`
	Alt string `json:"alt,omitempty"`
}

type Weight struct {
	Value float64    `json:"value"`
	Unit  WeightUnit `json:"unit"`
}

type Dimensions struct {
	Length float64       `json:"length"`
	Width  float64       `json:"width"`
	Height float64       `json:"height"`
	Unit   DimensionUnit `json:"unit"`
}

// DimensionProfile is a package size and weight. When writing, either
// reference an existing profile by ID, or give Weight and Dimensions (and
// optionally Name) to have one created. Ownership and Active are read-only.
type DimensionProfile struct {
	ID         string      `json:"id,omitempty"`
	Name       string      `json:"name,omitempty"`
	Weight     *Weight     `json:"weight,omitempty"`
	Dimensions *Dimensions `json:"dimensions,omitempty"`
	Ownership  string      `json:"ownership,omitempty"` // "seller" or "whatnot"
	Active     *bool       `json:"active,omitempty"`
}

// Product is a product as Whatnot returns it. It carries no variants: variant
// ids, prices and stock come from ListVariants.
type Product struct {
	ID                string             `json:"id"`
	Title             string             `json:"title"`
	Description       string             `json:"description"`
	ExternalID        string             `json:"external_id"`
	URL               string             `json:"url"` // the product in the seller dashboard
	Category          *Category          `json:"category"`
	Attributes        []ProductAttribute `json:"attributes"`
	Options           []ProductOption    `json:"options"`
	Media             []Media            `json:"media"`
	DimensionProfile  *DimensionProfile  `json:"dimension_profile"`
	HazardousMaterial HazardousMaterial  `json:"hazardous_material"`
	CreatedAt         *time.Time         `json:"created_at"`
	UpdatedAt         *time.Time         `json:"updated_at"`
}

// CreateProductRequest is what a seller can set when creating a product.
// Title, Category and DimensionProfile are required by the API. The product
// starts as a draft; MerchandiseProduct publishes it.
type CreateProductRequest struct {
	Title       string             `json:"title"`
	Description string             `json:"description,omitempty"`
	ExternalID  string             `json:"external_id,omitempty"` // max 150 characters
	Category    Category           `json:"category"`
	Attributes  []ProductAttribute `json:"attributes,omitempty"`
	Options     []ProductOption    `json:"options,omitempty"`
	Media       []Media            `json:"media,omitempty"`
	// DimensionProfile is always sent. The spec marks it required but does
	// not say what an empty one means, so validating it is left to the API.
	DimensionProfile DimensionProfile `json:"dimension_profile"`
	// HazardousMaterial, when empty, takes the category's default.
	HazardousMaterial HazardousMaterial `json:"hazardous_material,omitempty"`
}

// UpdateProductRequest is a partial update: a nil field keeps its stored
// value. For the lists, nil keeps and an empty non-nil slice clears.
// HazardousMaterial can be changed but not cleared, and this type cannot send
// an explicit null, so Description and ExternalID can be emptied but not nulled.
type UpdateProductRequest struct {
	Title             *string            `json:"title,omitempty"`
	Description       *string            `json:"description,omitempty"`
	ExternalID        *string            `json:"external_id,omitempty"`
	Category          *Category          `json:"category,omitempty"`
	Attributes        []ProductAttribute `json:"attributes,omitzero"`
	Options           []ProductOption    `json:"options,omitzero"`
	Media             []Media            `json:"media,omitzero"`
	DimensionProfile  *DimensionProfile  `json:"dimension_profile,omitempty"`
	HazardousMaterial HazardousMaterial  `json:"hazardous_material,omitempty"`
}

// CreateProduct creates a draft product. Scope: write:inventory.
func (c *Client) CreateProduct(ctx context.Context, req CreateProductRequest) (Product, error) {
	if req.Title == "" {
		return Product{}, errors.New("whatnot: product title is required")
	}
	if req.Category.ID == "" {
		return Product{}, errors.New("whatnot: product category id is required")
	}
	var out Product
	err := c.do(ctx, http.MethodPost, "/products", nil, req, &out)
	return out, err
}

// ListProducts returns one page of the seller's products. Scope: read:inventory.
func (c *Client) ListProducts(ctx context.Context, params ListParams) (Page[Product], error) {
	var out Page[Product]
	q, err := params.query()
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/products", q, nil, &out)
	return out, err
}

// GetProduct returns one product. Scope: read:inventory.
func (c *Client) GetProduct(ctx context.Context, productID string) (Product, error) {
	var out Product
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodGet, "/products/"+id, nil, nil, &out)
	return out, err
}

// UpdateProduct applies a partial update and returns the product after it. A
// 422 can mean a field is not editable for this product. Scope: write:inventory.
func (c *Client) UpdateProduct(ctx context.Context, productID string, req UpdateProductRequest) (Product, error) {
	var out Product
	id, err := pathID("product id", productID)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodPatch, "/products/"+id, nil, req, &out)
	return out, err
}

// DeleteProduct deletes a product. A 409 means it cannot be deleted in its
// current state.
func (c *Client) DeleteProduct(ctx context.Context, productID string) error {
	id, err := pathID("product id", productID)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, "/products/"+id, nil, nil, nil)
}
