import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  ApiError,
  createLabel,
  createSellingPlace,
  deleteItem,
  deleteItemImage,
  getItem,
  listItems,
  listSellingPlaces,
  markItemSold,
  request,
  unwrap,
  updateItem,
  uploadImage,
} from './client';
import { makeItem } from '@/test/fixtures';

// A Response stand-in: jsdom has no fetch, and `type: 'opaqueredirect'` cannot
// be produced by the real constructor.
function reply(
  over: Partial<{
    ok: boolean;
    status: number;
    statusText: string;
    type: string;
    json: () => Promise<unknown>;
  }> = {},
) {
  return {
    ok: true,
    status: 200,
    statusText: 'OK',
    type: 'basic',
    json: async () => ({}),
    ...over,
  } as Response;
}

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  fetchMock = vi.fn().mockResolvedValue(reply());
  vi.stubGlobal('fetch', fetchMock);
});

describe('request', () => {
  it('asks for the redirect instead of following it, so an Access 302 is visible', async () => {
    await request('/admin/items');
    expect(fetchMock.mock.calls[0][1]).toMatchObject({ redirect: 'manual' });
  });

  it('sets a JSON content type for a JSON body and none for a multipart one', async () => {
    await request('/admin/items', { method: 'POST', body: '{"a":1}' });
    expect(fetchMock.mock.calls[0][1].headers).toEqual({
      'Content-Type': 'application/json',
    });

    await request('/admin/items/x/images', {
      method: 'POST',
      body: new FormData(),
    });
    expect(fetchMock.mock.calls[1][1].headers).toBeUndefined();
  });

  it('reloads once per tab session on an Access redirect, then surfaces the error instead of bouncing', async () => {
    const reload = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...window.location, reload },
    });
    fetchMock.mockResolvedValue(reply({ type: 'opaqueredirect' }));

    await expect(request('/admin/items')).rejects.toThrow(/Session expired/);
    expect(reload).toHaveBeenCalledTimes(1);

    await expect(request('/admin/items')).rejects.toThrow(/Session expired/);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('clears the re-auth flag once a request reaches the origin again', async () => {
    sessionStorage.setItem('access-reauth', '1');
    await request('/admin/items');
    expect(sessionStorage.getItem('access-reauth')).toBeNull();
  });

  it('raises the API’s own error detail, falling back to the status text', async () => {
    fetchMock.mockResolvedValue(
      reply({
        ok: false,
        status: 409,
        json: async () => ({ detail: 'sold items are a record of the sale' }),
      }),
    );
    const err = await request('/admin/items/x').catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.message).toBe('409: sold items are a record of the sale');
    expect(apiErr.status).toBe(409);
    expect(apiErr.detail).toBe('sold items are a record of the sale');

    fetchMock.mockResolvedValue(
      reply({
        ok: false,
        status: 502,
        statusText: 'Bad Gateway',
        json: async () => {
          throw new Error('not JSON');
        },
      }),
    );
    await expect(request('/admin/items/x')).rejects.toThrow('502: Bad Gateway');
  });

  it('returns nothing for a 204 instead of trying to parse a body', async () => {
    const json = vi.fn();
    fetchMock.mockResolvedValue(reply({ status: 204, json }));
    await expect(request('/admin/items/x')).resolves.toBeUndefined();
    expect(json).not.toHaveBeenCalled();
  });
});

describe('unwrap', () => {
  it('accepts both the bare payload and a { body } envelope', () => {
    expect(unwrap({ body: [1, 2] })).toEqual([1, 2]);
    expect(unwrap([1, 2])).toEqual([1, 2]);
  });
});

