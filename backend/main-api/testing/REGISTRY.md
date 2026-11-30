# main-api business rule registry

Every business rule this product enforces, where it is enforced, and the test
that proves it. This is the coverage record for `backend/main-api`. The rules
the web client owns have their own record in
[`frontend/public_site/testing/REGISTRY.md`](../../../frontend/public_site/testing/REGISTRY.md)
(`FE-*`), which took over this file's `BR-FLOW` area on 2026-09-16.

Supersedes `backend/main-api/test-cases.md` (folded in and deleted, 2026-09-16).
Behaviour itself is described in [`docs/agents/FUNCTIONAL_DESIGN.md`](../../../docs/agents/FUNCTIONAL_DESIGN.md);
this file does not restate it, it enumerates and tracks it.

## Levels

| Level | What it means here | How to run |
|---|---|---|
| **unit** | `go test`, in-memory ports from `internal/app/ports/fakes`, no Docker, no network | `task run-unit-tests` |
| **integration** | `//go:build integration` in `api/routes/` (through `humatest`) and in `internal/app/adapters/ent/` (the repositories against real Postgres directly), real Postgres from the local Docker stack; object storage is a local stub, not floci | `task up`, then `task run-integration-tests` |
| **E2E** | Nothing exists. No browser suite and no API-level flow suite. The frontend has its own Vitest unit + component suite (`FE-*`), which stubs this API rather than calling it | — |

## Coverage snapshot (2026-11-29)

279 test functions across 38 files (278 distinct names —
`TestSellingPlaceCRUD` exists in both the unit and integration suites):
`internal/app/domain` 32, package `app` 124, `ports/fakes` 23, `adapters/s3` 5,
`adapters/ent` 5 (3 unit, 2 integration), `internal/cfaccess` 3, `api` 3,
`cmd/app` 5, `cmd/app/config` 2, `api/routes` 46 (43 integration, 3 unit),
`internal/clients/whatnot` 24, `adapters/whatnot` 7.

| Area | Rules | covered | partial | gap | known-bug |
|---|---|---|---|---|---|
| `BR-ITEM` — item data | 15 | 15 | — | — | — |
| `BR-STATUS` — lifecycle | 8 | 8 | — | — | — |
| `BR-SALE` — sales | 5 | 4 | — | — | 1 |
| `BR-DEL` — deletion | 7 | 7 | — | — | — |
| `BR-PHOTO` — photos | 27 | 27 | — | — | — |
| `BR-CAT` — public catalog | 12 | 12 | — | — | — |
| `BR-TAX` — places & labels | 6 | 6 | — | — | — |
| `BR-SEC` — access | 9 | 9 | — | — | — |
| `BR-API` — the published contract | 2 | 2 | — | — | — |
| `BR-OPS` — boot & degraded modes | 8 | 8 | — | — | — |
| `BR-WN` — Whatnot client | 10 | 10 | — | — | — |
| `BR-WNP` — Whatnot push | 9 | 9 | — | — | — |
| **Total** | **118** | **117** | **—** | **—** | **1** |

The client's own rules are counted in the frontend registry, not here.

Every test function maps to at least one rule except two kinds of scaffolding:
the `ports/fakes` suite, which proves the **in-memory fakes reproduce Postgres
behaviour** (item numbering, soft-delete visibility, cursor paging,
display ordering, idempotent seeding) so a green unit test is not a false
negative — those are cited as *fake fidelity* against the rule they protect —
and `fakes/fakes_test.go::TestFakeErrorInjection`, which exercises the test
helper itself and backs no product rule.

Every rule in this file is `covered`. The one row that is not is
`BR-SALE-005`, a known bug whose divergence is pinned by a test rather than
fixed — that is a product decision, not a testing one.

## Conventions

- **ID**: `BR-<AREA>-<NNN>`, sequential within an area, never reused. A rule that
  stops being true is struck through with a date, not deleted and not renumbered.
- **Enforced in**: `domain` · `app` · `routes` · `ent` · `adapters/s3` ·
  `cfaccess` · `clients/whatnot` · `cmd` · `PWA`. More than one means defence in depth, and the
  registry names the authoritative one first.
- **Status**:
  - `covered` — a test asserts this rule at the level the rule needs.
  - `partial` — proven at one level but not where it can actually break (e.g.
    proven against fakes, never against Postgres; or the DB constraint is proven
    but the HTTP status mapping is not).
  - `gap` — nothing asserts it.
  - `known-bug` — the implemented behaviour diverges from the intended rule, on
    purpose, pending a decision.
- **Proof**: `file::TestFunc`, tagged `[u]` unit or `[i]` integration. Paths are
  relative to `backend/main-api/`. The mapping lives here only — Go test
  functions carry no rule-ID comments.

---

## Rules

### BR-ITEM — item data

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-ITEM-001 | An item's name is required, 1–300 characters | routes (`items.go` schema), PWA | covered | `routes/admin_contract_integration_test.go::TestItemNameIsRequiredAndBounded` [i] — missing, empty and 301-char names are 422; 300 is accepted |
| BR-ITEM-002 | Every item belongs to the single builtin owner, resolved once per create | app `items.go`, ent `owner_repo.go` | covered | `app/items_test.go::TestCreateAttributesTheItemToTheBuiltinOwner` [u]; `routes/api_integration_test.go::TestEnsureOwnerIdempotent` [i] |
| BR-ITEM-003 | An item with no status given is created as `draft`, with no listing timestamps | app `items.go`, ent schema default | covered | `app/items_test.go::TestCreateStatusRules` [u] |
| BR-ITEM-004 | Money is stored as USD cents (int64); no float prices anywhere | domain, ent schema | covered | `routes/admin_contract_integration_test.go::TestMoneyIsIntegerCents` [i] — cents survive a create/read round-trip unchanged, and a float price is refused by the schema rather than truncated. Also exercised throughout (`TestMarkSoldRecordsTheSale` [u], `TestSaleCorrections` [i]) |
| BR-ITEM-005 | `measurement_unit` is `inch` or `cm`; unknown and empty are rejected; absent leaves the stored value | domain `item.go`, app `items.go` | covered | `domain/item_test.go::TestParseMeasurementUnit` [u]; `app/items_test.go::TestMeasurementUnitIsParsedFromTheWire` [u] |
| BR-ITEM-006 | `notes` is tri-state: absent leaves, `""` clears to NULL, a value sets | domain `item_patch.go`, app `items.go` | covered | `domain/item_patch_test.go::TestClearable` [u]; `app/items_test.go::TestUpdateAppliesTheClearableTriState` [u]; `fakes/fakes_test.go::TestItemRepoUpdateAppliesTheTriState` [u]; `routes/api_integration_test.go::TestClearFieldsWithEmptyString` [i] |
| BR-ITEM-007 | On create, a blank `notes` is dropped, never stored as `""` | domain `ClearableString.Stored`, app | covered | `domain/item_patch_test.go::TestClearableStored` [u]; `app/items_test.go::TestCreateDropsBlankNotes` [u] |
| BR-ITEM-008 | Every item gets a `number` on create — 1, 2, 3… in creation order — that an update never changes and a delete never frees for reuse; responses carry it and `title` = `"<number>. <name>"`. (Replaced the Whatnot-number rule on 2026-11-29.) | ent `item_repo.go` (`nextNumber`, unique index, immutable field), domain `Item.Title`, routes | covered | `app/items_test.go::TestItemsAreNumberedInCreationOrder` [u] (numbering, rename, delete, title, list filter); `routes/api_integration_test.go::TestItemNumbersAreAssignedByTheRepository` [i] (the real adapter against Postgres, plus the unique index as the backstop for a race); `routes/admin_contract_integration_test.go::TestAdminListFiltersThroughTheAPI` [i] (`title` on the wire); fake fidelity: `fakes/fakes_test.go::TestItemRepoNumbersCountUpAndAreNeverReused` [u]. Not proven: two creates actually racing (the 409 path is the index plus `wrap`, asserted only as a constraint error); the backfill in migration `20261130062831` was checked by hand against a seeded Postgres, not by a kept test |
| BR-ITEM-009 | Unknown `selling_place_ids` / `label_ids` are rejected, naming the offending list | app `items.go` | covered | `app/items_test.go::TestCreateRejectsUnknownEdges` [u] |
| BR-ITEM-010 | An unparseable status is reported before unknown edge ids | app `items.go` (ordering) | covered | `app/items_test.go::TestCreateRejectsAnUnparseableStatusBeforeCheckingEdges` [u] |
| BR-ITEM-011 | On update, a nil edge list leaves the set alone; a non-nil one replaces it wholesale | app `items.go` | covered | `app/items_test.go::TestUpdateReplacesEdgeSetsOnlyWhenSent` [u]; `fakes/fakes_test.go::TestItemRepoUpdateReplacesEdgeSetsWholesale` [u] |
| BR-ITEM-012 | The admin list returns live items newest first, narrowed by name / place / label / item number / status; an invalid status is rejected | app `items.go`, ent `item_repo.go` | covered | `app/items_test.go::TestListFiltersAndRejectsABadStatus` [u]; `fakes/fakes_test.go::TestItemRepoListIsNewestFirstAndFiltered` [u]; `routes/admin_contract_integration_test.go::TestAdminListFiltersThroughTheAPI` [i] drives every filter through `GET /admin/items` against Postgres, including two filters at once and a 422 for an unparseable status — the adapter's filter transcription is no longer proven only against fakes |
| BR-ITEM-013 | A soft-deleted item disappears from every read path | ent, app | covered | `fakes/fakes_test.go::TestItemRepoSoftDeleteHidesFromReads` [u]; `routes/api_integration_test.go::TestDeleteOnlyNeverListedDrafts` [i]; `routes/public_catalog_integration_test.go::TestPublicItemsOnlyShowsListed` [i] |
| BR-ITEM-014 | A response's `first_listed_at` falls back to `listed_at` for pre-column rows; the deletion rules read the raw column instead | domain `item.go` | covered | `domain/item_test.go::TestEffectiveFirstListedAt` [u] |
| BR-ITEM-015 | An item response carries both names and ids for selling places and labels | domain `item.go`, routes | covered | `domain/item_test.go::TestItemEdgeAccessors` [u]; `routes/api_integration_test.go::TestItemLifecycleWithEdgesAndSearch` [i] |

