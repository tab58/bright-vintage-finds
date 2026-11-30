import { describe, expect, it } from 'vitest';
// The API's own OpenAPI document, generated and checked in by
// `backend/main-api/api/openapi_test.go`. Reading it here is what stops the two
// suites from agreeing only with themselves: every other test in this project
// mocks this client, so a shape the API changes would otherwise break the app
// without breaking a test.
import spec from '../../../../backend/main-api/testing/openapi.json';

type Schema = {
  $ref?: string;
  type?: string;
  properties?: Record<string, Schema>;
  required?: string[];
  items?: Schema;
  nullable?: boolean;
};

const doc = spec as unknown as {
  paths: Record<string, Record<string, unknown>>;
  components: { schemas: Record<string, Schema> };
};

// resolve follows a $ref into components/schemas.
function resolve(schema: Schema | undefined): Schema {
  if (!schema) return {};
  if (!schema.$ref) return schema;
  const name = schema.$ref.replace('#/components/schemas/', '');
  const target = doc.components.schemas[name];
  expect(target, `${schema.$ref} is not in the document`).toBeDefined();
  return target;
}

function responseBody(path: string, method: string): Schema {
  const op = doc.paths[path]?.[method] as
    | {
        responses?: Record<
          string,
          { content?: Record<string, { schema?: Schema }> }
        >;
      }
    | undefined;
  expect(op, `${method.toUpperCase()} ${path} is not in the API`).toBeDefined();
  return resolve(op!.responses?.['200']?.content?.['application/json']?.schema);
}

function props(schema: Schema): Record<string, Schema> {
  return schema.properties ?? {};
}

// Every route this client calls, as (path template, method). A rename on the
// API side fails here rather than at runtime in the PWA.
const CALLS: [string, string][] = [
  ['/admin/items', 'get'],
  ['/admin/items', 'post'],
  ['/admin/items/{id}', 'get'],
  ['/admin/items/{id}', 'patch'],
  ['/admin/items/{id}', 'delete'],
  ['/admin/items/{id}/sold', 'post'],
  ['/admin/items/{id}/whatnot/push', 'post'],
  ['/admin/items/{id}/images', 'get'],
  ['/admin/items/{id}/images', 'post'],
  ['/admin/items/{id}/images/{image_id}', 'delete'],
  ['/admin/selling-places', 'get'],
  ['/admin/selling-places', 'post'],
  ['/admin/selling-places/{id}', 'delete'],
  ['/admin/labels', 'get'],
  ['/admin/labels', 'post'],
  ['/admin/labels/{id}', 'delete'],
  ['/public/items', 'get'],
  ['/public/filters', 'get'],
  ['/public/items/{id}/images', 'get'],
];

describe('the routes this client calls', () => {
  it.each(CALLS)('%s %s exists in the API', (path, method) => {
    expect(doc.paths[path], `${path} is not in the API`).toBeDefined();
    expect(
      doc.paths[path][method],
      `${method.toUpperCase()} ${path} is not in the API`,
    ).toBeDefined();
  });
});

