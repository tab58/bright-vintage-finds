import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ItemCard } from './item-card';
import type { PublicItem } from '@/api/public';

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

describe('ItemCard', () => {
  it('shows the cover, the name and the price', () => {
    render(
      <ItemCard
        item={piece({
          listing_price_cents: 4500,
          cover_image_url: 'https://example.test/1.jpg',
        })}
        onOpen={vi.fn()}
      />,
    );
    expect(screen.getByRole('img', { name: 'Brass lamp' })).toHaveAttribute(
      'src',
      'https://example.test/1.jpg',
    );
    expect(screen.getByText('$45')).toBeInTheDocument();
  });

  it('says "Ask for price" rather than showing nothing when a piece has no price', () => {
    render(<ItemCard item={piece()} onOpen={vi.fn()} />);
    expect(screen.getByText('Ask for price')).toBeInTheDocument();
  });

  it('captions with category and condition when the API carries them', () => {
    render(
      <ItemCard
        item={piece({ category: 'Lighting', condition: 'Good' })}
        onOpen={vi.fn()}
      />,
    );
    expect(screen.getByText('Lighting · Good')).toBeInTheDocument();
  });

  it('S-31 renders the ImageOff placeholder for a listed item with no photos', () => {
    const { container } = render(<ItemCard item={piece()} onOpen={vi.fn()} />);
    // No <img> at all: a zero-photo card shows the placeholder, not a broken
    // image with an empty src.
    expect(screen.queryByRole('img')).not.toBeInTheDocument();
    expect(container.querySelector('svg')).not.toBeNull();
  });

  it('opens the lightbox for its own piece', async () => {
    const onOpen = vi.fn();
    const item = piece();
    render(<ItemCard item={item} onOpen={onOpen} />);
    await userEvent.click(screen.getByRole('button'));
    expect(onOpen).toHaveBeenCalledWith(item);
  });
});
