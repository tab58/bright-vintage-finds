import { describe, expect, it } from 'vitest';
import { GROUPS, itemSubtitle, rowMeta, rowsForGroup } from './display';
import { makeItem } from '@/test/fixtures';

describe('GROUPS', () => {
  it('lists the statuses in flow order, with the finished ones collapsed', () => {
    expect(GROUPS.map((g) => g.value)).toEqual([
      'draft',
      'listed',
      'sold',
      'archived',
    ]);
    expect(GROUPS.filter((g) => g.openByDefault).map((g) => g.value)).toEqual([
      'draft',
      'listed',
    ]);
  });
});

describe('rowsForGroup', () => {
  it('keeps one status and orders it newest first', () => {
    const items = [
      makeItem({ id: 'a', created_at: '2026-03-01T00:00:00Z' }),
      makeItem({ id: 'b', created_at: '2026-03-03T00:00:00Z' }),
      makeItem({ id: 'c', created_at: '2026-03-02T00:00:00Z' }),
      makeItem({ id: 'd', status: 'sold', created_at: '2026-03-09T00:00:00Z' }),
    ];
    expect(rowsForGroup(items, 'draft').map((i) => i.id)).toEqual([
      'b',
      'c',
      'a',
    ]);
    expect(rowsForGroup(items, 'sold').map((i) => i.id)).toEqual(['d']);
    expect(rowsForGroup(items, 'archived')).toEqual([]);
  });

  it('does not reorder the caller’s array', () => {
    const items = [
      makeItem({ id: 'a', created_at: '2026-03-01T00:00:00Z' }),
      makeItem({ id: 'b', created_at: '2026-03-03T00:00:00Z' }),
    ];
    rowsForGroup(items, 'draft');
    expect(items.map((i) => i.id)).toEqual(['a', 'b']);
  });
});

describe('rowMeta', () => {
  it('shows how long an active item has been out', () => {
    expect(
      rowMeta(
        makeItem({ status: 'listed', listed_at: '2026-03-01T00:00:00Z' }),
      )[0],
    ).toMatch(/^\d+[mhd]$/);
  });

  it('measures a sale from the first listing, not the latest one', () => {
    const item = makeItem({
      status: 'sold',
      first_listed_at: '2026-03-01T00:00:00Z',
      listed_at: '2026-03-20T00:00:00Z',
      sold_at: '2026-03-22T00:00:00Z',
      sold_price_cents: 4500,
    });
    expect(rowMeta(item)).toEqual(['sold in 21d', '$45.00']);
  });

  it('adds the Whatnot number whenever there is one', () => {
    expect(rowMeta(makeItem({ whatnot_number: '214' }))).toEqual(['WN 214']);
  });

  it('says nothing about a plain draft', () => {
    expect(rowMeta(makeItem())).toEqual([]);
  });
});

describe('itemSubtitle', () => {
  it('reads "Listed Nd ago" for an active item', () => {
    expect(
      itemSubtitle(
        makeItem({ status: 'listed', listed_at: '2026-03-01T00:00:00Z' }),
      ),
    ).toMatch(/^Listed \d+[mhd] ago$/);
  });

  it('reads the sale date and how long it took', () => {
    expect(
      itemSubtitle(
        makeItem({
          status: 'sold',
          first_listed_at: '2026-02-11T00:00:00Z',
          sold_at: '2026-03-04T00:00:00Z',
        }),
      ),
    ).toBe('Sold 2026-03-04 · 21d to sell');
  });

  it('drops the duration for a sale that was never listed', () => {
    expect(
      itemSubtitle(
        makeItem({ status: 'sold', sold_at: '2026-03-04T00:00:00Z' }),
      ),
    ).toBe('Sold 2026-03-04');
  });

  it('falls back to the Whatnot number, then to saying there is none', () => {
    expect(itemSubtitle(makeItem({ whatnot_number: '214' }))).toBe('WN 214');
    expect(itemSubtitle(makeItem())).toBe('No Whatnot number');
  });
});