### BR-STATUS — lifecycle and listing timestamps

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-STATUS-001 | Status is one of `draft`/`listed`/`sold`/`archived`; anything else is rejected with `invalid status "x"` | domain `item.go` | covered | `domain/item_test.go::TestParseStatus` [u]; `app/items_test.go::TestCreateStatusRules` [u]; `routes/api_integration_test.go::TestItemStatusFlow` [i] |
| BR-STATUS-002 | A first listing stamps both `listed_at` and `first_listed_at` | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` [u]; `app/items_test.go::TestUpdateStatusTimestamps` [u]; `routes/api_integration_test.go::TestItemStatusFlow` [i] |
| BR-STATUS-003 | A relisting refreshes `listed_at` only; `first_listed_at` is never rewritten | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` [u]; `app/items_test.go::TestUpdateFirstListedAtSurvivesRelisting` [u]; `routes/api_integration_test.go::TestFirstListedAtSurvivesRelist` [i] |
| BR-STATUS-004 | Re-sending the status an item already has touches neither timestamp | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` [u]; `routes/api_integration_test.go::TestItemStatusFlow` [i] |
| BR-STATUS-005 | Going back to `draft` clears `listed_at` and leaves `first_listed_at` | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` [u]; `app/items_test.go::TestUpdateStatusTimestamps` [u]; `routes/api_integration_test.go::TestItemStatusFlow` [i] |
| BR-STATUS-006 | Archiving touches no timestamps, from either draft or listed | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` [u]; `app/items_test.go::TestUpdateStatusTimestamps` [u]; `routes/api_integration_test.go::TestItemStatusFlow` [i] |
| BR-STATUS-007 | An item created directly as `listed` counts as a first listing | domain `PlanCreateStatus` | covered | `domain/item_rules_test.go::TestPlanCreateStatus` [u]; `app/items_test.go::TestCreateStatusRules` [u] |
| BR-STATUS-008 | The API validates the status *value* but not the *transition* — the flow is the client's (see the frontend registry's `FE-FLOW`) | routes, app | covered | `routes/api_integration_test.go::TestItemStatusFlow` [i] drives every move the PWA offers, plus a rejected value |

### BR-SALE — recording and correcting a sale

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-SALE-001 | Moving to `sold` is refused unless a selling place comes from the payload or is already stored | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestPlanStatusChange` + `TestPlanCreateStatus` [u]; `app/items_test.go::TestUpdateToSoldNeedsAPlaceFromEitherSide` [u]; `routes/api_integration_test.go::TestSoldRequiresPlace` [i] |
| BR-SALE-002 | `POST /admin/items/{id}/sold` writes status, date, price and place together and touches nothing else | app `items.go`, routes | covered | `app/items_test.go::TestMarkSoldRecordsTheSale` [u]; `routes/api_integration_test.go::TestSaleCorrections` [i] |
| BR-SALE-003 | An unknown `sold_place_id` is rejected with `unknown sold_place_id` | app `items.go` | covered | `app/items_test.go::TestUpdateRejectsAnUnknownSoldPlace` [u]; `routes/api_integration_test.go::TestSaleCorrections` [i] |
| BR-SALE-004 | A recorded sale stays correctable by PATCH (price, date, place) without reopening the item | routes, app | covered | `routes/api_integration_test.go::TestSaleCorrections` [i] |
| BR-SALE-005 | Creating an item with `status: sold` and a `sold_place_id` should store that place | app `items.go` | **known-bug** | The place is validated for presence but never stored — carried over from the pre-hexagonal handler. `routes/api_integration_test.go::TestSoldRequiresPlace` [i] locks in the 400 for a missing place, and `routes/admin_contract_integration_test.go::TestCreateAsSoldValidatesThePlaceButDoesNotStoreIt` [i] now pins the divergence itself — fixing the bug fails that test first, which is where the decision gets recorded |

### BR-DEL — deletion

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-DEL-001 | A never-listed draft is deletable | domain `CanDelete` | covered | `domain/item_rules_test.go::TestCanDelete` [u]; `app/items_test.go::TestDeleteEnforcesTheRulesAndClearsPhotos` [u]; `routes/api_integration_test.go::TestDeleteOnlyNeverListedDrafts` [i] |
| BR-DEL-002 | An archived item is deletable — archiving is the deliberate step before disposal | domain `CanDelete` | covered | same three as BR-DEL-001 |
| BR-DEL-003 | A once-listed draft or a live listing is refused with "archive it before deleting" (409) | domain `CanDelete`, routes `errors.go` | covered | `domain/item_rules_test.go::TestCanDelete` [u]; `routes/api_integration_test.go::TestDeleteOnlyNeverListedDrafts` [i] |
| BR-DEL-004 | A sold item is never deletable, archived or not (409) | domain `CanDelete` | covered | `domain/item_rules_test.go::TestCanDelete` [u]; `routes/api_integration_test.go::TestDeleteOnlyNeverListedDrafts` [i] |
| BR-DEL-005 | Deleting removes stored objects first, then photo rows, then the item | app `items.go` | covered | `app/items_test.go::TestDeleteEnforcesTheRulesAndClearsPhotos` [u]; `routes/api_integration_test.go::TestDeleteDraftRemovesImages` [i]; `app/items_test.go::TestS24ADegradedPhotoDoesNotBreakItemDeletion` + `app/images_delete_t5_test.go::TestT5S24ADegradedPhotoDoesNotBreakItemDeletion` [u] — a photo whose object was already removed by a failed photo delete (the reported degraded state) does not stop the item delete |
| BR-DEL-006 | Object clearing covers photos the owner had already removed (soft-deleted rows) | app `items.go`, ent `ListForItemIncludingDeleted` | covered | `app/items_test.go::TestDeleteEnforcesTheRulesAndClearsPhotos` [u]; `fakes/fakes_test.go::TestItemImageRepoDeletedRowsStayVisibleToTheDeletePath` [u] |
| BR-DEL-007 | Without object storage the delete still removes the rows and the item | app `items.go` | covered | `app/items_test.go::TestDeleteWithoutStorageStillRemovesTheRows` [u] |

