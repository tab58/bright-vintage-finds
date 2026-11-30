# internal/app — application core

Ports and adapters (hexagonal). The rules live here; the HTTP layer in
`api/` only translates the wire format. Plan and rationale:
`docs/plans/hexagonal-main-api.md`.

## Layout

| Path | Holds | May import |
|---|---|---|
| `domain/` | Types (`Item`, `ItemImage`, `Label`, `SellingPlace`), parsers, status and deletion rules, `Error` with its `Kind` | stdlib only |
| `ports/` | Repository and storage interfaces the use cases need | stdlib, `domain` |
| `ports/fakes/` | In-memory port implementations for the use-case tests | stdlib, `domain`, `ports` |
| `adapters/ent/` | Repository ports over the Ent client; the only place that maps rows to domain types | `db/generated`, `domain`, `ports` |
| `adapters/s3/` | `ImageStore` over the shared `aws_s3` client | `aws_s3`, `domain`, `ports` |
| `adapters/whatnot/` | `WhatnotGateway` over `internal/clients/whatnot`; the only place that builds Whatnot's request shapes | `clients/whatnot`, `domain`, `ports` |
| `app.go` | `Application` (the one root object), `Config`, `New`, and the label/selling-place use cases | stdlib, `domain`, `ports` |
| `items.go` | Item use cases: `CreateItem`, `GetItem`, `ListItems`, `UpdateItem`, `MarkItemSold`, `DeleteItem` | stdlib, `domain`, `ports` |
| `catalog.go` | The public catalog projection: `Catalog`, `CatalogFacets`, `CatalogImages` | stdlib, `domain`, `ports` |
| `whatnot.go` | The Whatnot push: `PushItemToWhatnot` and the push `UpdateItem` runs when an item enters listed | stdlib, `domain`, `ports` |
| `images.go` | Photo use cases: `ListItemImages`, `UploadItemImage`, `DeleteItemImage` | stdlib, `domain`, `ports` |
| `views.go` | The read models and wire-shaped inputs (`ItemView`, `CatalogPage`, `ItemInput`, …) | stdlib, `domain` |

The import direction is one-way. **`domain` imports nothing but the standard
library** — no Ent, no huma, no `net/http`. If a change wants to add one of
those, the logic belongs in a use case or an adapter instead.

Package `app` holds the use cases and nothing else: it imports `domain` and
`ports`, never `adapters/*` or `db/`. The composition root is
`cmd/app/main.go`, which builds the Ent repositories and the S3 store and
hands them to `app.New(app.Config{...})` as ports. That is also how the
integration tests in `api/routes` wire a real database, and how the unit tests
here wire `ports/fakes`.

## Rules that live here, not in handlers

- **The PATCH tri-state.** `domain.ClearableString` distinguishes *absent*
  (leave), *empty string* (clear) and *value* (set). Only `notes` is
  clearable. A cleared column must become NULL, never `""`.
- **Item numbers.** Every item gets `Number` on create: one more than the
  highest ever handed out, soft-deleted rows included, so a number is never
  reused and never changes (the Ent field is immutable). The repository
  assigns it (`ItemRepo.nextNumber`, max+1 backed by a unique index — two
  racing creates give one of them a 409), not the use case. `domain.Item.Title`
  is the one place that formats `"5. little wooden duck"`; clients show the
  `title` the API returns rather than building their own.
- **Listing timestamps.** `domain.PlanStatusChange` decides them. A first
  listing stamps `listed_at` and `first_listed_at`; a relisting refreshes only
  `listed_at`; re-sending the current status touches neither; going back to
  draft clears `listed_at`. `first_listed_at` is written once and never
  rewritten.
- **The Whatnot push.** An item entering `listed` (a listing stamp from
  `PlanStatusChange`, so re-sending `listed` is not one) with the builtin
  `Whatnot` place among its selling places is pushed: create product → read
  variant → set price → set stock to 1. The listing is saved after each step
  that yields an id, so a retry resumes there and a product is never created
  twice; a synced listing is left alone, which is what makes a relist reuse
  it. **A step Whatnot refuses is not an error to the caller** — the listing
  is marked `failed` with the reason and the item stays listed. Only failing
  to record the outcome is an error. `domain.NewWhatnotDraft` rejects an item
  without a weight or a list price before Whatnot is called. Dimensions are
  optional and all-or-nothing: they are sent only when the item has length,
  width and height, because the seller's Whatnot products are weight-only. The whole feature is off unless the gateway and the listing
  repository are both configured (`whatnotEnabled`). The category is the
  constant `domain.WhatnotCategoryID` ("Vintage Decor").
- **Sold needs a place.** From the payload or already stored; sales insight is
  built on that edge.
- **Deletion.** `domain.CanDelete`: never-listed drafts and archived items
  only. Deleting removes stored objects first, then photo rows, then the item.
- **Error wording.** The message a client sees is written in the domain, not
  at the edge, so a refactor cannot silently change the API contract.
  `api/routes/errors.go` only picks the status code from `Kind`.

## Behaviour preserved deliberately

These look like inconsistencies and are not to be "fixed" without a decision:

- `ItemRepository.StatusState` (the update path) finds soft-deleted rows;
  `LiveStatusState` (the delete path) does not. The two handlers queried
  differently before the move.
- `ListForItemIncludingDeleted` exists because item deletion clears objects
  for photos the owner had already removed.
- The admin item list reports `image_count` without object storage; the public
  catalog reports `0`, because it never loads the photo rows at all.
- The admin list loads photos per item; the catalog batches a whole page into
  one query. The public page can be large; the admin list is owner-only.
- `POST /admin/items` rejects `status: "sold"` without `sold_place_id` but
  never stores the place. Carried over from the old handler; likely a bug,
  left alone by the refactor.

## Testing

`domain` and the use cases in `app` are unit-tested against the fakes — no
Postgres, no S3 (`go test ./internal/app/...`). `adapters/ent` has one unit test
for the SQL it emits (`internal/app/adapters/ent/item_image_repo_test.go`
asserts the per-item lock issues `FOR UPDATE` on the item row, via a recording
`dialect.Driver`); its behaviour is otherwise covered by the integration tests
in `api/routes/` and the adapter's own `//go:build integration` tests, which
need the local Docker stack (`task up`, then `task run-integration-tests`).
Which rule each test proves — and which rules nothing proves yet — is tracked
in `backend/main-api/testing/REGISTRY.md`.
