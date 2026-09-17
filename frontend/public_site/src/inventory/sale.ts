// Recording a sale: the defaults the dialog opens with, and the payload it
// sends. A sale always names a place, so resolving "Custom…" into a real
// selling place happens before the sale is recorded, not after.
import { centsToInput, inputToCents, isPositivePrice } from '@/lib/money';
import type { MarkSoldBody, SellingPlace } from '@/api/client';

// Sentinel for the "Custom…" option: picking it reveals a name field.
export const CUSTOM_PLACE = '__custom__';

export type SaleDraft = { price: string; date: string; placeId: string };

// Most items sell at ask on the day they sell, at the place they were listed:
// every default is the likeliest answer, so confirming is usually one tap.
export function saleDefaults(
  defaultPlaceId: string,
  defaultPriceCents?: number,
  today: Date = new Date(),
): SaleDraft {
  return {
    price: centsToInput(defaultPriceCents),
    date: today.toISOString().slice(0, 10),
    placeId: defaultPlaceId,
  };
}

// Confirm stays disabled until a sale can actually be recorded: a price, and
// either a chosen place or a name for the custom one.
export function isSaleReady(draft: SaleDraft, customName: string): boolean {
  const priced = isPositivePrice(inputToCents(draft.price));
  return draft.placeId === CUSTOM_PLACE
    ? priced && customName.trim() !== ''
    : priced && draft.placeId !== '';
}

// Re-use a place that already exists under that name rather than tripping the
// unique-name constraint with a near-duplicate.
export async function resolvePlaceId(
  draft: SaleDraft,
  customName: string,
  places: SellingPlace[],
  create: (name: string) => Promise<SellingPlace>,
): Promise<string> {
  if (draft.placeId !== CUSTOM_PLACE) return draft.placeId;
  const name = customName.trim();
  const existing = places.find(
    (p) => p.name.toLowerCase() === name.toLowerCase(),
  );
  if (existing) return existing.id;
  return (await create(name)).id;
}

// The four things a sale always writes, from the dialog's strings.
export function toSaleBody(draft: SaleDraft, placeId: string): MarkSoldBody {
  return {
    sold_at: new Date(draft.date).toISOString(),
    sold_price_cents: inputToCents(draft.price) ?? 0,
    sold_place_id: placeId,
  };
}