### BR-PHOTO — photos

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-PHOTO-001 | An upload over 15 MB is rejected | domain `image.go` | covered | `domain/image_test.go::TestValidateUpload` [u]; `app/images_test.go::TestUploadRejectsBadPayloads` [u]; `routes/item_images_integration_test.go::TestUploadOverTheCapIs413` [i] (413 over HTTP, nothing written to the store) |
| BR-PHOTO-002 | Only `image/jpeg`, `image/png`, `image/webp` are accepted, matched case-insensitively | domain `image.go`, routes (multipart contentType) | covered | `domain/image_test.go::TestValidateUpload` [u]; `app/images_test.go::TestUploadRejectsBadPayloads` [u] |
| BR-PHOTO-003 | Size is checked before type, so an oversize unsupported file reads as too large | domain `image.go` | covered | `domain/image_test.go::TestValidateUpload` [u] |
| BR-PHOTO-004 | The object key is `items/<item-id>/<opaque-id><ext>`; the filename's extension wins, the content type's is the fallback | domain `ObjectKey` | covered | `domain/image_test.go::TestObjectKey` [u]; `app/images_test.go::TestUploadStoresTheObjectThenTheRow` [u]; `routes/item_images_integration_test.go::TestUploadItemImageOverHTTP` [i] |
| BR-PHOTO-005 | The object is written before the row, so a failure leaves no row pointing at nothing | app `images.go` | covered | `app/images_test.go::TestUploadStoresTheObjectThenTheRow` [u] |
| BR-PHOTO-006 | An upload against a missing or dead item is refused before storage is spent | app `images.go` | covered | `app/images_test.go::TestUploadNeedsTheItemToExist` [u]; `routes/item_images_integration_test.go::TestUploadToAMissingItemIsRefusedBeforeStorage` [i] (404, and nothing reaches the store) |
| BR-PHOTO-007 | A new photo takes the next display order; a photo delete closes the gap it leaves, so live orders stay contiguous; lists come back in display order | app `images.go`, ent | covered | `app/images_test.go::TestUploadStoresTheObjectThenTheRow` + `TestListImagesReturnsFreshURLsInDisplayOrder` [u]; `fakes/fakes_test.go::TestItemImageRepoOrdersByDisplayOrder` + `TestItemImageRepoAppendForItemCountsUnderTheLock` [u]; `routes/item_images_integration_test.go::TestUploadedPhotosListInDisplayOrderWithURLs` [i]. The delete half is `domain/image_test.go::TestCompactDisplayOrder` [u] and the S-5/S-5a/S-6 scenarios below |
| BR-PHOTO-008 | The cover is the first photo in display order, not the first uploaded | domain `Cover`, app | covered | `domain/image_test.go::TestCover` [u]; `app/items_test.go::TestViewCarriesPhotoCountAndCover` [u]; `routes/api_integration_test.go::TestListCarriesCoverImageURL` [i] |
| BR-PHOTO-009 | View URLs are presigned and short-lived (15 minutes) | domain `PresignTTL`, `adapters/s3` | covered | `adapters/s3/store_test.go::TestViewURLPassesThePresignTTLThrough` [u] records what the store hands the presigner and pins it to 15 minutes; URLs themselves are asserted by `app/images_test.go::TestListImagesReturnsFreshURLsInDisplayOrder` [u] |
| BR-PHOTO-010 | A presign failure surfaces as an error, never as an item with no cover | app, `adapters/s3` | covered | `app/images_test.go::TestPresignFailureIsReportedNotSwallowed` [u]; `adapters/s3/store_test.go::TestViewURLReportsPresignFailureAsInternal` [u] |
| BR-PHOTO-011 | An internal presign host is rewritten to its public form exactly once, and only when both endpoints are configured | `adapters/s3/store.go` | covered | `adapters/s3/store_test.go::TestViewURLRewritesTheEndpoint` [u] |
| BR-PHOTO-012 | Without object storage, listing, uploading and deleting photos report 503 rather than dereferencing a nil store | app `images.go` | covered | `app/images_test.go::TestUploadWithoutStorageIsUnavailable` + `TestListItemImagesWithoutStorageIsUnavailable` + `TestDeleteItemImageWithoutStorageIsUnavailable` [u]; `routes/item_images_integration_test.go::TestPhotoRoutesWithoutStorageAre503` + `TestDeletePhotoWithoutStorageIs503` [i], which register the routes deliberately — production would not (BR-OPS-005) — to prove the status mapping |
| BR-PHOTO-013 | An empty filename is stored as NULL, never as `""` | domain `FilenameOrNil` | covered | `domain/image_test.go::TestFilenameOrNil` [u] |
| BR-PHOTO-014 | `POST /admin/items/{id}/images` accepts a real multipart photo and buffers it in memory (the production image is `FROM scratch` and has no `/tmp`) | routes `item_images.go` | covered | `routes/item_images_integration_test.go::TestUploadItemImageOverHTTP` [i] drives a real multipart POST end to end; `TestUploadLargePhotoNeverTouchesTheFilesystem` [i] is the regression: a 512 KiB photo with `TMPDIR` pointed at a directory that does not exist, which 422s with the 8 KiB default and passes only while the upload stays in memory. Both run on **humago**, the adapter production uses — `humatest` wires `humaflow`, whose `MultipartMaxMemory` is a different variable, so a humatest upload would pass while production still failed |
| BR-PHOTO-015 | New objects go to the configured upload bucket | `adapters/s3/store.go` | covered | `adapters/s3/store_test.go::TestBucketIsTheConfiguredUploadTarget` [u]; `app/images_test.go::TestUploadStoresTheObjectThenTheRow` [u] |
| BR-PHOTO-016 | Storage failures surface as internal domain errors, never as raw AWS errors | `adapters/s3/store.go` | covered | `adapters/s3/store_test.go::TestUploadAndDeletePassThroughAndWrapFailures` [u] |

