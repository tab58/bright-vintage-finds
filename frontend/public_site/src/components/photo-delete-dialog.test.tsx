import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { PhotoDeleteDialog } from './photo-delete-dialog';

function open(props: Partial<Parameters<typeof PhotoDeleteDialog>[0]> = {}) {
  const onConfirm = vi.fn().mockResolvedValue(undefined);
  const onOpenChange = vi.fn();
  render(
    <PhotoDeleteDialog
      open
      onOpenChange={onOpenChange}
      itemName="Pyrex bowl"
      onConfirm={onConfirm}
      {...props}
    />,
  );
  return {
    onConfirm,
    onOpenChange,
    confirm: () => screen.getByRole('button', { name: 'Delete photo' }),
    cancel: () => screen.getByRole('button', { name: 'Cancel' }),
  };
}

describe('PhotoDeleteDialog', () => {
  it('names the item, so a captured id cannot be sent for the wrong one', () => {
    open({ itemName: 'Brass lamp' });
    expect(screen.getByText(/Brass lamp/)).toBeInTheDocument();
  });

  it('deletes nothing until the confirm button is pressed (S-1)', async () => {
    const { onConfirm, confirm } = open();
    expect(onConfirm).not.toHaveBeenCalled();
    await userEvent.click(confirm());
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it('Cancel closes the dialog and deletes nothing (S-2)', async () => {
    const { onConfirm, onOpenChange, cancel } = open();
    await userEvent.click(cancel());
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('Escape closes the dialog and deletes nothing (S-2)', async () => {
    const { onConfirm, onOpenChange } = open();
    await userEvent.keyboard('{Escape}');
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('a backdrop click closes the dialog and deletes nothing (S-2)', async () => {
    const { onConfirm, onOpenChange } = open();
    const overlay = document.querySelector('[data-slot="dialog-overlay"]')!;
    await userEvent.click(overlay);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('unmounting mid-flow (navigating away) deletes nothing (S-2)', async () => {
    const onConfirm = vi.fn().mockResolvedValue(undefined);
    const { unmount } = render(
      <PhotoDeleteDialog
        open
        onOpenChange={vi.fn()}
        itemName="Pyrex bowl"
        onConfirm={onConfirm}
      />,
    );
    unmount();
    expect(onConfirm).not.toHaveBeenCalled();
  });
});
