import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import ItemPage from './Item';
import * as api from '@/api/client';
import * as upload from '@/components/image-upload';
import { makeImage, makeItem, makeLabel, makePlace } from '@/test/fixtures';
import type { Item } from '@/api/client';

vi.mock('@/api/client');
vi.mock('@/components/image-upload', async (importOriginal) => ({
  ...(await importOriginal<typeof upload>()),
  // The canvas pass has its own tests; here it only has to hand back a file.
  toUploadableImage: vi.fn(async (f: File) => f),
}));

const place = makePlace({ id: 'pl_1', name: 'Whatnot' });
const other = makePlace({ id: 'pl_2', name: 'Local store' });

// Everything Whatnot needs before an item offered there can be listed.
const sized = { length: 6, width: 3, height: 4, weight_lbs: 1 };

function draw(over: Partial<Item> = {}, images = [makeImage()]) {
  const item = makeItem({ id: 'itm_1', selling_place_ids: ['pl_1'], ...over });
  vi.mocked(api.getItem).mockResolvedValue(item);
  vi.mocked(api.listItemImages).mockResolvedValue(images);
  vi.mocked(api.listSellingPlaces).mockResolvedValue([place, other]);
  vi.mocked(api.listLabels).mockResolvedValue([makeLabel()]);
  vi.mocked(api.updateItem).mockResolvedValue(item);
  vi.mocked(api.markItemSold).mockResolvedValue({ ...item, status: 'sold' });
  render(
    <MemoryRouter initialEntries={['/inventory/item/itm_1']}>
      <Routes>
        <Route path="/inventory/item/:id" element={<ItemPage />} />
        <Route path="/inventory" element={<p>the list</p>} />
      </Routes>
    </MemoryRouter>,
  );
  return item;
}

beforeEach(() => {
  vi.mocked(api.deleteItem).mockResolvedValue(undefined);
  vi.mocked(api.deleteItemImage).mockResolvedValue(undefined);
  vi.mocked(api.uploadImage).mockResolvedValue(makeImage());
  vi.mocked(api.createSellingPlace).mockResolvedValue(
    makePlace({ id: 'pl_9', name: 'Flea market' }),
  );
});

