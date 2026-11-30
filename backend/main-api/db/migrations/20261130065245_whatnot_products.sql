-- Create "whatnot_products" table
CREATE TABLE "public"."whatnot_products" (
  "id" character varying NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "version" bigint NOT NULL DEFAULT 1,
  "status" character varying NOT NULL DEFAULT 'pending',
  "product_id" character varying NULL,
  "variant_id" character varying NULL,
  "product_url" character varying NULL,
  "category_id" character varying NOT NULL,
  "pushed_title" character varying NULL,
  "pushed_price_cents" bigint NULL,
  "last_error" text NULL,
  "synced_at" timestamptz NULL,
  "product_json" jsonb NULL,
  "variant_json" jsonb NULL,
  "item_whatnot_product" character varying NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "whatnot_products_items_whatnot_product" FOREIGN KEY ("item_whatnot_product") REFERENCES "public"."items" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Create index "whatnot_products_item_whatnot_product_key" to table: "whatnot_products"
CREATE UNIQUE INDEX "whatnot_products_item_whatnot_product_key" ON "public"."whatnot_products" ("item_whatnot_product");
-- Create index "whatnot_products_product_id_key" to table: "whatnot_products"
CREATE UNIQUE INDEX "whatnot_products_product_id_key" ON "public"."whatnot_products" ("product_id");
