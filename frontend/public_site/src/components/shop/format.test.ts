import { describe, expect, it } from 'vitest';
import { formatDimensions, formatPrice } from './format';
import type { PublicItem } from '@/api/public';

const item = (over: Partial<PublicItem> = {}): PublicItem => ({
  id: 'itm_1',
  number: 7,
  title: '7. Brass lamp',
  name: 'Brass lamp',
  measurement_unit: 'inch',
  labels: [],
  image_count: 0,
  ...over,
});

describe('formatPrice', () => {
  it('drops the cents on a whole-dollar amount and keeps them otherwise', () => {
    expect(formatPrice(4500)).toBe('$45');
    expect(formatPrice(4599)).toBe('$45.99');
  });

  it('returns null when no price is public, so the card can say "Ask"', () => {
    expect(formatPrice(undefined)).toBeNull();
  });
});

describe('formatDimensions', () => {
  it('joins whichever of L/W/H are filled in, with the item unit', () => {
    expect(formatDimensions(item({ length: 12, width: 8, height: 3 }))).toBe(
      '12 × 8 × 3 in',
    );
    expect(
      formatDimensions(item({ measurement_unit: 'cm', length: 30, height: 9 })),
    ).toBe('30 × 9 cm');
  });

  it('appends the free-text measurements to the columns', () => {
    expect(
      formatDimensions(item({ length: 12, extra_measurements: 'rim 5in' })),
    ).toBe('12 in · rim 5in');
  });

  it('falls back to the free text when no column is filled', () => {
    expect(formatDimensions(item({ extra_measurements: 'waist 28' }))).toBe(
      'waist 28',
    );
    expect(formatDimensions(item())).toBeNull();
  });
});
