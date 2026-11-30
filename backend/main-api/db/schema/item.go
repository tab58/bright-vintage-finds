package schema

import (
	"main-api/db/schema/mixin"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

const (
	ItemStatusDraft    string = "draft"
	ItemStatusListed   string = "listed"
	ItemStatusSold     string = "sold"
	ItemStatusArchived string = "archived"
)

// Item is a vintage good in the owner's inventory. Prices are in USD cents.
type Item struct {
	ent.Schema
}

func (Item) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.WithSortableID{},
		mixin.WithCreationTracking{},
		mixin.WithUpdateTracking{},
		mixin.WithSoftDelete{},
	}
}

func (Item) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			NotEmpty(),
		field.String("description").
			Optional().
			Nillable(),
		field.String("category").
			Optional().
			Nillable(),
		field.String("condition").
			Optional().
			Nillable(),
		field.Enum("status").
			Values(ItemStatusDraft, ItemStatusListed, ItemStatusSold, ItemStatusArchived).
			Default(ItemStatusDraft),
		// Set when the item moves draft -> listed; cleared when it is unlisted.
		field.Time("listed_at").
			Optional().
			Nillable(),
		// Stamped the first time the item is ever listed and never cleared, so
		// "how long from listing to sale" survives an unlist/relist.
		field.Time("first_listed_at").
			Optional().
			Nillable(),
		field.Int64("acquisition_cost_cents").
			Optional().
			Nillable(),
		field.Time("purchased_at").
			Optional().
			Nillable(),
		field.Int64("listing_price_cents").
			Optional().
			Nillable(),

		// Physical measurements. L/W/H are structured; anything irregular goes
		// in extra_measurements.
		field.Float("length").
			Optional().
			Nillable(),
		field.Float("width").
			Optional().
			Nillable(),
		field.Float("height").
			Optional().
			Nillable(),
		field.Enum("measurement_unit").
			Values("inch", "cm").
			Default("inch"),
		field.Text("extra_measurements").
			Optional().
			Nillable(),

		// Weight in pounds and ounces, informational only.
		field.Int("weight_lbs").
			Optional().
			Nillable(),
		field.Float("weight_oz").
			Optional().
			Nillable(),

		field.Text("notes").
			Optional().
			Nillable(),

		// Shown in front of the name ("5. little wooden duck"). Assigned once
		// on create, counting up from 1, and never changed or reused.
		field.Int("number").
			Immutable().
			Unique(),

		// Set together when the item sells; sales insight is computed from these.
		field.Int64("sold_price_cents").
			Optional().
			Nillable(),
		field.Time("sold_at").
			Optional().
			Nillable(),
		field.String("sold_place_id").
			Optional().
			Nillable(),
	}
}

func (Item) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("owner", User.Type).
			Ref("items").
			Unique().
			Required(),

		edge.To("images", ItemImage.Type),

		// The item's product on Whatnot, once a listing has been pushed there.
		edge.To("whatnot_product", WhatnotProduct.Type).
			Unique(),

		// Places this item is (or was) listed for sale.
		edge.To("selling_places", SellingPlace.Type),

		// Item-type labels.
		edge.To("labels", Label.Type),

		// The platform where the item sold, set together with the sold fields.
		// RESTRICT, not SET NULL: a sold item must keep naming where it sold,
		// so a place with sales against it cannot be hard-deleted (the API
		// soft-deletes places anyway).
		edge.To("sold_place", SellingPlace.Type).
			Unique().
			Field("sold_place_id").
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