describe('loading', () => {
  it('shows the item once it arrives', async () => {
    draw();
    expect(
      await screen.findByRole('heading', { name: '1. Pyrex bowl' }),
    ).toBeInTheDocument();
  });

  it('shows a failed load with a way back, not a blank page', async () => {
    vi.mocked(api.getItem).mockRejectedValue(new Error('404: item not found'));
    vi.mocked(api.listItemImages).mockResolvedValue([]);
    vi.mocked(api.listSellingPlaces).mockResolvedValue([]);
    vi.mocked(api.listLabels).mockResolvedValue([]);
    render(
      <MemoryRouter initialEntries={['/inventory/item/itm_1']}>
        <Routes>
          <Route path="/inventory/item/:id" element={<ItemPage />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByText(/item not found/)).toBeInTheDocument();
    expect(screen.getByText('← Back')).toBeInTheDocument();
  });

  it('marks the first photo as the cover', async () => {
    draw({}, [
      makeImage({ id: 'a' }),
      makeImage({ id: 'b', display_order: 1 }),
    ]);
    expect(await screen.findByText('Cover')).toBeInTheDocument();
  });
});

describe('the status header', () => {
  it('names `listed` "Active" and says how long it has been out', async () => {
    draw({ status: 'listed', listed_at: '2026-03-01T00:00:00Z' });
    expect(await screen.findByText('Active')).toBeInTheDocument();
    expect(screen.getByText(/^Listed .* ago$/)).toBeInTheDocument();
  });

  it('says when a sold item sold and how long it took', async () => {
    draw({
      status: 'sold',
      first_listed_at: '2026-02-11T00:00:00Z',
      sold_at: '2026-03-04T00:00:00Z',
    });
    expect(
      await screen.findByText('Sold 2026-03-04 · 21d to sell'),
    ).toBeInTheDocument();
  });
});

describe('a draft', () => {
  it('offers List it, blocked until a selling place is ticked', async () => {
    draw({ selling_place_ids: [] });
    const list = await screen.findByRole('button', { name: /List it/ });
    expect(list).toBeDisabled();
    expect(screen.getByText('Pick a selling place first')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Local store' }));
    expect(screen.getByRole('button', { name: /List it/ })).toBeEnabled();
  });

  it('blocks List it for Whatnot until the item has a size and weight', async () => {
    draw({ selling_place_ids: [], length: 6 });
    await userEvent.click(
      await screen.findByRole('button', { name: 'Whatnot' }),
    );
    expect(screen.getByRole('button', { name: /List it/ })).toBeDisabled();
    expect(
      screen.getByText(/Whatnot needs width, height, weight/),
    ).toBeInTheDocument();

    // Unticking Whatnot is the other way out.
    await userEvent.click(screen.getByRole('button', { name: 'Whatnot' }));
    await userEvent.click(screen.getByRole('button', { name: 'Local store' }));
    expect(screen.getByRole('button', { name: /List it/ })).toBeEnabled();
  });

  it('lists it with the price from the dialog, in one PATCH', async () => {
    draw({ listing_price_cents: 4500, ...sized });
    await userEvent.click(
      await screen.findByRole('button', { name: /List it/ }),
    );
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByLabelText('List price')).toHaveValue('45.00');
    await userEvent.click(
      within(dialog).getByRole('button', { name: /^List it$/ }),
    );
    await waitFor(() =>
      expect(api.updateItem).toHaveBeenCalledWith('itm_1', {
        name: 'Pyrex bowl',
        status: 'listed',
        listing_price_cents: 4500,
      }),
    );
  });

  it('offers Delete while it was never listed, and Archive once it was', async () => {
    draw();
    expect(
      await screen.findByRole('button', { name: /Delete item/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Archive/ }),
    ).not.toBeInTheDocument();
  });

  it('offers Archive instead once it has been listed before', async () => {
    draw({ first_listed_at: '2026-02-01T00:00:00Z' });
    expect(
      await screen.findByRole('button', { name: /Archive/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Delete item/ }),
    ).not.toBeInTheDocument();
  });

  it('confirms a delete before making it, then goes back to the list', async () => {
    draw();
    await userEvent.click(
      await screen.findByRole('button', { name: /Delete item/ }),
    );
    expect(await screen.findByText('Delete this item?')).toBeInTheDocument();
    expect(api.deleteItem).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole('button', { name: /^Delete$/ }));
    await waitFor(() => expect(api.deleteItem).toHaveBeenCalledWith('itm_1'));
    expect(await screen.findByText('the list')).toBeInTheDocument();
  });

  it('accepts photos, converting each one before the upload', async () => {
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    const file = new File(['x'], 'bowl.jpg', { type: 'image/jpeg' });
    const input = document.querySelector('input[capture]') as HTMLInputElement;
    await userEvent.upload(input, file);
    await waitFor(() =>
      expect(upload.toUploadableImage).toHaveBeenCalledWith(file),
    );
    expect(api.uploadImage).toHaveBeenCalledWith('itm_1', file);
  });

  it('reports a failed upload instead of losing it silently', async () => {
    vi.mocked(api.uploadImage).mockRejectedValue(
      new Error('413: image exceeds 15 MB'),
    );
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    const input = document.querySelector('input[capture]') as HTMLInputElement;
    await userEvent.upload(
      input,
      new File(['x'], 'big.jpg', { type: 'image/jpeg' }),
    );
    expect(await screen.findByText(/image exceeds 15 MB/)).toBeInTheDocument();
  });
});

