import { describe, expect, it, vi } from 'vitest';
import {
  CUSTOM_PLACE,
  isSaleReady,
  resolvePlaceId,
  saleDefaults,
  toSaleBody,
} from './sale';
import { makePlace } from '@/test/fixtures';

describe('saleDefaults', () => {
  it('defaults to the listing price, today, and the item’s first place', () => {
    expect(
      saleDefaults('pl_1', 4500, new Date('2026-03-04T18:00:00Z')),
    ).toEqual({ price: '45.00', date: '2026-03-04', placeId: 'pl_1' });
  });

  it('leaves the price blank when the item was never priced', () => {
    expect(saleDefaults('pl_1', undefined).price).toBe('');
  });
});

describe('isSaleReady', () => {
  const draft = { price: '45.00', date: '2026-03-04', placeId: 'pl_1' };

  it('needs a price above zero and a place', () => {
    expect(isSaleReady(draft, '')).toBe(true);
    expect(isSaleReady({ ...draft, price: '' }, '')).toBe(false);
    expect(isSaleReady({ ...draft, price: '0' }, '')).toBe(false);
    expect(isSaleReady({ ...draft, placeId: '' }, '')).toBe(false);
  });

  it('needs a name instead of a place id when "Custom…" is picked', () => {
    const custom = { ...draft, placeId: CUSTOM_PLACE };
    expect(isSaleReady(custom, '')).toBe(false);
    expect(isSaleReady(custom, '   ')).toBe(false);
    expect(isSaleReady(custom, 'Flea market')).toBe(true);
  });
});

describe('resolvePlaceId', () => {
  const draft = { price: '45.00', date: '2026-03-04', placeId: 'pl_1' };

  it('passes a chosen place through without creating anything', async () => {
    const create = vi.fn();
    expect(await resolvePlaceId(draft, '', [], create)).toBe('pl_1');
    expect(create).not.toHaveBeenCalled();
  });

  it('creates a real selling place for a custom name, so the sale keeps a valid reference', async () => {
    const create = vi.fn().mockResolvedValue(makePlace({ id: 'pl_9' }));
    const id = await resolvePlaceId(
      { ...draft, placeId: CUSTOM_PLACE },
      '  Flea market ',
      [],
      create,
    );
    expect(create).toHaveBeenCalledWith('Flea market');
    expect(id).toBe('pl_9');
  });

  it('re-uses an existing place with that name, case-insensitively, rather than tripping the unique constraint', async () => {
    const create = vi.fn();
    const places = [makePlace({ id: 'pl_3', name: 'Local Store' })];
    const id = await resolvePlaceId(
      { ...draft, placeId: CUSTOM_PLACE },
      'local store',
      places,
      create,
    );
    expect(id).toBe('pl_3');
    expect(create).not.toHaveBeenCalled();
  });
});

describe('toSaleBody', () => {
  it('writes date, price and place together, in cents and ISO', () => {
    expect(
      toSaleBody({ price: '45.50', date: '2026-03-04', placeId: 'x' }, 'pl_2'),
    ).toEqual({
      sold_at: '2026-03-04T00:00:00.000Z',
      sold_price_cents: 4550,
      sold_place_id: 'pl_2',
    });
  });
});