The single-photo delete. The rule is `domain.CanDeletePhoto` — the **draft-only**
gate, deliberately distinct from `CanDelete`, which additionally requires
never-listed, so a draft that was once listed can have a photo removed even
though the item itself cannot be deleted.

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-PHOTO-017 | A photo can be deleted only while the item is a `draft`; `listed`, `sold` and `archived` are refused with 409 and the pinned detail `photos can only be deleted while the item is a draft` | domain `item_rules.go` (`CanDeletePhoto`), routes `errors.go` | covered | `domain/item_rules_test.go::TestCanDeletePhoto` + `TestI8CanDeletePhotoRefusesEveryNonDraftStatus` [u]; `app/images_test.go::TestDeleteItemImageRefusesEveryNonDraftStatus` [u]; `app/images_delete_test.go::TestS9AListedItemRefusesPhotoDeletion` + `TestS10ASoldItemRefusesPhotoDeletion` + `TestS11AnArchivedItemRefusesPhotoDeletion` + `TestN3ANonDraftDeleteIsRefusedWithAClientError` [u]; `routes/item_images_integration_test.go::TestDeletePhotoConflictDetails` [i] |
| BR-PHOTO-018 | A draft that was once listed still allows a photo delete — the gate is `CanDeletePhoto`, not `CanDelete` | domain `item_rules.go` | covered | `domain/item_rules_test.go::TestCanDeletePhoto` [u]; `app/images_test.go::TestDeleteItemImagePassesTheGateForAnyDraft` + `app/images_delete_test.go::TestS8ADraftThatWasEverListedPassesTheGate` [u]; `pages/Item.test.tsx::deleting a photo › offers an x on each photo of a draft, including an ever-listed one (S-8)` [c] in the client registry (`FE-PHOTO-010`) |
| BR-PHOTO-019 | The item's liveness is resolved **first**: a missing or soft-deleted item is 404 `item not found` before the photo is looked up, and it wins over a foreign or absent photo id | app `images.go` (step order), `ent`/fakes `LiveStatusState` | covered | `app/images_test.go::TestDeleteItemImageResolvesLivenessFirst` [u]; `app/images_delete_test.go::TestS12AMissingOrSoftDeletedItemIsNotFound` + `TestS18AMissingItemWinsOverAForeignPhotoId` [u]; `routes/item_images_integration_test.go::TestDeletePhotoNotFoundDetails` [i] |
| BR-PHOTO-020 | A photo is resolved from the item's **own live** sequence: an absent id, an already-deleted id, a soft-deleted row and a photo belonging to another item all read as 404 `photo not found`, so nothing about another item leaks | app `images.go` (`ListForItem`), domain `CompactDisplayOrder` | covered | `domain/image_test.go::TestCompactDisplayOrderRefusesAbsentPhoto` + `TestI5CompactionNeverResolvesAnotherItemsPhoto` [u]; `app/images_test.go::TestDeleteItemImageResolvesThePhotoFromTheItemsOwnSequence` [u]; `app/images_delete_test.go::TestS13APhotoIdThatNamesNoRowIsNotFound` + `TestS14ReplayingACompletedDeleteIsNotFound` + `TestS15ASoftDeletedPhotoRowIsNotResolved` [u]; `routes/item_images_integration_test.go::TestDeletePhotoNotFoundDetails` [i] |
| BR-PHOTO-021 | A foreign photo id on a non-draft item reads as 404, not 409 — photo resolution precedes the draft gate | app `images.go` (step order) | covered | `app/images_delete_test.go::TestS17AForeignPhotoOnANonDraftItemIsNotFound` + `TestI5AForeignPhotoRowSurvivesTheRequest` [u]; `routes/item_images_delete_t7_integration_test.go::TestN7ADeleteNamingOneItemCannotRemoveAnotherItemsPhoto` [i] |
| BR-PHOTO-022 | The S3 object is deleted **before** the first atomic write, exactly once per request; a failed object delete is 503 and leaves the row and every display_order untouched | app `images.go` (step 5) | covered | `app/images_test.go::TestS20AFailedObjectDeleteAbortsTheWholeDelete` + `app/images_delete_t5_test.go::TestT5S20AFailedObjectDeleteAbortsTheWholeDelete` [u] |
| BR-PHOTO-023 | The row hard-delete and the siblings' renumber are ONE atomic write; the live id set is re-read under a per-item lock and a snapshot that no longer matches writes nothing and returns the retryable 409 | app `images.go`, `ports/repositories.go`, `ent` `HardDeleteAndRenumber` | covered | `fakes/fakes_test.go::TestItemImageRepoHardDeleteAndRenumberRefusesAStaleSnapshot` + `TestItemImageRepoHardDeleteAndRenumberAppliesDeleteAndAssignmentsTogether` + `TestItemImageRepoHardDeleteAndRenumberWritesNothingOnAWriteFailure` + `TestItemImageRepoHardDeleteAndRenumberRefusesANonLiveTarget` [u]; `ports/fakes/item_image_repo_persistence_test.go::TestPersistStaleCompactionIsRefusedAndNothingIsWritten` + `TestAtomicRowWriteFailureLeavesTheStateFullyBeforeAndARetryCompletes` [u]; `adapters/ent/item_image_repo_integration_test.go::TestHardDeleteAndRenumberRefusesAStaleSnapshot` + `TestHardDeleteAndRenumberCommitsDeleteAndRenumber` [i]; `adapters/ent/item_image_repo_atomicity_integration_test.go::TestHardDeleteAndRenumberRollsBackWhenTheRenumberCannotCommit` [i] |
| BR-PHOTO-024 | The renumber drops the removed row and reassigns 0..n-2 in the survivors' prior relative order: deleting the maximum-order photo changes nothing, deleting the cover promotes the next, deleting the only photo leaves zero | domain `image.go` (`CompactDisplayOrder`) | covered | `domain/image_test.go::TestCompactDisplayOrder` + `TestI1CompactDisplayOrderKeepsLiveOrdersContiguousAndUnique` [u]; `app/images_delete_t5_test.go::TestT5S5DeletingANonCoverPhotoRenumbersTheGapAway` + `TestT5S5aDeletingTheMaximumOrderPhotoLeavesTheOthersUntouched` + `TestT5S6DeletingTheCoverPromotesTheNextPhotoAndN2Holds` + `TestT5S7DeletingTheOnlyPhotoLeavesZeroWhichIsValid` [u] |
| BR-PHOTO-025 | The per-item lock is shared: the upload path's count-and-insert (`AppendForItem`), the single-photo delete's write and the item delete all take the same `SELECT … FOR UPDATE` on the item row, so no two can interleave; the delete route is scoped to one photo per request | app `images.go`, `items.go`, `ent`,`fakes` | covered | `adapters/ent/item_image_repo_test.go::TestLockItemSelectsForUpdateOnTheItemRow` [u] (SQL-visible, no Docker); `adapters/ent/item_image_repo_integration_test.go::TestLockItemBlocksASecondWriter` [i]; `fakes/fakes_test.go::TestItemImageRepoLockIsNotReentrant` + `TestItemImageRepoHardDeleteForItemTakesTheLock` + `TestItemImageRepoAppendForItemCountsUnderTheLock` [u]; `ports/fakes/item_image_repo_persistence_test.go::TestN6EachWriteIsOnePerItemLockedTransaction` [u]; `app/images_delete_test.go::TestS36EveryRequestRemovesAtMostTheOnePhotoItNames` + `TestT6S27ADeleteRacesAnUploadOnTheSameItem` + `TestT6S28CoverDeletionRacingAnUploadKeepsTheCoverDeterministic` [u] |
| BR-PHOTO-026 | Under a persistent race the delete re-reads and recomputes **once**; a second stale refusal ends the request as 409 with the pinned detail `the item's photos changed; try again`, with no third attempt, so a request always terminates | app `images.go` (bounded retry), domain `errors.go` (`ErrStalePhotoSet`) | covered | `domain/errors_test.go::TestErrStalePhotoSetMatchesOnKindAndMessage` + `TestConflictDiscriminatorIsThePinnedMessage` [u]; `ports/fakes/item_image_repo_persistence_test.go::TestPersistTheStaleRefusalIsNeverRetriedPastTheBound` [u]; `app/images_delete_t6_test.go::TestT6S37TheStaleRefusalIsRetryableAndLosslessOnTheRowSide` + `TestT6I1AndI9HoldThroughTheRealDeletePathUnderStagedInterleavings` [u]; `app/harness_invariants_test.go::TestI9ADeleteRequestEndsWithADefiniteAnswerAfterAtMostOneRetry` [u]; `routes/item_images_integration_test.go::TestDeletePhotoStaleRefusalOverHTTP` [i] |
| BR-PHOTO-027 | A completed delete is idempotent on retry: `DeleteObject` of an absent key is success, so a request that lost its object but not its row recovers cleanly and leaves a gap-free sequence | app `images.go`, `adapters/s3` | covered | `app/images_test.go::TestS21AMissingObjectDoesNotFailTheDelete` + `TestS23RetryingAfterARowFailureCompletesTheDelete` + `TestS22ARowFailureAfterTheObjectIsGoneIsReportedNotDisguised` [u]; `app/images_delete_t5_test.go::TestT5S21AMissingObjectDoesNotFailTheDelete` + `TestT5S23RetryingAfterARowFailureCompletesTheDelete` + `TestT5S22I3RowFailureAfterTheObjectIsGoneIsReportedNotDisguised` [u] |

