import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import InventoryPage from './Inventory';
import * as api from '@/api/client';
import { makeItem, makeLabel, makePlace } from '@/test/fixtures';

vi.mock('@/api/client');

const draft = makeItem({
  id: 'itm_draft',
  name: 'Pyrex bowl',
  created_at: '2026-03-01T00:00:00Z',
  selling_place_ids: ['pl_1'],
});
const active = makeItem({
  id: 'itm_active',
  number: 2,
  name: 'Brass lamp',
  status: 'listed',
  listed_at: '2026-03-01T00:00:00Z',
  created_at: '2026-03-02T00:00:00Z',
});
const sold = makeItem({
  id: 'itm_sold',
  number: 3,
  name: 'Oak chair',
  status: 'sold',
  first_listed_at: '2026-02-11T00:00:00Z',
  sold_at: '2026-03-04T00:00:00Z',
  sold_price_cents: 4500,
  created_at: '2026-03-03T00:00:00Z',
});

function draw(items = [draft, active, sold]) {
  vi.mocked(api.listItems).mockResolvedValue(items);
  vi.mocked(api.listSellingPlaces).mockResolvedValue([makePlace()]);
  vi.mocked(api.listLabels).mockResolvedValue([makeLabel()]);
  return render(
    <MemoryRouter>
      <InventoryPage />
    </MemoryRouter>,
  );
}

// The action sheet is a long press or a right-click; right-click is the one a
// test can fire without leaning on timers.
async function openSheet(name: string) {
  fireEvent.contextMenu(await screen.findByText(name));
  return screen.getByRole('dialog');
}

beforeEach(() => {
  vi.mocked(api.updateItem).mockResolvedValue(draft);
  vi.mocked(api.deleteItem).mockResolvedValue(undefined);
});

describe('grouping', () => {
  it('opens Draft and Active and leaves the finished groups collapsed', async () => {
    draw();
    expect(await screen.findByText('1. Pyrex bowl')).toBeInTheDocument();
    expect(screen.getByText('2. Brass lamp')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Sold/ })).toBeInTheDocument();
    expect(screen.queryByText('3. Oak chair')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Sold/ }));
    expect(screen.getByText('3. Oak chair')).toBeInTheDocument();
  });

  it('hides a group with nothing in it', async () => {
    draw([draft]);
    await screen.findByText('1. Pyrex bowl');
    expect(
      screen.queryByRole('button', { name: /Archived/ }),
    ).not.toBeInTheDocument();
  });

  it('orders a group newest first', async () => {
    const older = makeItem({
      id: 'a',
      name: 'Older',
      created_at: '2026-02-01T00:00:00Z',
    });
    const newer = makeItem({
      id: 'b',
      name: 'Newer',
      created_at: '2026-03-09T00:00:00Z',
    });
    draw([older, newer]);
    await screen.findByText('1. Older');
    const names = screen.getAllByRole('link').map((el) => el.textContent);
    expect(names[0]).toContain('Newer');
  });

  it('says so when nothing matches', async () => {
    draw([]);
    expect(await screen.findByText('No items match.')).toBeInTheDocument();
  });

  it('shows the numbered title and sale price on the row', async () => {
    draw();
    expect(await screen.findByText('2. Brass lamp')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /Sold/ }));
    const soldRow = screen.getByText('3. Oak chair').closest('a')!;
    expect(
      within(soldRow).getByText(/sold in 21d · \$45\.00/),
    ).toBeInTheDocument();
  });
});

describe('filters', () => {
  it('narrows the list server-side by every filter the API takes', async () => {
    draw();
    await screen.findByText('1. Pyrex bowl');
    await userEvent.type(screen.getByPlaceholderText('Search name…'), 'bowl');
    await waitFor(() =>
      expect(vi.mocked(api.listItems).mock.lastCall?.[0]).toMatchObject({
        query: 'bowl',
      }),
    );

    await userEvent.selectOptions(
      screen.getByDisplayValue('Any status'),
      'listed',
    );
    await waitFor(() =>
      expect(vi.mocked(api.listItems).mock.lastCall?.[0]).toMatchObject({
        query: 'bowl',
        status: 'listed',
      }),
    );

    // Letters and leading zeros are dropped: the API takes a whole number
    // from 1 up.
    await userEvent.type(screen.getByPlaceholderText('Item #'), '02x14');
    await waitFor(() =>
      expect(vi.mocked(api.listItems).mock.lastCall?.[0]).toMatchObject({
        number: '214',
      }),
    );
  });

  it('reports a failed load rather than showing an empty inventory', async () => {
    vi.mocked(api.listItems).mockRejectedValue(new Error('503: down'));
    vi.mocked(api.listSellingPlaces).mockResolvedValue([]);
    vi.mocked(api.listLabels).mockResolvedValue([]);
    render(
      <MemoryRouter>
        <InventoryPage />
      </MemoryRouter>,
    );
    expect(await screen.findByText(/503: down/)).toBeInTheDocument();
  });
});

describe('zero-photo rows', () => {
  it('S-30 renders a placeholder, never a broken image, for a zero-photo row', async () => {
    const bare = makeItem({
      id: 'itm_bare',
      name: 'Bare shelf',
      image_count: 0,
      // The list response carries no cover_image_url for a zero-photo item,
      // which is what makeItem already leaves absent.
    });
    draw([bare]);
    const row = (await screen.findByText('1. Bare shelf')).closest('a')!;
    expect(row.querySelector('img')).toBeNull();
    expect(row.querySelector('svg')).not.toBeNull();
  });

  it('still shows the cover when the API carries one', async () => {
    const shot = makeItem({
      id: 'itm_shot',
      name: 'Shot shelf',
      image_count: 1,
      cover_image_url: 'https://example.test/cover.jpg',
    });
    draw([shot]);
    const row = (await screen.findByText('1. Shot shelf')).closest('a')!;
    expect(row.querySelector('img')).toHaveAttribute(
      'src',
      'https://example.test/cover.jpg',
    );
  });
});