describe('a live listing', () => {
  it('offers Mark sold, Unlist and Archive — and no photo upload', async () => {
    draw({ status: 'listed' });
    expect(
      await screen.findByRole('button', { name: 'Mark sold' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Unlist/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Archive/ })).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Take photo/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Add photos' }),
    ).not.toBeInTheDocument();
  });

  it('unlists back to draft', async () => {
    draw({ status: 'listed' });
    await userEvent.click(
      await screen.findByRole('button', { name: /Unlist/ }),
    );
    expect(api.updateItem).toHaveBeenCalledWith('itm_1', {
      name: 'Pyrex bowl',
      status: 'draft',
    });
  });

  it('records a sale with the listing price, today and the first selling place', async () => {
    draw({ status: 'listed', listing_price_cents: 4500 });
    await userEvent.click(
      await screen.findByRole('button', { name: 'Mark sold' }),
    );
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByLabelText('Sale price')).toHaveValue('45.00');
    expect(within(dialog).getByLabelText('Sold at')).toHaveValue('pl_1');
    expect(within(dialog).getByLabelText('Date')).toHaveValue(
      new Date().toISOString().slice(0, 10),
    );

    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Confirm sale' }),
    );
    await waitFor(() =>
      expect(api.markItemSold).toHaveBeenCalledWith('itm_1', {
        sold_at: expect.stringMatching(/^\d{4}-\d{2}-\d{2}T/),
        sold_price_cents: 4500,
        sold_place_id: 'pl_1',
      }),
    );
  });

  it('creates a real selling place for a custom sale venue before recording it', async () => {
    draw({ status: 'listed', listing_price_cents: 4500 });
    await userEvent.click(
      await screen.findByRole('button', { name: 'Mark sold' }),
    );
    const dialog = await screen.findByRole('dialog');
    await userEvent.selectOptions(
      within(dialog).getByLabelText('Sold at'),
      '__custom__',
    );
    await userEvent.type(
      within(dialog).getByLabelText('New place name'),
      'Flea market',
    );
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Confirm sale' }),
    );

    await waitFor(() =>
      expect(api.createSellingPlace).toHaveBeenCalledWith('Flea market'),
    );
    expect(api.markItemSold).toHaveBeenCalledWith(
      'itm_1',
      expect.objectContaining({ sold_place_id: 'pl_9' }),
    );
  });

  it('keeps the sale button disabled until it has a price and a place', async () => {
    draw({ status: 'listed' });
    await userEvent.click(
      await screen.findByRole('button', { name: 'Mark sold' }),
    );
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).getByRole('button', { name: 'Confirm sale' }),
    ).toBeDisabled();
    await userEvent.type(within(dialog).getByLabelText('Sale price'), '45');
    expect(
      within(dialog).getByRole('button', { name: 'Confirm sale' }),
    ).toBeEnabled();
  });
});

describe('the Whatnot card', () => {
  const onWhatnot: Partial<Item> = {
    status: 'listed',
    selling_places: ['Whatnot'],
  };

  it('is absent for an item that is not offered on Whatnot', async () => {
    draw({ status: 'listed', selling_places: ['Local store'] });
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    expect(
      screen.queryByRole('heading', { name: 'Whatnot' }),
    ).not.toBeInTheDocument();
  });

  it('shows a failed push with its reason and retries it', async () => {
    const item = draw({
      ...onWhatnot,
      whatnot: { status: 'failed', last_error: 'setting the price: 422' },
    });
    vi.mocked(api.pushItemToWhatnot).mockResolvedValue({
      ...item,
      whatnot: {
        status: 'synced',
        product_url: 'https://whatnot.example/p/1',
      },
    });
    expect(await screen.findByText('Push failed')).toBeInTheDocument();
    expect(screen.getByText('setting the price: 422')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Retry push' }));
    expect(api.pushItemToWhatnot).toHaveBeenCalledWith('itm_1');
    expect(await screen.findByText('Draft on Whatnot')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Open on Whatnot' }),
    ).toHaveAttribute('href', 'https://whatnot.example/p/1');
    expect(
      screen.queryByRole('button', { name: 'Retry push' }),
    ).not.toBeInTheDocument();
  });

  it('offers a first push when Whatnot was ticked after listing', async () => {
    draw(onWhatnot);
    expect(await screen.findByText('Not sent')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Push to Whatnot' }),
    ).toBeInTheDocument();
  });

  it('keeps the record but offers no push once the item is unlisted', async () => {
    draw({
      status: 'draft',
      selling_places: ['Whatnot'],
      whatnot: { status: 'synced' },
      ...sized,
    });
    expect(await screen.findByText('Draft on Whatnot')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /push/i }),
    ).not.toBeInTheDocument();
  });

  it('reports a push that could not be attempted', async () => {
    draw(onWhatnot);
    vi.mocked(api.pushItemToWhatnot).mockRejectedValue(
      new Error('503: Whatnot is not configured'),
    );
    await userEvent.click(
      await screen.findByRole('button', { name: 'Push to Whatnot' }),
    );
    expect(
      await screen.findByText(/Whatnot is not configured/),
    ).toBeInTheDocument();
  });
});