### BR-CAT — public catalog

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-CAT-001 | Only `listed`, non-deleted items are public | app `catalog.go`, ent | covered | `app/catalog_test.go::TestCatalogShowsOnlyListedItems` [u]; `routes/public_catalog_integration_test.go::TestPublicItemsOnlyShowsListed` [i] |
| BR-CAT-002 | The public item payload carries no acquisition cost, purchase date, notes, selling places, sold data or status; the item `number` and `title` are public on purpose | routes `public_items.go` | covered | `routes/public_catalog_integration_test.go::TestPublicItemsOnlyShowsListed` [i] (asserts on raw JSON keys) |
| BR-CAT-003 | Page size defaults to 24 and is capped at 60 | domain `ClampPageSize`, routes schema | covered | `domain/item_patch_test.go::TestClampPageSize` [u] |
| BR-CAT-004 | Cursor paging walks newest-first with no repeats and no gaps | app `catalog.go`, ent | covered | `app/catalog_test.go::TestCatalogPagesWithACursor` [u]; `fakes/fakes_test.go::TestItemRepoCatalogPagingWalksTheCursor` [u]; `routes/public_catalog_integration_test.go::TestPublicItemsPagination` [i] |
| BR-CAT-005 | `next_cursor` is present only when another page exists — an exactly-full page has none | app `catalog.go` | covered | `app/catalog_test.go::TestCatalogPageExactlyFullHasNoCursor` [u]; `routes/public_catalog_integration_test.go::TestPublicItemsPagination` [i] |
| BR-CAT-006 | `query`, `category` and `label` filter server-side | app, ent | covered | `app/catalog_test.go::TestCatalogFiltersByCategoryAndLabel` [u]; `routes/public_catalog_integration_test.go::TestPublicItemsFilters` [i] |
| BR-CAT-007 | `/public/filters` lists only the categories and labels present among listed items | app `catalog.go`, ent | covered | `app/catalog_test.go::TestCatalogFacetsComeFromListedItemsOnly` [u]; `fakes/fakes_test.go::TestItemRepoListedFacetsCoverListedItemsOnly` [u]; `routes/public_catalog_integration_test.go::TestPublicFiltersFromListedItemsOnly` [i] |
| BR-CAT-008 | Photos of an item that is not listed are private: the public photo route 404s for draft, sold, archived and unknown ids | app `catalog.go` | covered | `app/catalog_test.go::TestCatalogImagesAreGatedByStatus` [u]; `routes/public_catalog_integration_test.go::TestPublicItemImagesGatedByStatus` [i] |
| BR-CAT-009 | The public image payload carries no `upload_key` or `upload_bucket` | routes `public_items.go` | covered | `routes/public_catalog_integration_test.go::TestPublicItemImagesGatedByStatus` [i] |
| BR-CAT-010 | A catalog page loads its covers in one batched query, not one per item | app `catalog.go` | covered | `app/catalog_test.go::TestCatalogBatchesCoverLookups` [u] |
| BR-CAT-011 | Without storage the catalog reports `0` images and no covers, while the admin list still reports its count — a deliberate divergence | app `catalog.go` vs `items.go` | covered | `app/catalog_test.go::TestCatalogWithoutStorageReportsNoPhotos` + `TestCatalogImagesWithoutStorageIsEmptyNotNil` [u]; `app/items_test.go::TestViewWithoutStorageCountsPhotosButHasNoCover` [u]; `routes/api_integration_test.go::TestListWithoutStorageHasNoCover` [i] |
| BR-CAT-012 | A **listed** item with zero photos serves the public photo route as 200 with an empty list, not 404 — the route's 404 is reserved for an unlisted or missing item, and the same zero-photo item reads back without error through the admin view, the inventory list and the catalog | app `catalog.go` (`CatalogImages`) | covered | `app/catalog_test.go::TestS32I7ZeroPhotoListedItemServesAnEmptyImageList` [u] (both directions of the gate in one test) + `TestN4ZeroPhotosIsValidOnEverySurface` [u]; `app/harness_invariants_test.go::TestI7PublicPhotosAreGatedByListingAndEmptyAtZeroPhotos` [u]; `routes/public_catalog_integration_test.go::TestS32PublicPhotoRouteServesAnEmptyListForAListedZeroPhotoItem` [i] |

### BR-TAX — selling places and labels

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-TAX-001 | The six builtin selling places are seeded at boot, idempotently | domain `BuiltinSellingPlaces`, app, ent | covered | `app/app_test.go::TestSeedBuiltinPlacesIsIdempotent` [u]; `fakes/fakes_test.go::TestSellingPlaceEnsureBuiltinsIsIdempotent` [u]; `routes/api_integration_test.go::TestSeedBuiltinSellingPlacesIdempotent` [i] |
| BR-TAX-002 | A builtin the owner soft-deleted is not resurrected by the next boot seed | ent `selling_place_repo.go` | covered | `fakes/fakes_test.go::TestSellingPlaceEnsureBuiltinsIsIdempotent` [u]; `routes/api_integration_test.go::TestSeedBuiltinSellingPlacesIdempotent` [i] |
| BR-TAX-003 | Place and label names are unique; a duplicate is refused | ent schema | covered | The DB constraint is proven by `routes/api_integration_test.go::TestSellingPlaceCRUD` [i] (driving Ent directly); `routes/admin_contract_integration_test.go::TestDuplicateTaxonomyNameIs409` [i] asserts the API answers 409 with the domain's "already exists" wording, for both places and labels |
| BR-TAX-004 | Deleting a place or label is a soft delete; an unknown or empty id errors | app `app.go`, ent | covered | `app/app_test.go::TestLabelCRUD` + `TestSellingPlaceCRUD` [u]; `routes/api_integration_test.go::TestSellingPlaceCRUD` [i] |
| BR-TAX-005 | A selling place with sales against it cannot be hard-deleted; the API's soft delete leaves the sale intact | ent (`ON DELETE RESTRICT`) | covered | `routes/api_integration_test.go::TestSoldPlaceCannotBeHardDeleted` [i] |
| BR-TAX-006 | Create responses carry a JSON body — a bodyless huma response 204s and breaks every inline "Add place/label" | routes | covered | `routes/api_integration_test.go::TestCreateReturnsJSONBody` [i] covers places and labels; `routes/admin_contract_integration_test.go::TestEveryCreateReturnsAJSONBody` [i] adds the item create and the mark-sold endpoint, the two that were never re-checked |

### BR-SEC — access and trust boundaries

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-SEC-001 | When configured, `/admin/*` requires a valid Cloudflare Access assertion, verified in-app against the team JWKS | cfaccess | covered | `cfaccess/cfaccess_test.go::TestConfiguredVerification` [u] |
| BR-SEC-002 | Expired, wrong-audience, unknown-key, unsigned-garbage and expiry-less assertions are all 401 | cfaccess | covered | `cfaccess/cfaccess_test.go::TestConfiguredVerification` [u] |
| BR-SEC-003 | Non-admin paths pass through untouched, and `/administrata` is not an admin path | cfaccess | covered | `cfaccess/cfaccess_test.go::TestConfiguredVerification` + `TestUnconfiguredModes` [u] |
| BR-SEC-004 | Unconfigured + development leaves `/admin` open; unconfigured + production fails closed, including the bare `/admin` path | cfaccess | covered | `cfaccess/cfaccess_test.go::TestUnconfiguredModes` [u] |
| BR-SEC-005 | Half-configured (team domain or AUD, not both) fails at construction, not at request time | cfaccess | covered | `cfaccess/cfaccess_test.go::TestNewConfigModes` [u] |
| BR-SEC-006 | `/public/*` is never guarded — the shop front must work for anyone | cfaccess (path prefix) | covered | `cfaccess/cfaccess_test.go::TestUnconfiguredModes` [u] passes `/public/items`, `/public/filters` and `/public/items/{id}/images` while the guard fails closed in production, and `TestConfiguredVerification` [u] passes them with no assertion present |
| BR-SEC-007 | Secrets (`MAIN_DB_URL`, `REDIS_URL`) never reach the startup config log | cmd `config` (`json:"-"`) | covered | `cmd/app/config/config_test.go::TestSecretsNeverReachTheConfigLog` [u] marshals a config carrying credentialed DSNs and asserts neither the DSNs nor the password survive, while the non-secret fields still do |
| BR-SEC-008 | An expired Access session re-authenticates instead of erroring: an `/admin/*` fetch answered with an Access redirect (`response.type === 'opaqueredirect'`, from `redirect: 'manual'`) reloads the page once per tab session so Cloudflare can serve its login page | PWA `src/api/client.ts` | covered | Proven client-side as `FE-API-002`/`FE-API-003`. The end-to-end round-trip against a real edge is still hand-verified only |
| BR-SEC-009 | `/inventory*` navigations are never answered from the service-worker cache, so the Access login redirect always reaches the browser | `vite.config.ts` (`navigateFallbackDenylist`) | covered | The build config is asserted as `FE-PWA-001`, and the **generated** `dist/sw.js` by `frontend/public_site/scripts/check-sw.mjs`, which runs in CI after the build (`task front-check-sw`) |

