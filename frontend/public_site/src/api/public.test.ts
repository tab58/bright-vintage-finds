import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  getPublicFilters,
  listPublicItemImages,
  listPublicItems,
} from './public';

let fetchMock: ReturnType<typeof vi.fn>;

function reply(body: unknown) {
  return { ok: true, status: 200, type: 'basic', json: async () => body };
}

beforeEach(() => {
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
});

describe('listPublicItems', () => {
  it('sends only the filters that are set, plus the page size', async () => {
    fetchMock.mockResolvedValue(reply({ items: [] }));
    await listPublicItems({
      query: 'lamp',
      category: '',
      label: 'Glassware',
      limit: 24,
    });
    expect(fetchMock.mock.calls[0][0]).toBe(
      '/public/items?query=lamp&label=Glassware&limit=24',
    );
  });

  it('asks for the first page with no cursor, and walks it with one', async () => {
    fetchMock.mockResolvedValue(reply({ items: [], next_cursor: 'c2' }));
    const first = await listPublicItems();
    expect(fetchMock.mock.calls[0][0]).toBe('/public/items');
    expect(first.next_cursor).toBe('c2');

    await listPublicItems({ cursor: 'c2' });
    expect(fetchMock.mock.calls[1][0]).toBe('/public/items?cursor=c2');
  });

  it('reads a cursorless page as the last one', async () => {
    fetchMock.mockResolvedValue(reply({ items: [{ id: 'a' }] }));
    await expect(listPublicItems()).resolves.toEqual({
      items: [{ id: 'a' }],
      next_cursor: undefined,
    });
  });

  it('never hands the grid a null items list', async () => {
    fetchMock.mockResolvedValue(reply({ items: null }));
    await expect(listPublicItems()).resolves.toMatchObject({ items: [] });
  });
});

describe('getPublicFilters', () => {
  it('returns the facets, defaulting a missing list to empty so no dropdown breaks', async () => {
    fetchMock.mockResolvedValue(reply({ categories: ['Lighting'] }));
    await expect(getPublicFilters()).resolves.toEqual({
      categories: ['Lighting'],
      labels: [],
    });
    expect(fetchMock.mock.calls[0][0]).toBe('/public/filters');
  });
});

describe('listPublicItemImages', () => {
  it('reads the photo set, and an empty answer as no photos', async () => {
    fetchMock.mockResolvedValue(reply({ body: [{ id: 'img_1' }] }));
    await expect(listPublicItemImages('itm_1')).resolves.toEqual([
      { id: 'img_1' },
    ]);
    expect(fetchMock.mock.calls[0][0]).toBe('/public/items/itm_1/images');

    fetchMock.mockResolvedValue(reply(null));
    await expect(listPublicItemImages('itm_1')).resolves.toEqual([]);
  });
});
