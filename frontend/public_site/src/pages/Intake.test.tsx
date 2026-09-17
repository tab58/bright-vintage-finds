import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import IntakePage from './Intake';
import * as api from '@/api/client';
import * as upload from '@/components/image-upload';
import { makeImage, makeItem, makeLabel, makePlace } from '@/test/fixtures';

vi.mock('@/api/client');
vi.mock('@/components/image-upload', async (importOriginal) => ({
  ...(await importOriginal<typeof upload>()),
  toUploadableImage: vi.fn(async (f: File) => f),
}));

const place = makePlace({ id: 'pl_1', name: 'Whatnot' });

function draw() {
  vi.mocked(api.listSellingPlaces).mockResolvedValue([place]);
  vi.mocked(api.listLabels).mockResolvedValue([makeLabel({ id: 'lb_1' })]);
  render(
    <MemoryRouter initialEntries={['/inventory/new']}>
      <Routes>
        <Route path="/inventory/new" element={<IntakePage />} />
        <Route path="/inventory/item/:id" element={<p>the item page</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

const jpeg = (name = 'bowl.jpg') =>
  new File(['x'], name, { type: 'image/jpeg' });
const library = () =>
  document.querySelector('input[multiple]') as HTMLInputElement;

beforeEach(() => {
  vi.mocked(api.createItem).mockResolvedValue(makeItem({ id: 'itm_new' }));
  vi.mocked(api.uploadImage).mockResolvedValue(makeImage());
  vi.mocked(api.createSellingPlace).mockResolvedValue(
    makePlace({ id: 'pl_9', name: 'Flea market' }),
  );
  vi.mocked(api.createLabel).mockResolvedValue(
    makeLabel({ id: 'lb_9', name: 'Lighting' }),
  );
});

describe('saving', () => {
  it('refuses to save without a name — the one field intake insists on', async () => {
    draw();
    await userEvent.click(
      await screen.findByRole('button', { name: /Save & add another/ }),
    );
    expect(await screen.findByText('Name is required')).toBeInTheDocument();
    expect(api.createItem).not.toHaveBeenCalled();
  });

  it('creates the item as a draft with the ticked places and labels', async () => {
    draw();
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.click(screen.getByRole('button', { name: 'Whatnot' }));
    await userEvent.click(screen.getByRole('button', { name: 'Glassware' }));
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    await waitFor(() =>
      expect(api.createItem).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Pyrex bowl',
          selling_place_ids: ['pl_1'],
          label_ids: ['lb_1'],
        }),
      ),
    );
    // No status: the API defaults it to draft.
    expect(vi.mocked(api.createItem).mock.calls[0][0].status).toBeUndefined();
  });

  it('clears the form but keeps places and labels ticked for the next item in the pile', async () => {
    draw();
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.type(screen.getByLabelText('Paid'), '12');
    await userEvent.click(screen.getByRole('button', { name: 'Whatnot' }));
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    await waitFor(() => expect(screen.getByLabelText(/^Name/)).toHaveValue(''));
    expect(screen.getByLabelText('Paid')).toHaveValue('');
    expect(screen.getByRole('button', { name: 'Whatnot' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('counts the batch and offers the item just saved', async () => {
    draw();
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    expect(await screen.findByText('1 saved this session')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(await screen.findByText('the item page')).toBeInTheDocument();
  });

  it('surfaces a failed create and stays on the form', async () => {
    draw();
    vi.mocked(api.createItem).mockRejectedValue(
      new Error('400: name is required'),
    );
    await userEvent.type(await screen.findByLabelText(/^Name/), 'x');
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );
    expect(
      await screen.findByText(/400: name is required/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(/^Name/)).toHaveValue('x');
  });
});

describe('photos', () => {
  it('converts a picture as it is staged, not at save time', async () => {
    draw();
    await screen.findByRole('heading', { name: 'New item' });
    await userEvent.upload(library(), jpeg());
    expect(upload.toUploadableImage).toHaveBeenCalled();
    expect(await screen.findByText('1 staged')).toBeInTheDocument();
  });

  it('reports a picture that cannot be used while the item is still on screen', async () => {
    vi.mocked(upload.toUploadableImage).mockRejectedValueOnce(
      new Error('"IMG_1.heic" is not a JPEG, PNG or WebP'),
    );
    draw();
    await screen.findByRole('heading', { name: 'New item' });
    await userEvent.upload(library(), jpeg('IMG_1.heic'));
    expect(
      await screen.findByText(/is not a JPEG, PNG or WebP/),
    ).toBeInTheDocument();
    expect(api.createItem).not.toHaveBeenCalled();
  });

  it('drops a staged photo again', async () => {
    draw();
    await screen.findByRole('heading', { name: 'New item' });
    await userEvent.upload(library(), jpeg());
    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove photo' }),
    );
    expect(screen.queryByText('1 staged')).not.toBeInTheDocument();
  });

  it('uploads the staged photos after the item exists, one at a time', async () => {
    draw();
    await userEvent.upload(library(), [jpeg('a.jpg'), jpeg('b.jpg')]);
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    await waitFor(() => expect(api.uploadImage).toHaveBeenCalledTimes(2));
    expect(vi.mocked(api.uploadImage).mock.calls.map(([id]) => id)).toEqual([
      'itm_new',
      'itm_new',
    ]);
  });

  it('keeps the saved item when a photo fails, and names the file', async () => {
    draw();
    vi.mocked(api.uploadImage).mockRejectedValue(new Error('422: unsupported'));
    await userEvent.upload(library(), jpeg('bowl.jpg'));
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    expect(
      await screen.findByText(
        'Item saved, but "bowl.jpg" is not a JPEG, PNG or WebP — iPhone HEIC photos need converting first.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByText('1 saved this session')).toBeInTheDocument();
  });

  it('reports any other upload failure without losing the item', async () => {
    draw();
    vi.mocked(api.uploadImage).mockRejectedValue(
      new Error('503: storage down'),
    );
    await userEvent.upload(library(), jpeg());
    await userEvent.type(await screen.findByLabelText(/^Name/), 'Pyrex bowl');
    await userEvent.click(
      screen.getByRole('button', { name: /Save & add another/ }),
    );

    expect(
      await screen.findByText(/Item saved, but a photo failed to upload/),
    ).toBeInTheDocument();
  });

  it('asks the picker for the three types the API takes, not image/*', async () => {
    draw();
    await screen.findByRole('heading', { name: 'New item' });
    expect(library()).toHaveAttribute(
      'accept',
      'image/jpeg,image/png,image/webp',
    );
    expect(document.querySelector('input[capture]')).toHaveAttribute(
      'capture',
      'environment',
    );
  });
});

describe('places and labels', () => {
  it('creates one inline and ticks it straight away', async () => {
    draw();
    await screen.findByRole('heading', { name: 'New item' });
    await userEvent.type(
      screen.getByPlaceholderText('Add place…'),
      'Flea market{Enter}',
    );
    await waitFor(() =>
      expect(api.createSellingPlace).toHaveBeenCalledWith('Flea market'),
    );
    expect(
      await screen.findByRole('button', { name: 'Flea market' }),
    ).toHaveAttribute('aria-pressed', 'true');

    await userEvent.type(
      screen.getByPlaceholderText('Add label…'),
      'Lighting{Enter}',
    );
    await waitFor(() =>
      expect(api.createLabel).toHaveBeenCalledWith('Lighting'),
    );
  });
});
