// Spec-derived scenario tests for T9 (covers S-1, S-2, S-29, S-35, N-1),
// written from the spec's Given/When/Then rather than from the page's
// implementation:
//
//   - The Given predicates are arranged through the API mocks the page reads
//     (getItem / listItemImages), so the state the spec names is the state the
//     page is drawn in.
//   - ANY variables in a Given are parameterized (one `it.each` case per value,
//     so a failure names the value): S-2 over all four dismissal values, S-35
//     over all three off-draft statuses, N-1 over every photo in the strip
//     including the cover.
//   - The Then is asserted on the observable client state: whether a request
//     was sent, which photo id it carried, and what the strip renders.
//
// One modelling note: S-2's `navigate_away` dismissal is staged as unmounting
// the page with the dialog still open. Radix keeps a modal dialog's background
// inert, so clicking through it would assert Radix's pointer guard rather than
// the spec's Then; unmounting is the same observable event — the dialog is
// gone and no request was sent.
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ItemPage from './Item';
import * as api from '@/api/client';
import * as upload from '@/components/image-upload';
import { makeImage, makeItem, makeLabel, makePlace } from '@/test/fixtures';
import type { Item, ItemImage, ItemStatus } from '@/api/client';

vi.mock('@/api/client');
vi.mock('@/components/image-upload', async (importOriginal) => ({
  ...(await importOriginal<typeof upload>()),
  toUploadableImage: vi.fn(async (f: File) => f),
}));

// The Given of every scenario here: a live item with a strip of live photos,
// each present at its own display_order. Three photos at 0, 1, 2 put a middle
// photo, the cover and the maximum-order photo all in reach.
const PHOTOS: ItemImage[] = [
  makeImage({ id: 'ph_cover', url: 'https://example.test/cover.jpg' }),
  makeImage({
    id: 'ph_mid',
    url: 'https://example.test/mid.jpg',
    display_order: 1,
  }),
  makeImage({
    id: 'ph_last',
    url: 'https://example.test/last.jpg',
    display_order: 2,
  }),
];

function draw(over: Partial<Item> = {}, images: ItemImage[] = PHOTOS) {
  const item = makeItem({ id: 'itm_1', selling_place_ids: ['pl_1'], ...over });
  vi.mocked(api.getItem).mockResolvedValue(item);
  vi.mocked(api.listItemImages).mockResolvedValue(images);
  vi.mocked(api.listSellingPlaces).mockResolvedValue([makePlace()]);
  vi.mocked(api.listLabels).mockResolvedValue([makeLabel()]);
  const view = render(
    <MemoryRouter initialEntries={['/inventory/item/itm_1']}>
      <Routes>
        <Route path="/inventory/item/:id" element={<ItemPage />} />
        <Route path="/inventory" element={<p>the list</p>} />
      </Routes>
    </MemoryRouter>,
  );
  return { item, unmount: view.unmount };
}

// The strip's per-photo delete affordance, matched exactly on its accessible
// name so it can never be confused with the dialog's own "Delete photo" button.
const affordances = () =>
  screen.queryAllByRole('button', { name: /^Delete photo \d+$/ });
const affordanceFor = (n: number) =>
  screen.queryByRole('button', { name: `Delete photo ${n}` });
const dialog = () => screen.getByRole('dialog');
const confirm = () =>
  within(dialog()).getByRole('button', { name: 'Delete photo' });
const stripSrcs = () =>
  screen
    .getAllByAltText('Pyrex bowl')
    .map((el) => (el as HTMLImageElement).src);

beforeEach(() => {
  vi.mocked(api.deleteItem).mockResolvedValue(undefined);
  vi.mocked(api.deleteItemImage).mockResolvedValue(undefined);
  vi.mocked(api.uploadImage).mockResolvedValue(makeImage());
  vi.mocked(api.createSellingPlace).mockResolvedValue(makePlace());
});

