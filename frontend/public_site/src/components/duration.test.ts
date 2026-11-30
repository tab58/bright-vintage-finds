import { afterEach, describe, expect, it, vi } from 'vitest';
import { shortDuration } from './duration';

afterEach(() => vi.useRealTimers());

describe('shortDuration', () => {
  it('counts minutes under an hour, hours under a day, then days', () => {
    const from = '2026-03-01T00:00:00Z';
    expect(shortDuration(from, '2026-03-01T00:42:00Z')).toBe('42m');
    expect(shortDuration(from, '2026-03-01T08:30:00Z')).toBe('8h');
    expect(shortDuration(from, '2026-03-22T00:00:00Z')).toBe('21d');
    expect(shortDuration(from, '2026-07-13T00:00:00Z')).toBe('134d');
  });

  it('measures against now when no end is given', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-03-13T00:00:00Z'));
    expect(shortDuration('2026-03-01T00:00:00Z')).toBe('12d');
  });

  it('clamps a future start to 0m rather than showing a negative age', () => {
    expect(shortDuration('2026-03-02T00:00:00Z', '2026-03-01T00:00:00Z')).toBe(
      '0m',
    );
  });
});