describe('admin endpoints', () => {
  it('drops empty filters from the item query', async () => {
    fetchMock.mockResolvedValue(reply({ json: async () => ({ body: [] }) }));
    await listItems({ query: 'bowl', place_id: '', status: 'listed' });
    expect(fetchMock.mock.calls[0][0]).toBe(
      '/admin/items?query=bowl&status=listed',
    );
  });

  it('asks for the bare path when no filter is set', async () => {
    fetchMock.mockResolvedValue(reply({ json: async () => ({ body: [] }) }));
    await listItems();
    expect(fetchMock.mock.calls[0][0]).toBe('/admin/items');
  });

  it('unwraps the { body } envelope the API answers reads with', async () => {
    fetchMock.mockResolvedValue(
      reply({ json: async () => ({ body: [{ id: 'pl_1' }] }) }),
    );
    await expect(listSellingPlaces()).resolves.toEqual([{ id: 'pl_1' }]);

    const item = makeItem({ id: 'itm_7' });
    fetchMock.mockResolvedValue(reply({ json: async () => ({ body: item }) }));
    await expect(getItem('itm_7')).resolves.toEqual(item);
  });

  it('sends each write to its own verb and path', async () => {
    fetchMock.mockResolvedValue(reply({ json: async () => makeItem() }));
    await updateItem('itm_1', { name: 'x', status: 'listed' });
    await markItemSold('itm_1', {
      sold_at: '2026-03-04T00:00:00.000Z',
      sold_price_cents: 4500,
      sold_place_id: 'pl_1',
    });
    await deleteItem('itm_1');
    await createSellingPlace('Flea market');
    await createLabel('Glassware');

    const calls = fetchMock.mock.calls.map(([path, init]) => [
      init.method ?? 'GET',
      path,
    ]);
    expect(calls).toEqual([
      ['PATCH', '/admin/items/itm_1'],
      ['POST', '/admin/items/itm_1/sold'],
      ['DELETE', '/admin/items/itm_1'],
      ['POST', '/admin/selling-places'],
      ['POST', '/admin/labels'],
    ]);
  });

  it('uploads one photo as multipart under the field name the API reads', async () => {
    fetchMock.mockResolvedValue(reply({ json: async () => ({ body: {} }) }));
    const file = new File(['x'], 'bowl.jpg', { type: 'image/jpeg' });
    await uploadImage('itm_1', file);
    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe('/admin/items/itm_1/images');
    expect(init.body).toBeInstanceOf(FormData);
    expect((init.body as FormData).get('file')).toBe(file);
  });

  it('deletes one photo with DELETE and returns nothing for the 204', async () => {
    const json = vi.fn();
    fetchMock.mockResolvedValue(reply({ status: 204, json }));
    await expect(deleteItemImage('itm_1', 'img_2')).resolves.toBeUndefined();
    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe('/admin/items/itm_1/images/img_2');
    expect(init.method).toBe('DELETE');
    expect(json).not.toHaveBeenCalled();
  });

  it('propagates the photo delete’s detail and status for the caller to branch on', async () => {
    for (const [status, detail] of [
      [404, 'photo not found'],
      [404, 'item not found'],
      [409, 'photos can only be deleted while the item is a draft'],
      [409, "the item's photos changed; try again"],
    ] as [number, string][]) {
      fetchMock.mockResolvedValue(
        reply({ ok: false, status, json: async () => ({ detail }) }),
      );
      const err = await deleteItemImage('itm_1', 'img_2').catch((e) => e);
      expect(err).toBeInstanceOf(ApiError);
      expect((err as ApiError).status).toBe(status);
      expect((err as ApiError).detail).toBe(detail);
    }
  });
});

describe('the API base', () => {
  it('is same-origin unless /env.js names a different backend', async () => {
    vi.resetModules();
    (window as unknown as { BACKEND_API?: string }).BACKEND_API =
      'https://api.example.test';
    const fresh = await import('./client');
    await fresh.request('/admin/items');
    expect(fetchMock.mock.calls[0][0]).toBe(
      'https://api.example.test/admin/items',
    );
    delete (window as unknown as { BACKEND_API?: string }).BACKEND_API;
  });
});
