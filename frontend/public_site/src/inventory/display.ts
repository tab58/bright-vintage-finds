// What the inventory list and the item header say about an item: the two
// durations the owner reads stock by, plus the status grouping.
import { shortDuration } from '@/components/duration';
import { centsToInput } from '@/lib/money';
import type { Item, ItemStatus } from '@/api/client';

// Status groups, in the order items move through them. `listed` shows as
// "Active"; the API value stays `listed`. Finished groups start collapsed so
// old stock doesn't bury today's work.
export const GROUPS: {
  value: ItemStatus;
  label: string;
  openByDefault: boolean;
}[] = [
  { value: 'draft', label: 'Draft', openByDefault: true },
  { value: 'listed', label: 'Active', openByDefault: true },
  { value: 'sold', label: 'Sold', openByDefault: false },
  { value: 'archived', label: 'Archived', openByDefault: false },
];

// Newest first: KSUID ids and created_at both sort by creation time.
export function rowsForGroup(items: Item[], status: ItemStatus): Item[] {
  return items
    .filter((it) => it.status === status)
    .sort((a, b) => b.created_at.localeCompare(a.created_at));
}

// Right-hand summary: listing age, Whatnot number, sale price — whichever
// apply. Active shows how long it has been out; sold shows how long it took,
// measured from the *first* listing so a relist cannot flatter the number.
export function rowMeta(item: Item): string[] {
  const parts: string[] = [];
  if (item.status === 'listed' && item.listed_at) {
    parts.push(shortDuration(item.listed_at));
  }
  if (item.status === 'sold' && item.first_listed_at && item.sold_at) {
    parts.push(`sold in ${shortDuration(item.first_listed_at, item.sold_at)}`);
  }
  if (item.whatnot_number) parts.push(`WN ${item.whatnot_number}`);
  if (item.sold_price_cents != null)
    parts.push(`$${centsToInput(item.sold_price_cents)}`);
  return parts;
}

// The item header's subtitle, adapting to what the status makes interesting.
export function itemSubtitle(item: Item): string {
  if (item.status === 'listed' && item.listed_at) {
    return `Listed ${shortDuration(item.listed_at)} ago`;
  }
  if (item.status === 'sold' && item.sold_at) {
    const took = item.first_listed_at
      ? ` · ${shortDuration(item.first_listed_at, item.sold_at)} to sell`
      : '';
    return `Sold ${item.sold_at.slice(0, 10)}${took}`;
  }
  return item.whatnot_number
    ? `WN ${item.whatnot_number}`
    : 'No Whatnot number';
}