describe('a record', () => {
  it('locks a sold item and shows the sale read-only', async () => {
    draw({
      status: 'sold',
      sold_at: '2026-03-04T00:00:00Z',
      sold_price_cents: 4500,
      sold_place: 'Whatnot',
    });
    expect(
      await screen.findByText(
        'Sold items are a record of the sale and cannot be edited.',
      ),
    ).toBeInTheDocument();
    const sale = screen.getByText('Sale').closest('div')!;
    expect(within(sale).getByText('$45.00')).toBeInTheDocument();
    expect(within(sale).getByText('2026-03-04')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Edit details/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Save changes/ }),
    ).not.toBeInTheDocument();
  });

  it('locks an archived item but offers a restore', async () => {
    draw({ status: 'archived' });
    expect(
      await screen.findByText(
        'Archived items are read-only. Restore it to draft to make changes.',
      ),
    ).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole('button', { name: /Restore to draft/ }),
    );
    expect(api.updateItem).toHaveBeenCalledWith('itm_1', {
      name: 'Pyrex bowl',
      status: 'draft',
    });
  });

  it('offers delete on an archived item', async () => {
    draw({ status: 'archived', first_listed_at: '2026-02-01T00:00:00Z' });
    expect(
      await screen.findByRole('button', { name: /Delete item/ }),
    ).toBeInTheDocument();
  });
});

describe('editing', () => {
  it('keeps the details read-only until Edit details is pressed', async () => {
    draw({ acquisition_cost_cents: 1200 });
    expect(await screen.findByText('$12.00')).toBeInTheDocument();
    expect(screen.queryByLabelText('Paid')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Edit details/ }));
    expect(screen.getByLabelText('Paid')).toHaveValue('12.00');
  });

  it('restores the loaded values when the edit is cancelled', async () => {
    draw({ acquisition_cost_cents: 1200 });
    await userEvent.click(
      await screen.findByRole('button', { name: /Edit details/ }),
    );
    await userEvent.clear(screen.getByLabelText('Paid'));
    await userEvent.type(screen.getByLabelText('Paid'), '99');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(api.updateItem).not.toHaveBeenCalled();
    expect(screen.getByText('$12.00')).toBeInTheDocument();
  });

  it('saves the whole form, places and labels together', async () => {
    draw();
    await userEvent.click(
      await screen.findByRole('button', { name: /Edit details/ }),
    );
    await userEvent.type(screen.getByLabelText(/^Name/), ' II');
    await userEvent.click(screen.getByRole('button', { name: 'Save details' }));
    await waitFor(() =>
      expect(api.updateItem).toHaveBeenCalledWith(
        'itm_1',
        expect.objectContaining({
          name: 'Pyrex bowl II',
          selling_place_ids: ['pl_1'],
          label_ids: [],
        }),
      ),
    );
  });

  it('leaves places, labels and notes editable outside the form', async () => {
    draw({ status: 'listed' });
    await userEvent.click(
      await screen.findByRole('button', { name: 'Local store' }),
    );
    await userEvent.type(screen.getByLabelText('Notes'), 'chip');
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() =>
      expect(api.updateItem).toHaveBeenCalledWith(
        'itm_1',
        expect.objectContaining({
          notes: 'chip',
          selling_place_ids: ['pl_1', 'pl_2'],
        }),
      ),
    );
  });

  it('adds a selling place inline and ticks it', async () => {
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    await userEvent.type(
      screen.getByPlaceholderText('Add place…'),
      'Flea market{Enter}',
    );
    await waitFor(() =>
      expect(api.createSellingPlace).toHaveBeenCalledWith('Flea market'),
    );
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Flea market' }),
      ).toHaveAttribute('aria-pressed', 'true'),
    );
  });

  it('shows a failed save', async () => {
    draw();
    await screen.findByRole('heading', { name: '1. Pyrex bowl' });
    vi.mocked(api.updateItem).mockRejectedValue(new Error('409: conflict'));
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(await screen.findByText(/409: conflict/)).toBeInTheDocument();
  });
});

