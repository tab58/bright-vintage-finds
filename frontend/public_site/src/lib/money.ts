// Money crosses the wire as USD cents (int); the inputs hand over dollar
// strings. Both conversions live here so every form and dialog agrees on what
// an empty box, a stray space or "12.345" means.

// centsToInput renders cents for a text input: "12.50", or "" for nothing
// stored, so an untouched field stays untouched on save.
export function centsToInput(cents?: number | null): string {
  return cents != null ? (cents / 100).toFixed(2) : '';
}

// inputToCents parses a dollar string to whole cents. An empty or unparseable
// box is `undefined` — "leave the stored value alone" — never 0.
export function inputToCents(value: string): number | undefined {
  const trimmed = value.trim();
  if (trimmed === '') return undefined;
  const dollars = parseFloat(trimmed);
  if (!Number.isFinite(dollars)) return undefined;
  return Math.round(dollars * 100);
}

// isPositivePrice gates the two dialogs: a listing or a sale needs a real
// number above zero, not a blank or a minus sign.
export function isPositivePrice(cents?: number): cents is number {
  return cents != null && Number.isFinite(cents) && cents > 0;
}
