# db (package db_platform)

Postgres persistence layer. **Ent** ORM + **Atlas** migrations.

## Folder Structure

```
db/
├── schema/           # Ent schema definitions (source of truth for DB structure)
│   └── mixin/        # Reusable field sets applied across schemas
├── generated/        # Ent-generated Go code (NEVER hand-edit)
├── migrations/       # Atlas-managed SQL migration files (NEVER hand-edit)
├── client.go         # Postgres client wrapper (pgx driver)
└── generate.go       # go:generate directive for Ent codegen
```

## Mixins

| Mixin | Fields | Purpose |
|---|---|---|
| `WithSortableID` | `id` (KSUID, immutable) | Sortable IDs: creation order = alphabetical order |
| `WithCreationTracking` | `created_at` | Immutable creation timestamp |
| `WithUpdateTracking` | `updated_at`, `version` | Last modification; `version` for optimistic locking |
| `WithSoftDelete` | `deleted_at` (nullable) | Soft deletion — filter with `DeletedAtIsNil()` |

## Entities

```
erDiagram
    USER ||--o{ ITEM : "owns"
    ITEM ||--o{ ITEM_IMAGE : "has"
    ITEM }--o{ SELLING_PLACE : "listed on"
    ITEM }--o{ LABEL : "tagged"
    ITEM ||--o| WHATNOT_PRODUCT : "pushed as"

    USER {
        string idp_id UK "immutable"
        string email  UK
        string full_name
        enum   account_status "active|inactive|suspended"
    }

    ITEM {
        int    number                 "UK, immutable, 1..N in creation order"
        string name
        string description            "nullable"
        string category               "nullable"
        string condition              "nullable"
        enum   status                 "draft|listed|sold|archived"
        timestamp listed_at           "nullable, set while listed"
        timestamp first_listed_at     "nullable, first listing, never cleared"
        int64  acquisition_cost_cents "nullable"
        timestamp purchased_at        "nullable"
        int64  listing_price_cents    "nullable"
        float  length                 "nullable"
        float  width                  "nullable"
        float  height                 "nullable"
        enum   measurement_unit       "inch|cm, default inch"
        string extra_measurements     "nullable"
        int    weight_lbs             "nullable"
        float  weight_oz              "nullable"
        string notes                 "nullable"
        int64  sold_price_cents       "nullable"
        timestamp sold_at             "nullable"
        string user_items FK          "owner"
    }

    WHATNOT_PRODUCT {
        enum   status             "pending|synced|failed"
        string product_id         "UK when non-null; Whatnot's product id"
        string variant_id         "nullable; Whatnot's variant id"
        string product_url        "nullable; seller dashboard link"
        string category_id        "Whatnot category it was filed under"
        string pushed_title       "nullable"
        int64  pushed_price_cents "nullable"
        string last_error         "nullable; why the last push stopped"
        timestamp synced_at       "nullable"
        jsonb  product_json       "nullable; Whatnot's product reply, verbatim"
        jsonb  variant_json       "nullable; Whatnot's variant reply, verbatim"
        string item_whatnot_product FK "UK, immutable"
    }

    SELLING_PLACE {
        string name UK
        bool   is_builtin "default false"
    }

    LABEL {
        string name UK
    }

    ITEM_IMAGE {
        string upload_bucket "immutable"
        string upload_key    "immutable"
        string filename      "nullable"
        string content_type  "nullable"
        int64  size_bytes    "nullable"
        int    display_order "default 0"
        string item_images FK "immutable"
    }
```

`number` is the item's public-facing number ("5. little wooden duck"). The item repository assigns max+1 on create; rows are only ever soft-deleted, so a number is never reused. The migration that introduced it (`20261130062831`) was written by hand around Atlas's diff, because a bare `ADD COLUMN ... NOT NULL` cannot run on a table that has rows: it adds the column nullable, numbers existing items in creation order, then tightens it.

`whatnot_products` holds an item's counterpart on Whatnot — at most one row per item, created the first time a listing is pushed and kept across unlist/relist. The ids fill in as the push's steps succeed, which is how a retry knows where to resume. The two JSON columns are a snapshot from push time; Whatnot's own copy can change afterwards.

Prices are USD cents. Sales insight is computed from `sold_price_cents`/`sold_at` on sold items — no separate sales table yet. `listed_at` is stamped when an item moves to `listed` and cleared when it goes back to `draft`, so it times the current listing rather than the first one. `first_listed_at` is stamped on the first listing and never cleared, so time-from-listing-to-sale survives an unlist/relist. The `sold_place` edge is `ON DELETE RESTRICT`: a selling place with sales against it cannot be hard-deleted, so a sold item never loses the platform it sold on (the API soft-deletes places regardless).

## Workflow: Adding or Modifying a Schema

1. Edit or create the schema file in `schema/`
2. Run Ent codegen: `go generate ./db/...`
3. Generate the Atlas migration: `task generate-migration -- <descriptive_name>` (snake_case name; requires Docker)
4. Review the generated SQL in `migrations/`
5. Apply to local DB: `task apply-migrations`

## Rules

- Never hand-edit an applied `migrations/*.sql` or `atlas.sum` — generate a corrective migration instead. A freshly generated, unapplied migration that needs a data backfill may be rewritten before it ships; re-run `atlas migrate hash` and confirm `atlas migrate diff` reports no drift.
- Always run codegen before generating a migration (Atlas reads generated Ent code).
- Never hand-edit `generated/`.