describe('deleting a photo', () => {
  // Three photos at orders 0, 1, 2; the first is the cover.
  const strip = [
    makeImage({ id: 'a', display_order: 0 }),
    makeImage({ id: 'b', display_order: 1 }),
    makeImage({ id: 'c', display_order: 2 }),
  ];

  it('offers an x on each photo of a draft, including an ever-listed one (S-8)', async () => {
    draw({ first_listed_at: '2026-02-01T00:00:00Z' }, strip);
    expect(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Delete photo 3' }),
    ).toBeInTheDocument();
  });

  it('renders no per-photo control at all off-draft, not merely disabled (S-35)', async () => {
    for (const status of ['listed', 'sold', 'archived'] as const) {
      draw({ status }, strip);
      await screen.findByRole('heading', { name: '1. Pyrex bowl' });
      expect(
        screen.queryByRole('button', { name: /Delete photo/ }),
      ).not.toBeInTheDocument();
      cleanup();
    }
  });

  it('tapping the x opens the dialog and deletes nothing (S-1)', async () => {
    draw({}, strip);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 2' }),
    );
    expect(await screen.findByText('Delete this photo?')).toBeInTheDocument();
    expect(api.deleteItemImage).not.toHaveBeenCalled();
    // Nothing is destroyed: dismissing leaves all three photos and their x
    // affordances exactly as they were.
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() =>
      expect(
        screen.getAllByRole('button', { name: /Delete photo/ }),
      ).toHaveLength(3),
    );
    expect(
      screen.getByRole('button', { name: 'Delete photo 2' }),
    ).toBeInTheDocument();
  });

  it('deletes the captured photo and reloads the strip with the new cover (S-3)', async () => {
    draw({}, strip);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    vi.mocked(api.listItemImages).mockResolvedValue([
      { ...strip[1], display_order: 0 },
      { ...strip[2], display_order: 1 },
    ]);
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    await waitFor(() =>
      expect(api.deleteItemImage).toHaveBeenCalledWith('itm_1', 'a'),
    );
    // The deleted photo is gone, so only two x's remain and the Cover badge has
    // moved to the photo formerly at order 1 (now the minimum-order row).
    await waitFor(() =>
      expect(
        screen.getAllByRole('button', { name: /Delete photo/ }),
      ).toHaveLength(2),
    );
    const stripRow = screen.getByRole('button', {
      name: 'Add photos',
    }).parentElement!;
    const thumbnails = within(stripRow).getAllByAltText('Pyrex bowl');
    expect(thumbnails.map((el) => (el as HTMLImageElement).src)).toEqual([
      strip[1].url,
      strip[2].url,
    ]);
  });

  it('a 503 keeps the photo and surfaces the error without retrying (S-4)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValue(
      new Error('503: object storage is not configured'),
    );
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(
      await screen.findByText(/object storage is not configured/),
    ).toBeInTheDocument();
    expect(api.deleteItemImage).toHaveBeenCalledTimes(1);
    expect(
      screen.getByRole('button', { name: 'Delete photo 1' }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Retry' }),
    ).not.toBeInTheDocument();
  });

  it('a 404 photo-not-found removes the stale photo and shows a notice without retrying (S-4a)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValue(
      new Error('404: photo not found'),
    );
    vi.mocked(api.listItemImages).mockResolvedValue([
      { ...strip[1], display_order: 0 },
      { ...strip[2], display_order: 1 },
    ]);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(await screen.findByText(/already gone/)).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.getAllByRole('button', { name: /Delete photo/ }),
      ).toHaveLength(2),
    );
    expect(api.deleteItemImage).toHaveBeenCalledTimes(1);
    expect(
      screen.queryByRole('button', { name: 'Retry' }),
    ).not.toBeInTheDocument();
  });

  it('a 404 item-not-found leaves the surface with a notice and no strip (S-4c)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValue(
      new Error('404: item not found'),
    );
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(await screen.findByText(/no longer exists/)).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: /Back to inventory/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Delete photo/ }),
    ).not.toBeInTheDocument();
  });

  it('a 409 draft-only dismisses, shows the message and drops the affordance (S-4b)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValue(
      new Error('409: photos can only be deleted while the item is a draft'),
    );
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(
      await screen.findByText(
        /photos can only be deleted while the item is a draft/,
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Delete photo/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Retry' }),
    ).not.toBeInTheDocument();
  });

  it('a 409 stale-photo-set is retryable and keeps the photo (S-37)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValue(
      new Error("409: the item's photos changed; try again"),
    );
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(await screen.findByText(/try again/)).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Delete photo 1' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
  });

  it('a no-response is reported unknown with a retry that re-issues the request (S-4d)', async () => {
    draw({}, strip);
    vi.mocked(api.deleteItemImage).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    );
    vi.mocked(api.listItemImages).mockResolvedValue([
      { ...strip[1], display_order: 0 },
      { ...strip[2], display_order: 1 },
    ]);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete photo 1' }),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Delete photo' }));

    expect(
      await screen.findByText(/could not reach the server/),
    ).toBeInTheDocument();
    // The retry re-issues for the same captured photo and this time succeeds.
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(api.deleteItemImage).toHaveBeenCalledTimes(2));
    expect(api.deleteItemImage).toHaveBeenNthCalledWith(2, 'itm_1', 'a');
  });

  it('renders an explicit no-photos state, still offering add-photos while draft (S-29)', async () => {
    draw({}, []);
    expect(await screen.findByText('No photos yet.')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Add photos' }),
    ).toBeInTheDocument();
  });
});