describe('T9 S-1 tapping the x', () => {
  it('S-1 opens the confirm dialog and mutates nothing', async () => {
    // Given: item.status = draft, item.liveness = live, a live photo P at
    // display_order = 1, delete_operation.phase = idle.
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });

    // When: E1 TapPhotoDeleteAffordance(item_id, image_id = P).
    await userEvent.click(affordanceFor(2)!);

    // Then: NO_OP on server state; the dialog opens on the client.
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
    expect(screen.getByText('Delete this photo?')).toBeInTheDocument();
    // Side effect: no HTTP request is sent.
    expect(api.deleteItemImage).not.toHaveBeenCalled();
    // P is still live at its order and every other photo is untouched. Radix
    // marks the background aria-hidden while its modal is open, so the strip's
    // role queries need `hidden: true` here; that is a portal artifact, not a
    // change in the strip.
    expect(stripSrcs()).toEqual(PHOTOS.map((p) => p.url));
    expect(
      screen.queryAllByRole('button', {
        name: /^Delete photo \d+$/,
        hidden: true,
      }),
    ).toHaveLength(3);

    await userEvent.click(
      within(dialog()).getByRole('button', { name: 'Cancel' }),
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(api.deleteItemImage).not.toHaveBeenCalled();
    expect(stripSrcs()).toEqual(PHOTOS.map((p) => p.url));
    expect(affordances()).toHaveLength(3);
  });

  it('S-1 with delete_operation.phase = idle the tap leaves the operation idle', async () => {
    // The Given's phase = idle clause: no delete is in flight. Tapping the x
    // must only open the dialog — the operation never leaves idle, which shows
    // as no request, no busy state and no notice on the page.
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    await userEvent.click(affordanceFor(1)!);
    await screen.findByRole('dialog');

    expect(api.deleteItemImage).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
    // No error or notice text anywhere: the only change is the dialog.
    expect(screen.queryByText(/failed/i)).toBeNull();
    expect(stripSrcs()).toEqual(PHOTOS.map((p) => p.url));

    await userEvent.click(
      within(dialog()).getByRole('button', { name: 'Cancel' }),
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(api.deleteItemImage).not.toHaveBeenCalled();
  });

  it('S-1 captures exactly the photo the dialog was opened for', async () => {
    // Given: the same draft strip; When: the x on the middle photo is tapped
    // and the dialog confirmed.
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    await userEvent.click(affordanceFor(2)!);
    await screen.findByRole('dialog');

    vi.mocked(api.listItemImages).mockResolvedValue(
      PHOTOS.filter((p) => p.id !== 'ph_mid'),
    );
    await userEvent.click(confirm());

    // Then: the captured id — not a neighbour's — is the one sent.
    await waitFor(() =>
      expect(api.deleteItemImage).toHaveBeenCalledWith('itm_1', 'ph_mid'),
    );
    expect(api.deleteItemImage).toHaveBeenCalledTimes(1);
  });
});

describe('T9 S-2 dismissing the dialog', () => {
  // Given: the confirm dialog is open for photo P at display_order = 1 and the
  // item has n = 3 live photos. When: E3 CancelPhotoDelete(dismissal). The four
  // values are equivalent, and each must produce the same Then.
  const dismissals = [
    'cancel_button',
    'escape',
    'backdrop_click',
    'navigate_away',
  ] as const;

  it.each(dismissals)(
    'S-2 dismissal = %s leaves every photo at its order and sends no request',
    async (dismissal) => {
      const { unmount } = draw();
      await screen.findByRole('heading', { name: '1. Pyrex bowl' });
      await userEvent.click(affordanceFor(2)!);
      await screen.findByRole('dialog');
      const before = stripSrcs();

      if (dismissal === 'cancel_button') {
        await userEvent.click(
          within(dialog()).getByRole('button', { name: 'Cancel' }),
        );
      } else if (dismissal === 'escape') {
        await userEvent.keyboard('{Escape}');
      } else if (dismissal === 'backdrop_click') {
        await userEvent.click(
          document.querySelector('[data-slot="dialog-overlay"]')!,
        );
      } else {
        unmount();
      }

      // Then: NO_OP for all four values alike — dialog closed, no request, no
      // photo removed, every display_order unchanged, image_count = 3.
      if (dismissal === 'navigate_away') {
        expect(screen.queryByRole('dialog')).toBeNull();
      } else {
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(stripSrcs()).toEqual(before);
        expect(affordances()).toHaveLength(3);
      }
      expect(api.deleteItemImage).not.toHaveBeenCalled();
    },
  );
});