describe('the action sheet', () => {
  it('opens after a 500 ms press and swallows the tap that would navigate', async () => {
    vi.useFakeTimers();
    try {
      draw();
      const row = await vi.waitFor(() => screen.getByText('1. Pyrex bowl'));
      fireEvent.pointerDown(row);
      act(() => void vi.advanceTimersByTime(499));
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
      act(() => void vi.advanceTimersByTime(1));
      expect(screen.getByRole('dialog')).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it('does not open when the press is released early', async () => {
    vi.useFakeTimers();
    try {
      draw();
      const row = await vi.waitFor(() => screen.getByText('1. Pyrex bowl'));
      fireEvent.pointerDown(row);
      fireEvent.pointerUp(row);
      act(() => void vi.advanceTimersByTime(600));
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it('offers a deletable draft List it and Delete, but not Archive', async () => {
    draw();
    const sheet = await openSheet('1. Pyrex bowl');
    expect(
      within(sheet).getByRole('button', { name: 'List it' }),
    ).toBeEnabled();
    expect(
      within(sheet).getByRole('button', { name: 'Delete' }),
    ).toBeInTheDocument();
    expect(
      within(sheet).queryByRole('button', { name: 'Archive' }),
    ).not.toBeInTheDocument();
  });

  it('offers a once-listed draft Archive instead of Delete', async () => {
    draw([makeItem({ ...draft, first_listed_at: '2026-02-01T00:00:00Z' })]);
    const sheet = await openSheet('1. Pyrex bowl');
    expect(
      within(sheet).getByRole('button', { name: 'Archive' }),
    ).toBeInTheDocument();
    expect(
      within(sheet).queryByRole('button', { name: 'Delete' }),
    ).not.toBeInTheDocument();
  });

  it('offers Unlist and Archive on a live listing', async () => {
    draw();
    const sheet = await openSheet('2. Brass lamp');
    expect(
      within(sheet).getByRole('button', { name: 'Unlist' }),
    ).toBeInTheDocument();
    expect(
      within(sheet).getByRole('button', { name: 'Archive' }),
    ).toBeInTheDocument();
  });

  it('offers nothing on a sold item and says why', async () => {
    draw();
    await userEvent.click(await screen.findByRole('button', { name: /Sold/ }));
    const sheet = await openSheet('3. Oak chair');
    expect(within(sheet).queryAllByRole('button')).toHaveLength(1); // the close X
    expect(
      within(sheet).getByText('Sold items stay put. Open it to fix the sale.'),
    ).toBeInTheDocument();
  });

  it('blocks listing a Whatnot item that has no size or weight yet', async () => {
    draw([
      makeItem({ ...draft, selling_places: ['Whatnot'], length: 6, width: 3 }),
    ]);
    const sheet = await openSheet('1. Pyrex bowl');
    expect(
      within(sheet).getByRole('button', { name: 'List it' }),
    ).toBeDisabled();
    expect(
      within(sheet).getByText(
        'Whatnot needs height, weight — open the item to add it.',
      ),
    ).toBeInTheDocument();
  });

  it('blocks listing an item with no selling place, with an explanation', async () => {
    draw([makeItem({ ...draft, selling_place_ids: [] })]);
    const sheet = await openSheet('1. Pyrex bowl');
    expect(
      within(sheet).getByRole('button', { name: 'List it' }),
    ).toBeDisabled();
    expect(
      within(sheet).getByText(
        'Needs a selling place — open the item to pick one.',
      ),
    ).toBeInTheDocument();
  });

  it('sends a plain move straight to the API and reloads the list', async () => {
    draw();
    const sheet = await openSheet('2. Brass lamp');
    await userEvent.click(
      within(sheet).getByRole('button', { name: 'Unlist' }),
    );
    expect(api.updateItem).toHaveBeenCalledWith('itm_active', {
      name: 'Brass lamp',
      status: 'draft',
    });
    await waitFor(() => expect(api.listItems).toHaveBeenCalledTimes(2));
  });

  it('routes listing through the price dialog instead of flipping the status', async () => {
    draw();
    const sheet = await openSheet('1. Pyrex bowl');
    await userEvent.click(
      within(sheet).getByRole('button', { name: 'List it' }),
    );
    expect(api.updateItem).not.toHaveBeenCalled();

    await userEvent.type(await screen.findByLabelText('List price'), '45');
    await userEvent.click(screen.getByRole('button', { name: /^List it$/ }));
    await waitFor(() =>
      expect(api.updateItem).toHaveBeenCalledWith('itm_draft', {
        name: 'Pyrex bowl',
        status: 'listed',
        listing_price_cents: 4500,
      }),
    );
  });

  it('deletes from the sheet and reloads', async () => {
    draw();
    const sheet = await openSheet('1. Pyrex bowl');
    await userEvent.click(
      within(sheet).getByRole('button', { name: 'Delete' }),
    );
    expect(api.deleteItem).toHaveBeenCalledWith('itm_draft');
    await waitFor(() => expect(api.listItems).toHaveBeenCalledTimes(2));
  });

  it('surfaces a refused delete', async () => {
    vi.mocked(api.deleteItem).mockRejectedValue(
      new Error('409: archive it before deleting'),
    );
    draw();
    const sheet = await openSheet('1. Pyrex bowl');
    await userEvent.click(
      within(sheet).getByRole('button', { name: 'Delete' }),
    );
    expect(
      await screen.findByText(/archive it before deleting/),
    ).toBeInTheDocument();
  });
});
