-- Modify "items" table. Atlas generated a bare ADD COLUMN ... NOT NULL, which
-- cannot run on a table that already has rows, so the column is added
-- nullable, backfilled, then tightened. The end state is what Atlas diffed.
ALTER TABLE "public"."items" DROP COLUMN "whatnot_number", ADD COLUMN "number" bigint NULL;
-- Number existing items 1..N in creation order (KSUID ids sort by creation).
UPDATE "public"."items" SET "number" = "numbered"."n" FROM (SELECT "id", row_number() OVER (ORDER BY "id") AS "n" FROM "public"."items") AS "numbered" WHERE "items"."id" = "numbered"."id";
ALTER TABLE "public"."items" ALTER COLUMN "number" SET NOT NULL;
-- Create index "items_number_key" to table: "items"
CREATE UNIQUE INDEX "items_number_key" ON "public"."items" ("number");
