import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ListItDialog } from './list-it-dialog';

function open(props: Partial<Parameters<typeof ListItDialog>[0]> = {}) {
  const onConfirm = vi.fn().mockResolvedValue(undefined);
  render(
    <ListItDialog
      open
      onOpenChange={vi.fn()}
      itemName="Pyrex bowl"
      onConfirm={onConfirm}
      {...props}
    />,
  );
  return {
    onConfirm,
    price: () => screen.getByLabelText('List price'),
    confirm: () => screen.getByRole('button', { name: /List it/ }),
  };
}

describe('ListItDialog', () => {
  it('will not list an item without a price — a listed item is on the shop front at once', async () => {
    const { price, confirm, onConfirm } = open();
    expect(price()).toHaveValue('');
    expect(confirm()).toBeDisabled();

    await userEvent.type(price(), '0');
    expect(confirm()).toBeDisabled();
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it('prefills the stored price, for a relist or a price typed at intake', () => {
    const { price } = open({ defaultPriceCents: 4500 });
    expect(price()).toHaveValue('45.00');
  });

  it('sends the price in cents', async () => {
    const { price, confirm, onConfirm } = open();
    await userEvent.type(price(), '45.50');
    await userEvent.click(confirm());
    expect(onConfirm).toHaveBeenCalledWith(4550);
  });

  it('names the item, so listing from the long-press sheet cannot price the wrong one', () => {
    open({ itemName: 'Brass lamp' });
    expect(screen.getByText(/Brass lamp/)).toBeInTheDocument();
  });

  it('shows a failed listing instead of pretending it worked', async () => {
    const onConfirm = vi.fn().mockRejectedValue(new Error('409: nope'));
    const { price, confirm } = open({ onConfirm });
    await userEvent.type(price(), '45');
    await userEvent.click(confirm());
    expect(await screen.findByText(/409: nope/)).toBeInTheDocument();
  });
});
