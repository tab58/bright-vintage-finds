import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import HomePage from './Home';
import * as publicApi from '@/api/public';
import { shop } from '@/components/shop/config';

vi.mock('@/api/public');

describe('the shop front', () => {
  it('leads with the shop name, the blurb and both calls to action', async () => {
    vi.mocked(publicApi.getPublicFilters).mockResolvedValue({
      categories: [],
      labels: [],
    });
    vi.mocked(publicApi.listPublicItems).mockResolvedValue({ items: [] });
    render(<HomePage />);

    // The tagline appears in both the masthead and the footer.
    expect(screen.getAllByText(shop.tagline).length).toBeGreaterThan(0);
    expect(screen.getByText(shop.intro)).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: /Watch on Whatnot/ }),
    ).toHaveAttribute('href', shop.whatnot.url);
    expect(
      screen.getByRole('link', { name: `Follow @${shop.whatnot.handle}` }),
    ).toBeInTheDocument();
    expect(
      await screen.findByText(/Nothing matches that just now/),
    ).toBeInTheDocument();
  });
});