describe('T9 S-35 the affordance off-draft', () => {
  // Given: item.status = ANY of {listed, sold, archived}. When: the owner opens
  // the item detail page (E12).
  it.each(['listed', 'sold', 'archived'] as ItemStatus[])(
    'S-35 status = %s renders no per-photo delete affordance at all, not a disabled one',
    async (status) => {
      draw({ status });
      await screen.findByRole('heading', { name: '1. Pyrex bowl' });

      // The strip itself is still rendered, so the absence below is the
      // affordance's absence and not a missing strip.
      expect(stripSrcs()).toEqual(PHOTOS.map((p) => p.url));

      // Then: NO_OP on state; the strip renders no per-photo affordance.
      expect(affordanceFor(1)).toBeNull();
      expect(affordances()).toHaveLength(0);
      // No disabled-with-explanation control either.
      expect(screen.queryByText(/delete.*(disabled|draft)/i)).toBeNull();
      expect(api.deleteItemImage).not.toHaveBeenCalled();
    },
  );
});

describe('T9 S-29 the zero-photo strip', () => {
  it('S-29 renders an explicit no-photos state and still offers add-photos on a draft', async () => {
    // Given: item.liveness = live, item.image_count = 0, status = draft. When:
    // E12 ViewItemOrPhotos(item_id, surface = admin item view).
    draw({}, []);
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });

    // Then: NO_OP on state; an explicit no-photos state rather than a blank or
    // broken strip, and the add-photos affordance is still offered while draft.
    expect(await screen.findByText('No photos yet.')).toBeInTheDocument();
    expect(screen.queryAllByAltText('Pyrex bowl')).toHaveLength(0);
    expect(
      screen.getByRole('button', { name: 'Add photos' }),
    ).toBeInTheDocument();
    // Side effect: image_count = 0 and no cover in the response; there is no
    // cover badge and no per-photo control to render.
    expect(screen.queryByText('Cover')).toBeNull();
    expect(affordances()).toHaveLength(0);
    expect(api.listItemImages).toHaveBeenCalledWith('itm_1');
    expect(api.deleteItemImage).not.toHaveBeenCalled();
  });
});

describe('T9 N-1 the whole flow', () => {
  // Parameterized over every position in the strip, so the cover is one of the
  // asserted instances.
  it.each([
    [0, 'ph_cover'],
    [1, 'ph_mid'],
    [2, 'ph_last'],
  ] as const)(
    'N-1 the photo at position %i (%s), including the cover, is deletable from a draft through the confirmed modal',
    async (index, imageId) => {
      // Given: a draft with three live photos; When: the x on that photo is
      // tapped (E1, deleting nothing) and the dialog confirmed (E2).
      draw();
      await screen.findByRole('heading', { name: '1. Pyrex bowl' });
      const remaining = PHOTOS.filter((p) => p.id !== imageId);

      await userEvent.click(affordanceFor(index + 1)!);
      await screen.findByRole('dialog');
      expect(api.deleteItemImage).not.toHaveBeenCalled();
      vi.mocked(api.listItemImages).mockResolvedValue(remaining);
      await userEvent.click(confirm());

      // Then: exactly that photo is permanently deleted, the strip reloads
      // without it, and the remaining photos keep their relative order so the
      // cover badge sits on the surviving minimum-order photo.
      await waitFor(() =>
        expect(api.deleteItemImage).toHaveBeenCalledWith('itm_1', imageId),
      );
      expect(api.deleteItemImage).toHaveBeenCalledTimes(1);
      await waitFor(() =>
        expect(stripSrcs()).toEqual(remaining.map((p) => p.url)),
      );
      expect(affordances()).toHaveLength(2);
      expect(screen.getByText('Cover')).toBeInTheDocument();
    },
  );
});
