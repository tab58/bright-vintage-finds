import { describe, expect, it } from 'vitest';
import {
  canAddPhotos,
  canDelete,
  canDeletePhoto,
  canList,
  canPushToWhatnot,
  missingForWhatnot,
  isReadOnly,
  MOVES,
  sheetMoves,
  STATUS_LABEL,
} from './rules';
import { makeItem } from '@/test/fixtures';
import type { Item } from '@/api/client';

describe('isReadOnly', () => {
  it('locks sold and archived items, leaves draft and listed editable', () => {
    expect(isReadOnly(makeItem({ status: 'sold' }))).toBe(true);
    expect(isReadOnly(makeItem({ status: 'archived' }))).toBe(true);
    expect(isReadOnly(makeItem({ status: 'draft' }))).toBe(false);
    expect(isReadOnly(makeItem({ status: 'listed' }))).toBe(false);
  });
});

describe('canAddPhotos', () => {
  it('allows photos only while the item is a draft', () => {
    expect(canAddPhotos(makeItem({ status: 'draft' }))).toBe(true);
    for (const status of ['listed', 'sold', 'archived'] as const) {
      expect(canAddPhotos(makeItem({ status }))).toBe(false);
    }
  });
});

describe('canDelete', () => {
  it('allows a never-listed draft', () => {
    expect(canDelete(makeItem({ status: 'draft' }))).toBe(true);
  });

  it('refuses a draft that was listed once — it has to be archived first', () => {
    expect(
      canDelete(
        makeItem({ status: 'draft', first_listed_at: '2026-03-01T00:00:00Z' }),
      ),
    ).toBe(false);
  });

  it('allows anything archived, even one that was listed and sold', () => {
    expect(
      canDelete(
        makeItem({
          status: 'archived',
          first_listed_at: '2026-03-01T00:00:00Z',
        }),
      ),
    ).toBe(true);
  });

  it('never allows a live listing or a sale', () => {
    expect(canDelete(makeItem({ status: 'listed' }))).toBe(false);
    expect(canDelete(makeItem({ status: 'sold' }))).toBe(false);
  });
});

describe('canDeletePhoto', () => {
  it('allows a photo delete only while the item is a draft', () => {
    expect(canDeletePhoto(makeItem({ status: 'draft' }))).toBe(true);
    for (const status of ['listed', 'sold', 'archived'] as const) {
      expect(canDeletePhoto(makeItem({ status }))).toBe(false);
    }
  });

  it('allows an ever-listed draft, where canDelete refuses — the S-8 discriminator', () => {
    const item = makeItem({
      status: 'draft',
      first_listed_at: '2026-02-01T00:00:00Z',
    });
    expect(canDeletePhoto(item)).toBe(true);
    expect(canDelete(item)).toBe(false);
  });
});

describe('canList', () => {
  it('needs at least one selling place, from a ticked set or the stored ids', () => {
    expect(canList(new Set<string>())).toBe(false);
    expect(canList(new Set(['pl_1']))).toBe(true);
    expect(canList([])).toBe(false);
    expect(canList(['pl_1'])).toBe(true);
  });
});

describe('MOVES', () => {
  it('offers the flow moves per status, and nothing on a sold item', () => {
    expect(MOVES.draft.map((m) => m.to)).toEqual(['listed', 'archived']);
    expect(MOVES.listed.map((m) => m.to)).toEqual(['draft', 'archived']);
    expect(MOVES.sold).toEqual([]);
    expect(MOVES.archived.map((m) => m.to)).toEqual(['draft']);
  });

  it('labels `listed` as "Active" for the owner without renaming the API value', () => {
    expect(STATUS_LABEL.listed).toBe('Active');
    expect(STATUS_LABEL).toMatchObject({
      draft: 'Draft',
      sold: 'Sold',
      archived: 'Archived',
    });
  });
});

describe('sheetMoves', () => {
  it('drops Archive from a deletable draft — Delete is the same disposal, one step shorter', () => {
    expect(sheetMoves(makeItem({ status: 'draft' })).map((m) => m.to)).toEqual([
      'listed',
    ]);
  });

  it('keeps Archive on a once-listed draft, which cannot be deleted yet', () => {
    const item = makeItem({
      status: 'draft',
      first_listed_at: '2026-03-01T00:00:00Z',
    });
    expect(sheetMoves(item).map((m) => m.to)).toEqual(['listed', 'archived']);
  });

  it('keeps every move on a live listing and offers restore on an archived one', () => {
    expect(sheetMoves(makeItem({ status: 'listed' })).map((m) => m.to)).toEqual(
      ['draft', 'archived'],
    );
    expect(
      sheetMoves(makeItem({ status: 'archived' })).map((m) => m.label),
    ).toEqual(['Restore to draft']);
  });
});

describe('missingForWhatnot', () => {
  it('asks for nothing when the item is not offered on Whatnot', () => {
    expect(missingForWhatnot(makeItem(), ['Local store'])).toEqual([]);
    expect(missingForWhatnot(makeItem(), [])).toEqual([]);
  });

  it('asks only for a weight; dimensions are optional', () => {
    expect(missingForWhatnot(makeItem(), ['Whatnot'])).toEqual(['weight']);
    expect(
      missingForWhatnot(makeItem({ length: 6, width: 3, height: 4 }), [
        'Whatnot',
      ]),
    ).toEqual(['weight']);
    expect(missingForWhatnot(makeItem({ weight_oz: 0 }), ['Whatnot'])).toEqual([
      'weight',
    ]);
  });

  it('takes pounds or ounces as a weight, with no dimensions at all', () => {
    expect(missingForWhatnot(makeItem({ weight_oz: 8 }), ['Whatnot'])).toEqual(
      [],
    );
    expect(
      missingForWhatnot(makeItem({ weight_lbs: 2 }), [
        'Local store',
        'Whatnot',
      ]),
    ).toEqual([]);
  });
});

describe('canPushToWhatnot', () => {
  const listed: Partial<Item> = {
    status: 'listed',
    selling_places: ['Whatnot'],
  };

  it('offers a push for a listed Whatnot item that is not synced', () => {
    expect(canPushToWhatnot(makeItem(listed))).toBe(true);
    for (const status of ['pending', 'failed'] as const) {
      expect(
        canPushToWhatnot(makeItem({ ...listed, whatnot: { status } })),
      ).toBe(true);
    }
  });

  it('offers none once synced, off Whatnot, or not listed', () => {
    expect(
      canPushToWhatnot(makeItem({ ...listed, whatnot: { status: 'synced' } })),
    ).toBe(false);
    expect(
      canPushToWhatnot(
        makeItem({ ...listed, selling_places: ['Local store'] }),
      ),
    ).toBe(false);
    for (const status of ['draft', 'sold', 'archived'] as const) {
      expect(canPushToWhatnot(makeItem({ ...listed, status }))).toBe(false);
    }
  });
});