describe('the fields this client reads', () => {
  // Field names the admin pages index into an item by.
  const ITEM_FIELDS = [
    'id',
    'name',
    'status',
    'measurement_unit',
    'selling_places',
    'selling_place_ids',
    'labels',
    'label_ids',
    'image_count',
    'created_at',
    'listed_at',
    'first_listed_at',
    'listing_price_cents',
    'acquisition_cost_cents',
    'sold_price_cents',
    'sold_at',
    'sold_place',
    'sold_place_id',
    'number',
    'title',
    'whatnot',
    'notes',
    'cover_image_url',
  ];

  it('an admin item carries every field the inventory pages read', () => {
    const item = props(responseBody('/admin/items/{id}', 'get'));
    for (const field of ITEM_FIELDS) {
      expect(item[field], `ItemOutput has no ${field}`).toBeDefined();
    }
  });

  it('a public item carries what the shop front renders — and nothing private', () => {
    const page = responseBody('/public/items', 'get');
    const items = resolve(props(page).items);
    const item = props(items.items ? resolve(items.items) : items);

    for (const field of [
      'id',
      'number',
      'title',
      'name',
      'description',
      'category',
      'condition',
      'listing_price_cents',
      'labels',
      'image_count',
      'cover_image_url',
      'measurement_unit',
    ]) {
      expect(item[field], `PublicItemOutput has no ${field}`).toBeDefined();
    }

    // The allow-list, from the other side: these must never appear publicly.
    for (const secret of [
      'acquisition_cost_cents',
      'purchased_at',
      'notes',
      'selling_places',
      'selling_place_ids',
      'sold_price_cents',
      'sold_at',
      'sold_place',
      'status',
      'upload_key',
      'upload_bucket',
    ]) {
      expect(
        item[secret],
        `PublicItemOutput exposes ${secret}`,
      ).toBeUndefined();
    }
  });

  it('a public photo carries a URL and no storage keys', () => {
    const images = responseBody('/public/items/{id}/images', 'get');
    const image = props(resolve(images.items ?? images));
    expect(image.url).toBeDefined();
    expect(image.display_order).toBeDefined();
    expect(image.upload_key).toBeUndefined();
    expect(image.upload_bucket).toBeUndefined();
  });

  it('the catalog page carries the cursor the Show more button pages with', () => {
    const page = props(responseBody('/public/items', 'get'));
    expect(page.items).toBeDefined();
    expect(page.next_cursor).toBeDefined();
  });

  it('a selling place and a label carry the id and name the pickers render', () => {
    for (const path of ['/admin/selling-places', '/admin/labels']) {
      const body = responseBody(path, 'get');
      const row = props(resolve(body.items ?? body));
      expect(row.id, `${path} rows have no id`).toBeDefined();
      expect(row.name, `${path} rows have no name`).toBeDefined();
    }
  });

  it('an item image carries the presigned URL the photo strip shows', () => {
    const body = responseBody('/admin/items/{id}/images', 'get');
    const image = props(resolve(body.items ?? body));
    expect(image.url).toBeDefined();
    expect(image.display_order).toBeDefined();
  });
});

describe('the fields this client sends', () => {
  function requestBody(path: string, method: string): Schema {
    const op = doc.paths[path]?.[method] as
      | { requestBody?: { content?: Record<string, { schema?: Schema }> } }
      | undefined;
    return resolve(op?.requestBody?.content?.['application/json']?.schema);
  }

  it('the item body accepts everything the form builds', () => {
    const body = props(requestBody('/admin/items', 'post'));
    for (const field of [
      'name',
      'acquisition_cost_cents',
      'listing_price_cents',
      'purchased_at',
      'length',
      'width',
      'height',
      'measurement_unit',
      'extra_measurements',
      'weight_lbs',
      'weight_oz',
      'notes',
      'selling_place_ids',
      'label_ids',
      'status',
    ]) {
      expect(body[field], `ItemBody has no ${field}`).toBeDefined();
    }
  });

  it('mark-sold takes the three things a sale always writes', () => {
    const body = props(requestBody('/admin/items/{id}/sold', 'post'));
    expect(body.sold_at).toBeDefined();
    expect(body.sold_price_cents).toBeDefined();
    expect(body.sold_place_id).toBeDefined();
  });

  it('the admin list takes every filter the inventory page sends', () => {
    const op = doc.paths['/admin/items']['get'] as {
      parameters?: { name: string; in: string }[];
    };
    const names = (op.parameters ?? []).map((p) => p.name);
    for (const filter of [
      'query',
      'place_id',
      'label_id',
      'number',
      'status',
    ]) {
      expect(names, `GET /admin/items has no ${filter} parameter`).toContain(
        filter,
      );
    }
  });

  it('the catalog takes the query, filters and cursor the grid sends', () => {
    const op = doc.paths['/public/items']['get'] as {
      parameters?: { name: string }[];
    };
    const names = (op.parameters ?? []).map((p) => p.name);
    for (const param of ['query', 'category', 'label', 'cursor', 'limit']) {
      expect(names, `GET /public/items has no ${param} parameter`).toContain(
        param,
      );
    }
  });

  it('a photo upload is multipart under the field name the client posts', () => {
    const op = doc.paths['/admin/items/{id}/images']['post'] as {
      requestBody?: { content?: Record<string, { schema?: Schema }> };
    };
    const multipart = op.requestBody?.content?.['multipart/form-data'];
    expect(multipart, 'the upload is not multipart').toBeDefined();
    expect(props(multipart!.schema ?? {}).file, 'no `file` part').toBeDefined();
  });
});