### BR-API — the published wire contract

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-API-001 | The OpenAPI document is generated from the registered routes and checked in, so a wire change is a reviewable diff rather than a blank screen in the PWA | `api/register.go`, `testing/openapi.json` | covered | `api/openapi_test.go::TestOpenAPIDocumentIsCurrent` [u] regenerates the document from the fullest wiring and fails when it differs from the checked-in file (`-update` rewrites it) |
| BR-API-002 | The web client's calls, and the fields it reads and sends, match that document — neither side may drift alone | `testing/openapi.json`, PWA `src/api` | covered | `frontend/public_site/src/api/contract.test.ts` (`FE-API-013`) reads this file and asserts all 17 routes it calls exist, that every field the pages index into is present, that the public payload still omits the private ones, and that the filters and the multipart field name are as it sends them |

### BR-OPS — boot, configuration and degraded modes

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-OPS-001 | `ENV` (development\|production) and `SERVER_PORT` are required; `MAIN_DB_URL` is required in production | cmd `config` | covered | `cmd/app/config/config_test.go::TestValidate` [u], table-driven over every branch: missing/unknown `ENV`, missing port, production without a database, and development booting without one |
| BR-OPS-002 | `S3_BASE_ENDPOINT` without `S3_UPLOAD_BUCKET` is a boot error | cmd `main.go` | covered | `cmd/app/main_test.go::TestImageStoreNeedsABucketWhenTheEndpointIsSet` [u] — the guard returns before any AWS call, so the test needs no network |
| BR-OPS-003 | With storage configured, boot pings (HeadBucket) the upload bucket and fails fast | cmd `main.go`, shared `aws_s3` | covered | `cmd/app/main_test.go::TestImageStoreFailsFastWhenTheBucketIsUnreachable` [u] points the endpoint at a closed port and asserts the wrapped "failed to reach object storage" boot error, bounded in time; the client's `Ping` itself is covered in the shared module (`environment/shared/golang/clients/aws_s3/client_test.go::TestPing`) |
| BR-OPS-004 | Without a database the server still boots and serves only the platform routes | cmd `main.go`, `api/register.go` | covered | `api/register_test.go::TestWithoutAnApplicationOnlyPlatformRoutesAreServed` [u] builds the server with a nil application and asserts the OpenAPI paths are exactly `/healthz` |
| BR-OPS-005 | Without object storage the photo routes are never registered, and `HasImageStore` is false — including on a nil `*Application` | app `app.go`, `api/register.go` | covered | `app/app_test.go::TestHasImageStore` + `TestNewFillsTheOptionalPorts` [u] prove the probe; `api/register_test.go::TestImageRoutesAreRegisteredOnlyWithStorage` [u] proves `NewServer` skips the upload path without a store and keeps every other route |
| BR-OPS-006 | The builtin place seed runs at boot and fails the process, so a broken seed surfaces at deploy time | cmd `main.go` | covered | `cmd/app/main_test.go::TestSeedFailureAbortsTheBoot` [u] injects a failing places repository and asserts the wrapped boot error; `TestSeedSucceedsOnAFreshDatabase` [u] and `TestBootstrapFailsOnAnUnusableDatabaseURL` [u] cover the other two boot outcomes. `run()` now calls a `bootstrap()` seam so this is reachable |
| BR-OPS-007 | Domain error kinds map to 400 / 404 / 409 / 413 / 503, and anything else is a 500 with no detail leaked | routes `errors.go`, domain | covered | Kind plumbing is covered (`domain/errors_test.go::TestKindOf`, `TestErrorIsMatchesOnKind` [u]; `app/items_test.go::TestRepositoryFailuresStayInternal` [u]); 400/404/409 are asserted over HTTP across the integration suite, 413/503 by `routes/item_images_integration_test.go::TestUploadOverTheCapIs413` + `TestPhotoRoutesWithoutStorageAre503` [i], and the 500 by `routes/admin_contract_integration_test.go::TestRepositoryFailureIs500WithoutDetail` [i], which closes the pool under a live server and asserts the driver error does not reach the body. **That test found a real leak**: huma attaches the cause to a non-`StatusError`'s `errors[]`, so `toHTTP` now returns a bare 500 and logs the cause (2026-09-16) |
| BR-OPS-008 | The client-visible error message is written in the domain; the HTTP layer only picks the status code | domain, routes | covered | `domain/errors_test.go::TestErrorMessage` [u]; `domain/item_test.go::TestParseStatus` [u] pins the exact wire strings |

### BR-WN — Whatnot Seller API client

