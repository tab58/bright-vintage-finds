// One builder for item fixtures, so a test names only the fields its rule
// depends on and the rest stay realistic defaults.
import type { Item, ItemImage, Label, SellingPlace } from '@/api/client';

export function makeItem(over: Partial<Item> = {}): Item {
  const item: Omit<Item, 'title'> & { title?: string } = {
    id: 'itm_1',
    number: 1,
    name: 'Pyrex bowl',
    status: 'draft',
    measurement_unit: 'inch',
    selling_places: [],
    labels: [],
    selling_place_ids: [],
    label_ids: [],
    image_count: 0,
    created_at: '2026-03-01T10:00:00Z',
    updated_at: '2026-03-01T10:00:00Z',
    ...over,
  };
  // The API formats the title; mirror it unless the test supplies its own.
  return { title: `${item.number}. ${item.name}`, ...item };
}

export function makePlace(over: Partial<SellingPlace> = {}): SellingPlace {
  return { id: 'pl_1', name: 'Whatnot', is_builtin: true, ...over };
}

export function makeLabel(over: Partial<Label> = {}): Label {
  return { id: 'lb_1', name: 'Glassware', ...over };
}

export function makeImage(over: Partial<ItemImage> = {}): ItemImage {
  return {
    id: 'img_1',
    url: 'https://example.test/img_1.jpg',
    display_order: 0,
    ...over,
  };
}
