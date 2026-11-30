package schema

import (
	"encoding/json"

	"main-api/db/schema/mixin"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

const (
	WhatnotProductPending string = "pending"
	WhatnotProductSynced  string = "synced"
	WhatnotProductFailed  string = "failed"
)

// WhatnotProduct is an Item's counterpart on Whatnot: the product the push
// created there, how far the push got, and what Whatnot answered. One row per
// item, kept across unlist/relist so a product is never created twice.
type WhatnotProduct struct {
	ent.Schema
}

func (WhatnotProduct) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixin.WithSortableID{},
		mixin.WithCreationTracking{},
		mixin.WithUpdateTracking{},
	}
}

func (WhatnotProduct) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("status").
			Values(WhatnotProductPending, WhatnotProductSynced, WhatnotProductFailed).
			Default(WhatnotProductPending),
		// Whatnot's ids. Empty until the step that yields them has succeeded,
		// which is how a retry knows where to resume.
		field.String("product_id").
			Optional().
			Nillable().
			Unique(),
		field.String("variant_id").
			Optional().
			Nillable(),
		// The product in the Whatnot seller dashboard.
		field.String("product_url").
			Optional().
			Nillable(),
		// What was sent, so a later sync can tell what Whatnot was told.
		field.String("category_id"),
		field.String("pushed_title").
			Optional().
			Nillable(),
		field.Int64("pushed_price_cents").
			Optional().
			Nillable(),
		// Why the last push stopped, shown to the owner. Cleared on success.
		field.Text("last_error").
			Optional().
			Nillable(),
		field.Time("synced_at").
			Optional().
			Nillable(),
		// Whatnot's replies, verbatim. A snapshot from push time: Whatnot's own
		// copy can change afterwards and these do not follow.
		field.JSON("product_json", json.RawMessage{}).
			Optional(),
		field.JSON("variant_json", json.RawMessage{}).
			Optional(),
	}
}

func (WhatnotProduct) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("item", Item.Type).
			Ref("whatnot_product").
			Unique().
			Required().
			Immutable(),
	}
}
