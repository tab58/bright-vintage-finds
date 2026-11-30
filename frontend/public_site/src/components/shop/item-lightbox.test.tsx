import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ItemLightbox } from './item-lightbox';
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

const photo = (id: string, order: number) => ({
  id,
  url: `https://example.test/${id}.jpg`,
  display_order: order,
});

beforeEach(() => {
  vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([]);
  vi.spyOn(console, 'error').mockImplementation(() => {});
});

describe('ItemLightbox', () => {
  it('renders nothing until a piece is selected', () => {
    const { container } = render(
      <ItemLightbox item={null} onClose={vi.fn()} />,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it('shows every public detail the catalog carries', async () => {
    render(
      <ItemLightbox
        item={piece({
          description: 'Patinated brass, rewired',
          category: 'Lighting',
          condition: 'Good',
          listing_price_cents: 4500,
          length: 12,
          labels: ['Glassware', 'Lighting'],
        })}
        onClose={vi.fn()}
      />,
    );
    expect(await screen.findByText('7. Brass lamp')).toBeInTheDocument();
    expect(screen.getByText('Patinated brass, rewired')).toBeInTheDocument();
    expect(screen.getByText('$45')).toBeInTheDocument();
    expect(screen.getByText('12 in')).toBeInTheDocument();
    expect(screen.getByText('Glassware, Lighting')).toBeInTheDocument();
  });

  it('shows the cover first, then swaps in the full set when it arrives', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([
      photo('a', 0),
      photo('b', 1),
    ]);
    render(
      <ItemLightbox
        item={piece({ cover_image_url: 'https://example.test/cover.jpg' })}
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
      'src',
      'https://example.test/cover.jpg',
    );
    await waitFor(() =>
      expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
        'src',
        'https://example.test/a.jpg',
      ),
    );
  });

  it('walks the photos with the arrows and wraps around', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([
      photo('a', 0),
      photo('b', 1),
    ]);
    render(<ItemLightbox item={piece()} onClose={vi.fn()} />);
    await screen.findByRole('button', { name: 'Next photo' });

    await userEvent.click(screen.getByRole('button', { name: 'Next photo' }));
    expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
      'src',
      'https://example.test/b.jpg',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Next photo' }));
    expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
      'src',
      'https://example.test/a.jpg',
    );
    await userEvent.click(
      screen.getByRole('button', { name: 'Previous photo' }),
    );
    expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
      'src',
      'https://example.test/b.jpg',
    );
  });

  it('walks them with the arrow keys too', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([
      photo('a', 0),
      photo('b', 1),
    ]);
    render(<ItemLightbox item={piece()} onClose={vi.fn()} />);
    await screen.findByRole('button', { name: 'Photo 2 of 2' });

    await userEvent.keyboard('{ArrowRight}');
    expect(
      screen.getByRole('button', { name: 'Photo 2 of 2' }),
    ).toHaveAttribute('aria-current', 'true');
    await userEvent.keyboard('{ArrowLeft}');
    expect(
      screen.getByRole('button', { name: 'Photo 1 of 2' }),
    ).toHaveAttribute('aria-current', 'true');
  });

  it('offers no photo navigation for a single picture', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockResolvedValue([
      photo('a', 0),
    ]);
    render(<ItemLightbox item={piece()} onClose={vi.fn()} />);
    await waitFor(() =>
      expect(publicApi.listPublicItemImages).toHaveBeenCalled(),
    );
    expect(
      screen.queryByRole('button', { name: 'Next photo' }),
    ).not.toBeInTheDocument();
  });

  it('says photos could not be loaded instead of showing a broken piece', async () => {
    vi.mocked(publicApi.listPublicItemImages).mockRejectedValue(
      new Error('503'),
    );
    render(<ItemLightbox item={piece()} onClose={vi.fn()} />);
    expect(
      await screen.findByText('Photos could not be loaded.'),
    ).toBeInTheDocument();
  });

  it('points the shopper at the Whatnot shop', async () => {
    render(<ItemLightbox item={piece()} onClose={vi.fn()} />);
    expect(
      await screen.findByRole('link', { name: 'Find it on Whatnot' }),
    ).toHaveAttribute(
      'href',
      'https://www.whatnot.com/user/brightvintagefinds',
    );
  });
});