`internal/clients/whatnot` is a standalone outbound client (products, variants,
inventory, merchandising). Its one caller is the push's gateway adapter
(`BR-WNP`). There is no integration or E2E level to prove here: Whatnot documents no sandbox, and every rule
below is about what the client puts on the wire, which a local `httptest`
server observes completely.

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-WN-001 | A client needs a token and an HTTPS base URL (plain HTTP only to loopback), and never follows a redirect, so the token cannot be sent in clear text or to another address; every request carries it as `Authorization: Bearer` | `clients/whatnot` | covered | `internal/clients/whatnot/client_test.go::TestNew` [u], table-driven over the production URL, loopback HTTP, an empty token, plain HTTP to a remote host, unparseable URLs and a base URL with a query or fragment; `TestRequestsCarryTheBearerToken` [u] reads the header off the wire; `TestRedirectsAreNeverFollowed` [u] answers a POST with a 308 and asserts an `*APIError`, zero calls on the redirect target, and an unmodified caller-supplied `http.Client` |
| BR-WN-002 | Each method uses the documented verb and path under the configured base URL; path ids are escaped, and an empty or dot-segment id is refused before any request | `clients/whatnot` | covered | `client_test.go::TestEndpoints` [u] asserts verb and escaped path for all thirteen methods under a base URL with a path prefix, plus an id containing `/` and `?`; `TestBadIDsAreRefusedBeforeAnyRequest` [u] asserts the server saw zero calls |
| BR-WN-003 | A non-2xx answer is an `*APIError` carrying the status and a bounded copy of the body, never the token; an undecodable 2xx body is an error, not a zero value | `clients/whatnot` | covered | `client_test.go::TestAPIError` [u] over 401/403/404/409/422/500/503 and an oversized body; `TestUndecodableSuccessBodyIsAnError` [u]; `TestTransportFailureIsWrappedWithoutTheToken` [u] |
| BR-WN-004 | Lists send `limit` only within 1–50, pass the cursor through, send `reverse=false` only when ascending is asked for, and read a null `next_cursor` as the last page | `clients/whatnot` | covered | `client_test.go::TestListParams` [u] asserts the raw query string per case and zero calls for an out-of-range limit; `resources_test.go::TestListProductsDecodesAPage` [u] covers a cursor and a null one |
| BR-WN-005 | A product update sends only the fields that were set, and an empty list (clear) is distinct from an unset one (keep) | `clients/whatnot` | covered | `resources_test.go::TestUpdateProductSendsOnlySetFields` [u] compares the exact JSON body, including nil-vs-empty media and an empty description |
| BR-WN-006 | Inventory writes take 1–10 items, each with a variant id and a 1–255 character idempotency key, checked before any request; a zero quantity is sent, not dropped | `clients/whatnot` | covered | `resources_test.go::TestInventoryItemsAreValidatedBeforeAnyRequest` [u] covers 0 and 11 items, a missing variant id, a missing and a 256-character key, a negative quantity, an out-of-range delta, and the accepted boundary (10 items, 255 characters); `TestSetInventory` [u] asserts `quantity: 0` is on the wire |
| BR-WN-007 | A 207 inventory answer is returned as per-item results, not an error — the caller reads each item's status | `clients/whatnot` | covered | `resources_test.go::TestSetInventory` [u] (a 207 holding one applied and one `variant_not_found` item returns no error) and `TestAdjustInventory` [u] (`already_applied` counts as success, the clamp warning is surfaced) |
| BR-WN-008 | A merchandising call sends only the fields that were set; a shows change takes at most 25 ids and sends an empty list as `[]`, so REPLACE-with-nothing removes the product from every show | `clients/whatnot` | covered | `resources_test.go::TestMerchandiseProduct` [u] compares the exact body per case, asserts the caller's struct is untouched, and refuses 26 show ids with zero calls; `TestCreateProduct`, `TestGetMerchandising` and `TestListProductShows` [u] pin the response decoding, nulls included |
| BR-WN-009 | A variant update takes 1–10 patches, each with an id that appears once, checked before any request; a patch sends only the fields that were set, and an empty SKU or external id is sent as `null`, which is how Whatnot clears them | `clients/whatnot` | covered | `internal/clients/whatnot/variants_test.go::TestVariantPatchesAreValidatedBeforeAnyRequest` [u] covers 0 and 11 patches, a missing id, a repeated id, and the accepted boundary of 10, asserting zero calls on each refusal; `TestUpdateVariantsBody` [u] compares the exact JSON body per case, including `sku: null` and the `allow_partial_updates` flag |
| BR-WN-010 | A 207 variant answer is returned as the updated variants plus per-variant errors, not an error — with partial updates on, the caller reads `Errors` | `clients/whatnot` | covered | `variants_test.go::TestUpdateVariantsResult` [u] (a 207 holding one updated variant and one `variant_not_found` returns no error; a null `errors` reads as none); `TestListVariants` and `TestGetVariant` [u] pin the variant decoding, price and stock included, and an unpriced variant |

### BR-WNP — pushing a listing to Whatnot

Listing an item with the Whatnot selling place ticked creates its product on
Whatnot. The rules are use-case rules, so the unit level (fake gateway, fake
listing repository) is where each is decided; the integration level proves the
real `whatnot_products` repository and the wire shape through the handlers; the
gateway adapter is proven against a local stand-in server. **Nothing here has
run against the live Whatnot API** — there is no sandbox — so what Whatnot
actually accepts (photo links, the dimension profile, how soon a variant
exists) is unproven until the first real push.

| ID | Rule | Enforced in | Status | Proof |
|---|---|---|---|---|
| BR-WNP-001 | An item entering `listed` with the builtin `Whatnot` place among its selling places is pushed: product created (numbered title, description, external id = item id, the constant "Vintage Decor" category, weight, photos cover-first as 24 h links), variant read, price set to the listing price, stock set to 1 | app `whatnot.go`, domain `whatnot.go` | covered | `app/whatnot_test.go::TestListingAnItemOnWhatnotPushesIt` [u]; `routes/whatnot_integration_test.go::TestListingPushesToWhatnotAndRecordsTheOutcome` [i] |
| BR-WNP-002 | An item listed without Whatnot ticked, or on a deployment with no Whatnot gateway, is not pushed and gets no listing row | app `whatnot.go` (`pushOnListing`, `whatnotEnabled`) | covered | `app/whatnot_test.go::TestListingWithoutWhatnotTickedPushesNothing` [u]; `::TestListingWithoutWhatnotConfiguredPushesNothing` [u] |
| BR-WNP-003 | A step Whatnot refuses never fails the listing: the item is listed, the row is `failed` with the reason (trimmed to 1000 characters), and ids from the steps that did succeed are kept | app `whatnot.go`, domain `WhatnotListing.Failed` | covered | `app/whatnot_test.go::TestAWhatnotFailureNeverBlocksTheListing` [u] (each of the four steps); `domain/whatnot_test.go::TestWhatnotListingFailedTrimsTheReason` [u]; `routes/whatnot_integration_test.go` [i] |
| BR-WNP-004 | A retry resumes at the first step that has not succeeded, so a product is created at most once per item; success clears the error and stamps `synced_at` | app `whatnot.go` (`runWhatnotSteps`) | covered | `app/whatnot_test.go::TestAWhatnotFailureNeverBlocksTheListing` [u] (retry half); `routes/whatnot_integration_test.go` [i] (one draft across fail + retry, error cleared in Postgres) |
| BR-WNP-005 | A synced listing is left alone: unlist + relist reuses the product, and re-sending `listed` is not a new listing | app `whatnot.go`, domain `PlanStatusChange` (the listing stamp) | covered | `app/whatnot_test.go::TestRelistingReusesTheWhatnotProduct` [u] |
| BR-WNP-006 | An item without a weight or a list price is not sent: the push fails locally naming what is missing; pounds and ounces add up to one weight in ounces. Dimensions are optional and all-or-nothing — sent only when length, width and height are all present, otherwise the product goes with a weight alone | domain `NewWhatnotDraft` | covered | `domain/whatnot_test.go::TestNewWhatnotDraft` [u]; `::TestNewWhatnotDraftNamesWhatIsMissing` [u]; `::TestNewWhatnotDraftTreatsDimensionsAsOptional` [u]; `app/whatnot_test.go::TestAnItemMissingItsWeightIsListedButNotPushed` [u]; `::TestAnItemWithoutDimensionsIsStillPushed` [u]; `adapters/whatnot/gateway_test.go::TestCreateProductWithoutDimensionsSendsOnlyTheWeight` [u] |
| BR-WNP-007 | The manual push needs a live, listed item offered on Whatnot (409 otherwise, 404 for a missing item) and a configured Whatnot (503 otherwise); it is also the first push for an item that had Whatnot ticked after listing | app `PushItemToWhatnot` | covered | `app/whatnot_test.go::TestManualPushRules` [u]; `::TestListingWithoutWhatnotConfiguredPushesNothing` [u]; `routes/whatnot_integration_test.go` [i] (409 for a draft) |
| BR-WNP-008 | Failing to record a push's outcome is an error to the caller, not a silent loss | app `whatnot.go` | covered | `app/whatnot_test.go::TestFailingToRecordThePushIsAnError` [u] |
| BR-WNP-009 | The gateway sends Whatnot's shapes: weight in ounces, dimensions, when present, in the item's unit (`inch`/`centimeter`), price as a decimal-string USD amount, stock as a one-item set with an idempotency key; an empty product id, an empty variant list, a per-variant error and a non-applied inventory result are each a failure with a readable reason | `adapters/whatnot` | covered | `adapters/whatnot/gateway_test.go` [u], all seven functions |

