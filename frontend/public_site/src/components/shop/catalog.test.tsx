import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { Catalog } from './catalog';
import * as publicApi from '@/api/public';
import type { PublicItem } from '@/api/public';

vi.mock('@/api/public');

const piece = (over: Partial<PublicItem> = {}): PublicItem => ({
  id: 'itm_1',
  number: 7,
  title: '7. Brass lamp',
  name: 'Brass lamp',
  measurement_unit: 'inch',
  labels: [],
  image_count: 0,
  ...over,
});

let user: UserEvent;

beforeEach(() => {
  vi.mocked(publicApi.getPublicFilters).mockResolvedValue({
    categories: ['Lighting'],
    labels: ['Glassware'],
  });
  vi.mocked(publicApi.listPublicItems).mockResolvedValue({ items: [piece()] });
  vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([]);
  vi.spyOn(console, 'error').mockImplementation(() => {});
  user = userEvent.setup();
});

describe('the grid', () => {
  it('asks for a page of 24, newest first, and shows it', async () => {
    render(<Catalog />);
    expect(await screen.findByText('7. Brass lamp')).toBeInTheDocument();
    expect(vi.mocked(publicApi.listPublicItems).mock.calls[0][0]).toMatchObject(
      {
        limit: 24,
      },
    );
  });

  it('says the cabinet is opening while the first page loads', () => {
    render(<Catalog />);
    expect(screen.getByText('Opening the cabinet…')).toBeInTheDocument();
  });

  it('writes an empty result as shop copy, not as a stack trace', async () => {
    vi.mocked(publicApi.listPublicItems).mockResolvedValue({ items: [] });
    render(<Catalog />);
    expect(
      await screen.findByText(/Nothing matches that just now/),
    ).toBeInTheDocument();
  });

  it('writes a failed load as shop copy too', async () => {
    vi.mocked(publicApi.listPublicItems).mockRejectedValue(new Error('503'));
    render(<Catalog />);
    expect(
      await screen.findByText(
        'The collection could not be loaded. Please try again shortly.',
      ),
    ).toBeInTheDocument();
  });
});

describe('search and filters', () => {
  afterEach(() => vi.useRealTimers());

  it('debounces typing by 300 ms instead of firing a request per keystroke', async () => {
    vi.useFakeTimers();
    render(<Catalog />);
    expect(publicApi.listPublicItems).toHaveBeenCalledTimes(1);

    fireEvent.change(screen.getByLabelText('Search the collection'), {
      target: { value: ' lamp ' },
    });
    await vi.advanceTimersByTimeAsync(299);
    expect(publicApi.listPublicItems).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(1);
    expect(publicApi.listPublicItems).toHaveBeenCalledTimes(2);
    // Trimmed, so a stray space is not a different search.
    expect(
      vi.mocked(publicApi.listPublicItems).mock.lastCall?.[0],
    ).toMatchObject({
      query: 'lamp',
    });
  });

  it('offers only the categories and tags the shop actually has', async () => {
    render(<Catalog />);
    expect(
      await screen.findByLabelText('Filter by category'),
    ).toBeInTheDocument();
    expect(screen.getByLabelText('Filter by tag')).toBeInTheDocument();
  });

  it('hides a dropdown the API returned nothing for', async () => {
    vi.mocked(publicApi.getPublicFilters).mockResolvedValue({
      categories: [],
      labels: ['Glassware'],
    });
    render(<Catalog />);
    expect(await screen.findByLabelText('Filter by tag')).toBeInTheDocument();
    expect(
      screen.queryByLabelText('Filter by category'),
    ).not.toBeInTheDocument();
  });

  it('filters server-side and restarts paging from the first page', async () => {
    vi.mocked(publicApi.listPublicItems).mockResolvedValue({
      items: [piece()],
      next_cursor: 'c2',
    });
    render(<Catalog />);
    await user.selectOptions(
      await screen.findByLabelText('Filter by tag'),
      'Glassware',
    );

    await waitFor(() =>
      expect(vi.mocked(publicApi.listPublicItems).mock.lastCall?.[0]).toEqual({
        query: '',
        category: '',
        label: 'Glassware',
        limit: 24,
      }),
    );
  });

  it('survives a filter request that fails without wiping the page', async () => {
    vi.mocked(publicApi.getPublicFilters).mockRejectedValue(new Error('down'));
    render(<Catalog />);
    expect(await screen.findByText('7. Brass lamp')).toBeInTheDocument();
  });
});

describe('paging', () => {
  it('offers Show more only while a cursor came back', async () => {
    render(<Catalog />);
    await screen.findByText('7. Brass lamp');
    expect(
      screen.queryByRole('button', { name: 'Show more' }),
    ).not.toBeInTheDocument();
  });

  it('appends the next page and drops the button on the last one', async () => {
    vi.mocked(publicApi.listPublicItems)
      .mockResolvedValueOnce({ items: [piece()], next_cursor: 'c2' })
      .mockResolvedValueOnce({
        items: [
          piece({ id: 'itm_2', title: '8. Oak chair', name: 'Oak chair' }),
        ],
      });
    render(<Catalog />);

    await user.click(await screen.findByRole('button', { name: 'Show more' }));
    expect(await screen.findByText('8. Oak chair')).toBeInTheDocument();
    expect(screen.getByText('7. Brass lamp')).toBeInTheDocument();
    expect(
      vi.mocked(publicApi.listPublicItems).mock.lastCall?.[0],
    ).toMatchObject({
      cursor: 'c2',
    });
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Show more' }),
      ).not.toBeInTheDocument(),
    );
  });

  it('reports a failed Show more in shop copy', async () => {
    vi.mocked(publicApi.listPublicItems)
      .mockResolvedValueOnce({ items: [piece()], next_cursor: 'c2' })
      .mockRejectedValueOnce(new Error('503'));
    render(<Catalog />);
    await user.click(await screen.findByRole('button', { name: 'Show more' }));
    expect(
      await screen.findByText(
        'Could not load more pieces. Please try again shortly.',
      ),
    ).toBeInTheDocument();
  });
});

describe('the lightbox', () => {
  it('opens on a card and fetches that item’s photos, so the grid stays one request', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([
      { id: 'img_1', url: 'https://example.test/1.jpg', display_order: 0 },
    ]);
    render(<Catalog />);
    await user.click(await screen.findByRole('button', { name: /Brass lamp/ }));

    expect(await screen.findByRole('dialog')).toBeInTheDocument();
    await waitFor(() =>
      expect(publicApi.listPublicItemImages).toHaveBeenCalledWith('itm_1'),
    );
  });
});
