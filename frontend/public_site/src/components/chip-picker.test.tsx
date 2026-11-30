import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ChipPicker } from './chip-picker';

const rows = [
  { id: 'pl_1', name: 'Whatnot' },
  { id: 'pl_2', name: 'Local store' },
];

function setup(props: Partial<Parameters<typeof ChipPicker>[0]> = {}) {
  const onToggle = vi.fn();
  const onAdd = vi.fn().mockResolvedValue(undefined);
  render(
    <ChipPicker
      title="Selling places"
      hint="Pick at least one to list it"
      rows={rows}
      checked={new Set<string>()}
      onToggle={onToggle}
      onAdd={onAdd}
      addPlaceholder="Add place…"
      {...props}
    />,
  );
  return { onToggle, onAdd };
}

describe('ChipPicker', () => {
  it('ticks and unticks a row', async () => {
    const { onToggle } = setup({ checked: new Set(['pl_1']) });
    expect(screen.getByRole('button', { name: 'Whatnot' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Local store' }));
    expect(onToggle).toHaveBeenCalledWith('pl_2');
  });

  it('adds a place inline, from the button or the Enter key', async () => {
    const { onAdd } = setup();
    const input = screen.getByPlaceholderText('Add place…');
    await userEvent.type(input, 'Flea market');
    await userEvent.click(screen.getByRole('button', { name: 'Add place…' }));
    expect(onAdd).toHaveBeenCalledWith('Flea market');
    expect(input).toHaveValue('');

    await userEvent.type(input, 'Mercari{Enter}');
    expect(onAdd).toHaveBeenLastCalledWith('Mercari');
  });

  it('ignores a blank or whitespace-only name', async () => {
    const { onAdd } = setup();
    await userEvent.type(
      screen.getByPlaceholderText('Add place…'),
      '   {Enter}',
    );
    expect(onAdd).not.toHaveBeenCalled();
  });

  it('on a locked item shows only what it has, with no way to change it', () => {
    setup({ disabled: true, checked: new Set(['pl_1']) });
    expect(screen.getByRole('button', { name: 'Whatnot' })).toBeDisabled();
    expect(
      screen.queryByRole('button', { name: 'Local store' }),
    ).not.toBeInTheDocument();
    expect(screen.queryByPlaceholderText('Add place…')).not.toBeInTheDocument();
  });

  it('shows a dash when a locked item has none', () => {
    setup({ disabled: true });
    expect(screen.getByText('—')).toBeInTheDocument();
  });
});
