import { describe, expect, it } from 'vitest';
import { centsToInput, inputToCents, isPositivePrice } from './money';

describe('centsToInput', () => {
  it('renders cents as a two-decimal dollar string', () => {
    expect(centsToInput(1250)).toBe('12.50');
    expect(centsToInput(0)).toBe('0.00');
    expect(centsToInput(199999)).toBe('1999.99');
  });

  it('renders nothing stored as an empty box', () => {
    expect(centsToInput(undefined)).toBe('');
    expect(centsToInput(null)).toBe('');
  });
});

describe('inputToCents', () => {
  it('parses dollars into whole cents', () => {
    expect(inputToCents('12.50')).toBe(1250);
    expect(inputToCents('7')).toBe(700);
    expect(inputToCents(' 3.05 ')).toBe(305);
  });

  it('rounds to the nearest cent rather than truncating', () => {
    expect(inputToCents('12.345')).toBe(1235);
    expect(inputToCents('0.005')).toBe(1);
  });

  it('reads an empty or unparseable box as "leave it alone", never as zero', () => {
    expect(inputToCents('')).toBeUndefined();
    expect(inputToCents('   ')).toBeUndefined();
    expect(inputToCents('abc')).toBeUndefined();
  });
});

describe('isPositivePrice', () => {
  it('accepts only a real amount above zero', () => {
    expect(isPositivePrice(1)).toBe(true);
    expect(isPositivePrice(0)).toBe(false);
    expect(isPositivePrice(-500)).toBe(false);
    expect(isPositivePrice(undefined)).toBe(false);
    expect(isPositivePrice(NaN)).toBe(false);
  });
});
