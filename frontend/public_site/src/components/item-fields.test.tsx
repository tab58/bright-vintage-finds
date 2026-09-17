import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {
  emptyFields,
  fieldsFromItem,
  fieldsToBody,
  ItemFieldCards,
  ItemSummaryCards,
  NotesCard,
} from './item-fields';
import { makeItem } from '@/test/fixtures';

describe('fieldsFromItem', () => {
  it('seeds every field from the loaded item, so a save cannot blank what it did not touch', () => {
    const fields = fieldsFromItem(
      makeItem({
        name: 'Brass lamp',
        acquisition_cost_cents: 1200,
        listing_price_cents: 4500,
        purchased_at: '2026-02-11T09:30:00Z',
        length: 12,
        width: 8,
        measurement_unit: 'cm',
        extra_measurements: 'rim 5in',
        weight_lbs: 3,
        weight_oz: 4.5,
        notes: 'chip on base',
        whatnot_number: '214',
      }),
    );
    expect(fields).toEqual({
      name: 'Brass lamp',
      cost: '12.00',
      listPrice: '45.00',
      purchasedAt: '2026-02-11',
      length: '12',
      width: '8',
      height: '',
      unit: 'cm',
      extraMeasurements: 'rim 5in',
      weightLbs: '3',
      weightOz: '4.5',
      notes: 'chip on base',
      whatnot: '214',
    });
  });

  it('reads absent values as empty boxes, not as zeros', () => {
    expect(fieldsFromItem(makeItem())).toEqual({
      ...emptyFields,
      name: 'Pyrex bowl',
    });
  });
});

describe('fieldsToBody', () => {
  it('trims the name and converts dollars to cents', () => {
    const body = fieldsToBody({
      ...emptyFields,
      name: '  Pyrex bowl ',
      cost: '12.00',
      listPrice: '45.50',
    });
    expect(body.name).toBe('Pyrex bowl');
    expect(body.acquisition_cost_cents).toBe(1200);
    expect(body.listing_price_cents).toBe(4550);
  });

  it('always sends notes and whatnot_number, so an emptied box clears the stored value', () => {
    const body = fieldsToBody({ ...emptyFields, name: 'x' });
    expect(body.notes).toBe('');
    expect(body.whatnot_number).toBe('');
    expect(body.extra_measurements).toBe('');
  });

  it('drops emptied numbers and dates instead — an absent number means "leave it alone"', () => {
    const body = fieldsToBody({ ...emptyFields, name: 'x' });
    expect(body.acquisition_cost_cents).toBeUndefined();
    expect(body.listing_price_cents).toBeUndefined();
    expect(body.purchased_at).toBeUndefined();
    expect(body.length).toBeUndefined();
    expect(body.weight_lbs).toBeUndefined();
    expect(body.weight_oz).toBeUndefined();
  });

  it('sends the measurement unit on every save, defaulting to inches', () => {
    expect(fieldsToBody(emptyFields).measurement_unit).toBe('inch');
    expect(fieldsToBody({ ...emptyFields, unit: 'cm' }).measurement_unit).toBe(
      'cm',
    );
  });

  it('sends a date as an ISO timestamp and dimensions as numbers', () => {
    const body = fieldsToBody({
      ...emptyFields,
      name: 'x',
      purchasedAt: '2026-02-11',
      length: '12.5',
      weightLbs: '3',
      weightOz: '4.5',
    });
    expect(body.purchased_at).toBe('2026-02-11T00:00:00.000Z');
    expect(body.length).toBe(12.5);
    expect(body.weight_lbs).toBe(3);
    expect(body.weight_oz).toBe(4.5);
  });

  it('round-trips an item through the form without changing it', () => {
    const item = makeItem({
      listing_price_cents: 4500,
      length: 12,
      notes: 'chip',
      whatnot_number: '214',
    });
    const body = fieldsToBody(fieldsFromItem(item));
    expect(body).toMatchObject({
      name: item.name,
      listing_price_cents: 4500,
      length: 12,
      notes: 'chip',
      whatnot_number: '214',
    });
  });
});

describe('ItemFieldCards', () => {
  it('edits one field at a time without dropping the others', async () => {
    const onChange = vi.fn();
    render(
      <ItemFieldCards
        value={{ ...emptyFields, name: 'Bowl' }}
        onChange={onChange}
        idPrefix="new"
      />,
    );
    await userEvent.type(screen.getByLabelText(/Whatnot number/), '2');
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Bowl', whatnot: '2' }),
    );
  });

  it('prefixes input ids so intake and the item page can share the form', () => {
    render(
      <ItemFieldCards value={emptyFields} onChange={vi.fn()} idPrefix="item" />,
    );
    expect(screen.getByLabelText(/^Name/)).toHaveAttribute('id', 'item-name');
  });

  it('locks every input when disabled', () => {
    render(<ItemFieldCards value={emptyFields} onChange={vi.fn()} disabled />);
    expect(screen.getByLabelText(/^Name/)).toBeDisabled();
    expect(screen.getByLabelText('Paid')).toBeDisabled();
  });

  it('switches the measurement unit between in and cm', async () => {
    const onChange = vi.fn();
    render(<ItemFieldCards value={emptyFields} onChange={onChange} />);
    await userEvent.click(screen.getByRole('radio', { name: 'Centimeters' }));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ unit: 'cm' }),
    );
  });
});

describe('NotesCard', () => {
  it('edits the note', async () => {
    const onChange = vi.fn();
    render(<NotesCard value={emptyFields} onChange={onChange} />);
    await userEvent.type(screen.getByLabelText('Notes'), 'c');
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ notes: 'c' }),
    );
  });
});

describe('ItemSummaryCards', () => {
  it('reads the same fields back without any inputs', () => {
    render(
      <ItemSummaryCards
        value={{
          ...emptyFields,
          cost: '12.00',
          listPrice: '45.00',
          length: '12',
          width: '8',
          weightLbs: '3',
          weightOz: '4',
        }}
      />,
    );
    expect(screen.getByText('$12.00')).toBeInTheDocument();
    expect(screen.getByText('$45.00')).toBeInTheDocument();
    expect(screen.getByText('12 × 8 in')).toBeInTheDocument();
    expect(screen.getByText('3 lb 4 oz')).toBeInTheDocument();
    expect(screen.queryAllByRole('textbox')).toHaveLength(0);
  });

  it('shows a dash for anything the owner has not filled in', () => {
    render(<ItemSummaryCards value={emptyFields} />);
    expect(screen.getAllByText('—').length).toBeGreaterThan(3);
  });
});
