// API client for the admin inventory endpoints. The base is same-origin:
// `/env.js` (dev: Vite proxy, prod: Caddy) defines window.BACKEND_API when the
// API is served from a different origin; otherwise requests go to the app
// origin itself, which in dev is the Vite proxy to main-api.
const base: string =
  (typeof window !== 'undefined' && (window as any).BACKEND_API) || '';

// Cloudflare Access answers an expired session with a cross-origin 302 to its
// login page. Letting fetch follow it fails CORS as an opaque
// "TypeError: Failed to fetch", so requests ask for the redirect instead and
// re-run the login as a real navigation (see reauth below).
const REAUTH_KEY = 'access-reauth';

// A response that reached the origin and came back non-ok. Carries the two
// fields a caller branches on — the status and the API's own `detail` — rather
// than making every caller re-parse the message. The message keeps the exact
// "status: detail" shape the tests and the UI already read.
export class ApiError extends Error {
  readonly status: number;
  readonly detail: string;

  constructor(status: number, detail: string) {
    super(`${status}: ${detail}`);
    this.name = 'ApiError';
    this.status = status;
    this.detail = detail;
  }
}

// Exported so the public catalog client (api/public.ts) shares the same base
// resolution and error unwrapping.
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${base}${path}`, {
    redirect: 'manual',
    headers:
      init?.body && !(init.body instanceof FormData)
        ? { 'Content-Type': 'application/json' }
        : undefined,
    ...init,
  });
  if (res.type === 'opaqueredirect') reauth();
  // Anything that reached the origin proves the Access cookie is good again.
  sessionStorage.removeItem(REAUTH_KEY);
  if (!res.ok) {
    let detail = res.statusText;
    try {
      const body = await res.json();
      if (body?.detail) detail = body.detail;
    } catch {
      // non-JSON error body
    }
    throw new ApiError(res.status, detail);
  }
  if (res.status === 204) return undefined as T;
  return res.json();
}

// A full-page load of /inventory is Access-protected and excluded from the
// service worker's navigation fallback, so reloading reaches Cloudflare, signs
// in, and lands back here with a fresh cookie. One reload per tab session: if
// the round-trip does not stick, surface the error instead of bouncing forever.
function reauth(): never {
  if (!sessionStorage.getItem(REAUTH_KEY)) {
    sessionStorage.setItem(REAUTH_KEY, '1');
    window.location.reload();
  }
  throw new Error('Session expired \u2014 reload to sign in again.');
}

// The API returns bare JSON; some endpoints were assumed to wrap it in { body }.
// Accept either shape so a single response style change can't blank a page.
export function unwrap<T>(res: T | { body: T }): T {
  return res && typeof res === 'object' && 'body' in (res as object)
    ? (res as { body: T }).body
    : (res as T);
}

export interface SellingPlace {
  id: string;
  name: string;
  is_builtin: boolean;
}

export interface Label {
  id: string;
  name: string;
}

export interface ItemImage {
  id: string;
  url: string;
  display_order: number;
}

export type ItemStatus = 'draft' | 'listed' | 'sold' | 'archived';

export interface Item {
  id: string;
  // Counts up from 1 in creation order and never changes.
  number: number;
  // "<number>. <name>", formatted by the API; show this, edit `name`.
  title: string;
  name: string;
  description?: string;
  category?: string;
  condition?: string;
  status: ItemStatus;
  acquisition_cost_cents?: number;
  purchased_at?: string;
  listing_price_cents?: number;
  length?: number;
  width?: number;
  height?: number;
  measurement_unit: 'inch' | 'cm';
  extra_measurements?: string;
  weight_lbs?: number;
  weight_oz?: number;
  notes?: string;
  selling_places: string[];
  labels: string[];
  selling_place_ids: string[];
  label_ids: string[];
  image_count: number;
  cover_image_url?: string;
  listed_at?: string;
  first_listed_at?: string;
  sold_price_cents?: number;
  sold_at?: string;
  sold_place?: string;
  sold_place_id?: string;
  // The item's counterpart on Whatnot; absent until a listing is pushed there.
  whatnot?: WhatnotListing;
  created_at: string;
  updated_at: string;
}

// How far an item's push to Whatnot got. `failed` carries `last_error`, worded
// for the owner; `product_url` opens the product in the Whatnot dashboard.
export interface WhatnotListing {
  status: 'pending' | 'synced' | 'failed';
  product_id?: string;
  product_url?: string;
  last_error?: string;
  synced_at?: string;
}

export interface ItemBody {
  name: string;
  description?: string;
  acquisition_cost_cents?: number;
  purchased_at?: string;
  listing_price_cents?: number;
  length?: number;
  width?: number;
  height?: number;
  measurement_unit?: 'inch' | 'cm';
  extra_measurements?: string;
  weight_lbs?: number;
  weight_oz?: number;
  notes?: string;
  selling_place_ids?: string[];
  label_ids?: string[];
  status?: ItemStatus;
  sold_price_cents?: number;
  sold_at?: string;
  sold_place_id?: string;
}

export interface ListFilters {
  query?: string;
  place_id?: string;
  label_id?: string;
  number?: string;
  status?: string;
}

export async function listSellingPlaces(): Promise<SellingPlace[]> {
  const out = await request<{ body: SellingPlace[] }>('/admin/selling-places');
  return unwrap(out);
}

export function createSellingPlace(name: string): Promise<SellingPlace> {
  return request<SellingPlace>('/admin/selling-places', {
    method: 'POST',
    body: JSON.stringify({ name }),
  });
}

export async function listLabels(): Promise<Label[]> {
  const out = await request<{ body: Label[] }>('/admin/labels');
  return unwrap(out);
}

export function createLabel(name: string): Promise<Label> {
  return request<Label>('/admin/labels', {
    method: 'POST',
    body: JSON.stringify({ name }),
  });
}

export interface ItemFilters {
  query?: string;
  place_id?: string;
  label_id?: string;
  number?: string;
  status?: string;
}

export async function listItems(filters: ItemFilters = {}): Promise<Item[]> {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(filters)) {
    if (v) params.set(k, v);
  }
  const qs = params.toString();
  const out = await request<{ body: Item[] }>(
    `/admin/items${qs ? `?${qs}` : ''}`,
  );
  return unwrap(out);
}

export async function getItem(id: string): Promise<Item> {
  const out = await request<{ body: Item }>(`/admin/items/${id}`);
  return unwrap(out);
}

export function createItem(body: ItemBody): Promise<Item> {
  return request<Item>('/admin/items', {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

export function updateItem(id: string, body: ItemBody): Promise<Item> {
  return request<Item>(`/admin/items/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(body),
  });
}

