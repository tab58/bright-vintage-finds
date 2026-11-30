// Which moves the PWA offers, and what stays editable. The API validates the
// status value and the bookkeeping; the flow is the client's, so these
// predicates are the flow. Shared by the item page and the list's action sheet
// so the two can never disagree about what a status allows.
import type { Item, ItemStatus } from '@/api/client';

export const STATUS_LABEL: Record<ItemStatus, string> = {
  draft: 'Draft',
  listed: 'Active',
  sold: 'Sold',
  archived: 'Archived',
};

// Sold and archived items are records, not forms.
export function isReadOnly(item: Pick<Item, 'status'>): boolean {
  return item.status === 'sold' || item.status === 'archived';
}

// Photos stay editable while the item is still a draft; once listed it is out
// in the world and the pictures are part of the listing.
export function canAddPhotos(item: Pick<Item, 'status'>): boolean {
  return item.status === 'draft';
}

// A single photo may be deleted while the item is still a draft — the same gate
// as adding one. Deliberately NOT canDelete: that additionally requires the item
// never to have been listed, while an ever-listed draft still allows a photo
// delete (S-8). The API enforces this gate server-side too.
export function canDeletePhoto(item: Pick<Item, 'status'>): boolean {
  return item.status === 'draft';
}

// Deletable: a draft that never went out, or anything already archived —
// archiving is the deliberate step before disposal. The API enforces it too.
export function canDelete(item: Pick<Item, 'status' | 'first_listed_at'>) {
  return (
    item.status === 'archived' ||
    (item.status === 'draft' && !item.first_listed_at)
  );
}

// Listing puts the item on the shop front, so it needs somewhere to be sold
// first. Takes either the ticked set or the item's stored ids.
export function canList(
  places: { size: number } | { length: number },
): boolean {
  return ('size' in places ? places.size : places.length) > 0;
}

// The builtin selling place that sends a listing to Whatnot.
export const WHATNOT_PLACE = 'Whatnot';

// Whatnot refuses a product without a package size and weight, so an item
// headed there cannot be listed until it has them. Returns what is still
// missing, in the order the form shows it; empty when the item is ready or is
// not offered on Whatnot at all. The API checks the same things and records a
// failed push if this is bypassed.
export function missingForWhatnot(
  item: Pick<Item, 'length' | 'width' | 'height' | 'weight_lbs' | 'weight_oz'>,
  placeNames: string[],
): string[] {
  if (!placeNames.includes(WHATNOT_PLACE)) return [];
  const missing: string[] = [];
  if (!item.length) missing.push('length');
  if (!item.width) missing.push('width');
  if (!item.height) missing.push('height');
  if (!item.weight_lbs && !item.weight_oz) missing.push('weight');
  return missing;
}

// A listed item offered on Whatnot whose push has not gone through — never
// tried, still pending, or failed — can be pushed by hand.
export function canPushToWhatnot(
  item: Pick<Item, 'status' | 'selling_places' | 'whatnot'>,
): boolean {
  return (
    item.status === 'listed' &&
    item.selling_places.includes(WHATNOT_PLACE) &&
    item.whatnot?.status !== 'synced'
  );
}

export type Move = { to: ItemStatus; label: string };

// The moves each status allows. Selling needs a place and a price, so it lives
// on the item page rather than in the action sheet. Deleting is handled
// separately: it is not a status change.
export const MOVES: Record<ItemStatus, Move[]> = {
  draft: [
    { to: 'listed', label: 'List it' },
    { to: 'archived', label: 'Archive' },
  ],
  listed: [
    { to: 'draft', label: 'Unlist' },
    { to: 'archived', label: 'Archive' },
  ],
  sold: [],
  archived: [{ to: 'draft', label: 'Restore to draft' }],
};

// A deletable draft is offered Delete instead of Archive: archiving it would
// only add a step before the same disposal.
export function sheetMoves(
  item: Pick<Item, 'status' | 'first_listed_at'>,
): Move[] {
  return MOVES[item.status].filter(
    (m) => !(canDelete(item) && m.to === 'archived'),
  );
}
