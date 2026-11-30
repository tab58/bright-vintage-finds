import { describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import App from './App';
import { makeItem } from '@/test/fixtures';
import * as api from '@/api/client';
import * as publicApi from '@/api/public';

vi.mock('@/api/client');
vi.mock('@/api/public');

async function at(path: string) {
  vi.mocked(publicApi.getPublicFilters).mockResolvedValue({
    categories: [],
    labels: [],
  });
  vi.mocked(publicApi.listPublicItems).mockResolvedValue({ items: [] });
  vi.mocked(api.listItems).mockResolvedValue([]);
  vi.mocked(api.listSellingPlaces).mockResolvedValue([]);
  vi.mocked(api.listLabels).mockResolvedValue([]);
  vi.mocked(api.listItemImages).mockResolvedValue([]);
  vi.mocked(api.getItem).mockResolvedValue(makeItem());
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  );
}

describe('routes', () => {
  it('serves the shop front at /', async () => {
    await at('/');
    expect(screen.getByText('In the shop')).toBeInTheDocument();
  });

  it('serves the inventory list, intake and item pages under /inventory', async () => {
    await at('/inventory');
    expect(
      screen.getByRole('heading', { name: 'Inventory' }),
    ).toBeInTheDocument();
    cleanup();

    await at('/inventory/new');
    expect(
      screen.getByRole('heading', { name: 'New item' }),
    ).toBeInTheDocument();
    cleanup();

    await at('/inventory/item/itm_1');
    expect(
      await screen.findByRole('heading', { name: '1. Pyrex bowl' }),
    ).toBeInTheDocument();
  });
});