export interface MarkSoldBody {
  sold_at: string;
  sold_price_cents: number;
  sold_place_id: string;
}

export function markItemSold(id: string, body: MarkSoldBody): Promise<Item> {
  return request<Item>(`/admin/items/${id}/sold`, {
    method: 'POST',
    body: JSON.stringify(body),
  });
}

// Pushes a listed item to Whatnot: the retry after a failure, or the first
// push for an item that had Whatnot ticked after it was listed.
export function pushItemToWhatnot(id: string): Promise<Item> {
  return request<Item>(`/admin/items/${id}/whatnot/push`, { method: 'POST' });
}

export function deleteItem(id: string): Promise<void> {
  return request<void>(`/admin/items/${id}`, { method: 'DELETE' });
}

export async function listItemImages(itemId: string): Promise<ItemImage[]> {
  const out = await request<{ body: ItemImage[] }>(
    `/admin/items/${itemId}/images`,
  );
  return unwrap(out);
}

export async function uploadImage(
  itemId: string,
  file: File,
): Promise<ItemImage> {
  const form = new FormData();
  form.append('file', file);
  const out = await request<{ body: ItemImage }>(
    `/admin/items/${itemId}/images`,
    { method: 'POST', body: form },
  );
  return unwrap(out);
}

// Permanently removes one photo of a draft item. The request's outcome is
// classified by the caller (inventory/photo-delete.ts) from the thrown error.
export function deleteItemImage(
  itemId: string,
  imageId: string,
): Promise<void> {
  return request<void>(`/admin/items/${itemId}/images/${imageId}`, {
    method: 'DELETE',
  });
}