Also here: the token never reaches the config log line — proven by the existing
`config_test.go::TestSecretsNeverReachTheConfigLog` (`BR-OPS`), which gained a
field rather than a rule. The category (`domain.WhatnotCategoryID`, "Vintage
Decor") and the API base URL (`whatnot.DefaultBaseURL`) are constants, not
configuration.

### BR-FLOW — rules the PWA owns

Moved to [`frontend/public_site/testing/REGISTRY.md`](../../../frontend/public_site/testing/REGISTRY.md)
on 2026-09-16 and renumbered there (`FE-FLOW`, `FE-LIST`, `FE-SALE`,
`FE-INTAKE`, `FE-PHOTO`). The eleven rules this area listed as gaps are now
covered by that suite; the ids are not reused here.

The client still owns the flow and this API still validates only the value, not
the transition — `BR-STATUS-008` is the rule that says so, and it stays here.

---

## What is left

Nothing is a `gap`. Two things are worth naming anyway:

1. **BR-SALE-005 — the known bug is pinned, not fixed.** Creating an item
   directly as `sold` validates the place and then drops it. A product
   decision: store it, or declare create-as-sold unsupported. The test fails
   the day someone changes it, which is when the decision gets recorded.
2. **No browser-level E2E.** The contract file (`BR-API-001`/`002`) and the
   service-worker check (`BR-SEC-009`) closed the two gaps that did not need
   one. What a browser would still add: a real Cloudflare Access expiry
   round-trip, a real iOS HEIC through the canvas pass, and the PWA install
   path. That needs Playwright plus a running stack in CI — a standing cost,
   worth taking on its own merits rather than as a footnote here.

## Known divergences

Documented decisions, not bugs to fix casually. Changing any of these is a
product decision first.

| What | Where | Why it stands |
|---|---|---|
| `StatusState` (update path) finds soft-deleted rows; `LiveStatusState` (delete path) does not | `ports/repositories.go`, ent adapter | The two handlers queried differently before the hexagonal refactor; preserved deliberately. Fake fidelity is locked in by `fakes/fakes_test.go::TestItemRepoSoftDeleteHidesFromReads` |
| The admin list loads photos per item; the catalog batches a page in one query | app `items.go` vs `catalog.go` | The public page can be large; the admin list is owner-only (BR-CAT-010) |
| The admin list reports `image_count` without storage; the public catalog reports `0` | app | Deliberate (BR-CAT-011) |
| Create with `status: sold` validates the place but never stores it | app `items.go` | Carried over from the old handler; likely a bug, left alone (BR-SALE-005) |

## Workflow

The pre-implementation discipline that `test-cases.md` used to carry now lives
here, rule-shaped instead of feature-shaped.

1. **Before implementing a feature**, add or extend the rules it introduces:
   one row per rule, `Status: planned`, with the level each will be proven at.
   A feature that adds no row is either pure plumbing or an unstated rule —
   decide which before writing the code.
2. **Before opening a PR**, audit the diff against those rows: flip `planned` to
   `covered`/`partial`, fill in the `Proof` cell with the real test function
   names, and add anything the plan missed. Scoped to the diff, not a repo sweep.
3. **When a rule changes**, update the row in the same change as the code — the
   registry is only useful while it is true. When a rule disappears, strike the
   row through with a date; never renumber or reuse an ID.
4. **When a test is renamed or deleted**, fix every `Proof` cell that names it.
   `grep -rn "func <Name>(" backend/main-api` is the check.
5. The coverage snapshot table is regenerated by hand when statuses move; it is
   a summary, not a source of truth.

## History

Condensed from `test-cases.md`, which this file replaces. Kept because it
records *when* each rule area got its coverage and why some of it looks the way
it does.

| Date order | Change | What it added |
|---|---|---|
| 1 | Cloudflare Access admin guard (`internal/cfaccess`) | The whole `BR-SEC` area, unit-tested with a local JWKS server and a generated key pair |
| 2 | Object storage boot wiring | Client behaviour covered in the shared `aws_s3` module; main-api's own wiring left uncovered — still true today (BR-OPS-003) |
| 3 | Inventory admin API (Phase 2 of `docs/plans/inventory-system.md`) | Items CRUD, search, mark-sold, places and labels; the first integration suite against local Postgres |
| 4 | Item status flow | `BR-STATUS`, `BR-DEL` and the sold-place rule, proven at the integration level first |
| 5 | Create responses carry a JSON body | Regression fix: bodyless huma responses 204'd and broke every inline "Add place/label" (BR-TAX-006) |
| 6 | Public catalog endpoints | The whole `BR-CAT` area, including the raw-JSON-key assertions that keep private fields off the wire |
| 7 | Ports-and-adapters refactor (`docs/plans/hexagonal-main-api.md`) | Added the unit level the `api` package never had: domain rules became pure functions testable without Postgres or S3. The 21 integration tests were the behaviour oracle and their assertions did not change |
| 12 | Contract and the last edges (2026-09-16) | `BR-API`, a new area: the OpenAPI document is generated and checked in, and the web client tests its own calls against that file, so the two suites can no longer agree only with themselves. `run()` grew a `bootstrap()` seam that made `BR-OPS-006` reachable, and the 500-over-HTTP test found a real leak in `toHTTP` |
| 11 | Edges covered (2026-09-16) | The five remaining `gap` rows and five `partial` ones closed in one pass: `cmd/` got its first tests (config validation, the secrets-in-logs guard, the storage boot guards), `api/register.go` its first (nil application, storage-gated photo routes), and the admin API a contract suite driving the list filters, the name bounds, integer cents, duplicate-name 409s and every create's JSON body through Postgres. `BR-SALE-005`'s divergence is pinned by a test that fails if someone fixes it |
| 10 | Photo upload route covered (2026-09-16) | `BR-PHOTO-014`, the last `gap` in `BR-PHOTO` and the highest-value one in the file: four integration tests on a real `httptest` server through the humago adapter, including a `TMPDIR`-based regression for the `FROM scratch` 422. Two more on the same harness closed `BR-OPS-007`'s 413/503 holes, the last status codes the HTTP layer had never proved it maps |
| 9 | Frontend test suite (2026-09-16) | `BR-FLOW` left this file for `frontend/public_site/testing/REGISTRY.md`; `BR-SEC-008`/`BR-SEC-009` gained their first real proofs there |
| 8 | `service` merged into `app` | Structural only. Backfilled the untested public surface: `New` defaults, `HasImageStore` on a nil application, labels/places CRUD, measurement-unit parsing, `ListItemImages` without storage |
| 13 | Single-photo delete on drafts (2026-10-04) | `BR-PHOTO-017…027`, the feature's whole rule set: the draft-only `CanDeletePhoto` gate (distinct from `CanDelete`), the binding resolution order with its pinned 404s and the check-order pins, object-then-row ordering, the atomic hard-delete-plus-renumber under a per-item lock now shared with the upload path (`AppendForItem`), the under-lock stale-snapshot refusal with its single-retry bound, and idempotent retry. `BR-PHOTO-012` widened to the delete's 503, `BR-PHOTO-007`'s proof extended to the renumber, and `BR-CAT-012` added for the zero-photo listed item's public photo route. Domain, fakes, adapter and HTTP levels all added tests; the fake/real lock gap is closed by a SQL-visible unit test plus a real-Postgres block test |
| 14 | Whatnot Seller API client (2026-11-29) | `BR-WN`, a new area: `internal/clients/whatnot`, a standalone outbound client for products, variants, inventory and merchandising, proven at the unit level against a local `httptest` server. Not wired into the application, so it adds no route, no port and no integration test |
| 15 | Item numbers replace the Whatnot number (2026-11-29) | `whatnot_number` was a hand-kept tracking number with no counterpart in the Whatnot API; the column, its filter, its tri-state and its uniqueness rule are gone. `BR-ITEM-008` now covers the auto-assigned item `number` and the `title` built from it; `BR-ITEM-006`/`007` shrink to `notes`; `BR-CAT-002` makes the number public |
| 16 | Whatnot push on listing (2026-11-29) | `BR-WNP-001…009`, a new area: the `whatnot_products` table, the push `UpdateItem` runs when an item enters listed with Whatnot ticked, the manual push/retry route, and the gateway adapter that finally gives `internal/clients/whatnot` a caller. Proven with fakes and a stand-in server only; the live API is still unobserved |
| 17 | Whatnot dimensions made optional (2026-11-30) | `BR-WNP-006` narrowed: only a weight and a list price are required, and dimensions are sent when all three exist. Prompted by the seller's live Whatnot catalog, where every sampled product carries a weight-only profile |
