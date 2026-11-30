import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import {
  classifyDeleteError,
  deletePhotoOutcome,
  DETAIL_ITEM_NOT_FOUND,
  DETAIL_NOT_A_DRAFT,
  DETAIL_PHOTO_NOT_FOUND,
  DETAIL_STALE_PHOTO_SET,
} from './photo-delete';

// The real client's error shape: status + detail carried on the instance.
const api = (status: number, detail: string) => new ApiError(status, detail);

// The repo's mocking idiom: a plain Error whose message is "status: detail".
const plain = (status: number, detail: string) =>
  new Error(`${status}: ${detail}`);

describe('classifyDeleteError — the six outcomes', () => {
  it('a 503 is a failure: surfaces the API message and is not retried (S-4)', () => {
    const out = classifyDeleteError(
      api(503, 'object storage is not configured'),
    );
    expect(out).toMatchObject({
      kind: 'failure',
      retryable: false,
      message: expect.stringContaining('object storage is not configured'),
    });
  });

  it('a 500-class row failure is a failure, not a success (S-4)', () => {
    const out = classifyDeleteError(api(500, 'unexpected error occurred'));
    expect(out.kind).toBe('failure');
  });

  it('a 404 with the photo detail removes the stale photo, no retry (S-4a, S-2a)', () => {
    expect(classifyDeleteError(api(404, DETAIL_PHOTO_NOT_FOUND))).toEqual({
      kind: 'photo-not-found',
      retryable: false,
    });
  });

  it('a 404 with the item detail leaves the item surface, no retry (S-4c)', () => {
    expect(classifyDeleteError(api(404, DETAIL_ITEM_NOT_FOUND))).toEqual({
      kind: 'item-not-found',
      retryable: false,
    });
  });

  it('a 409 with the draft-only detail drops the affordance, no retry (S-4b)', () => {
    expect(classifyDeleteError(api(409, DETAIL_NOT_A_DRAFT))).toEqual({
      kind: 'not-a-draft',
      message: DETAIL_NOT_A_DRAFT,
      retryable: false,
    });
  });

  it('a 409 with the stale detail is retryable (S-37)', () => {
    expect(classifyDeleteError(api(409, DETAIL_STALE_PHOTO_SET))).toEqual({
      kind: 'stale-photo-set',
      message: DETAIL_STALE_PHOTO_SET,
      retryable: true,
    });
  });

  it('a rejected fetch (no response at all) is unknown-result with a retry (S-4d)', () => {
    expect(classifyDeleteError(new TypeError('Failed to fetch'))).toEqual({
      kind: 'no-response',
      message: 'Failed to fetch',
      retryable: true,
    });
  });

  it('the Access re-auth throw has no status, so it is unknown-result too', () => {
    const out = classifyDeleteError(
      new Error('Session expired — reload to sign in again.'),
    );
    expect(out.kind).toBe('no-response');
  });
});

describe('the pinned detail strings are load-bearing', () => {
  it('a different 404 detail does not select the not-found branches', () => {
    for (const detail of [
      'item not founds',
      'no such item',
      'Photo not found',
    ]) {
      expect(classifyDeleteError(api(404, detail)).kind).toBe('failure');
    }
  });

  it('a different 409 detail does not select the stale branch and is not retryable', () => {
    const out = classifyDeleteError(api(409, 'photos changed'));
    expect(out.kind).toBe('failure');
    expect(out.retryable).toBe(false);
  });

  it('the detail strings match the API contract exactly', () => {
    expect(DETAIL_ITEM_NOT_FOUND).toBe('item not found');
    expect(DETAIL_PHOTO_NOT_FOUND).toBe('photo not found');
    expect(DETAIL_NOT_A_DRAFT).toBe(
      'photos can only be deleted while the item is a draft',
    );
    // ASCII apostrophe, not a typographic one.
    expect(DETAIL_STALE_PHOTO_SET).toBe("the item's photos changed; try again");
    expect(DETAIL_STALE_PHOTO_SET).not.toContain('\u2019');
  });
});

describe('the repo’s plain-Error mocking idiom classifies the same way', () => {
  it.each([
    [404, DETAIL_PHOTO_NOT_FOUND, 'photo-not-found'],
    [404, DETAIL_ITEM_NOT_FOUND, 'item-not-found'],
    [409, DETAIL_NOT_A_DRAFT, 'not-a-draft'],
    [409, DETAIL_STALE_PHOTO_SET, 'stale-photo-set'],
    [503, 'storage down', 'failure'],
  ])('a plain Error("%i: %s") reads as %s', (status, detail, kind) => {
    expect(classifyDeleteError(plain(status, detail)).kind).toBe(kind);
  });

  it('a detail that itself contains a colon is kept whole', () => {
    const out = classifyDeleteError(plain(500, 'sold at: the flea market'));
    expect(out).toMatchObject({
      kind: 'failure',
      message: '500: sold at: the flea market',
    });
  });
});

// The client-layer analogue of the "same answer on every repeated read"
// property the spec states for the cover (I-2, owned at the backend by T5): the
// branch must be a function of the error alone, so the same error classifies
// identically however many times it is classified. No seeded randomness is
// needed — the input space is finite — so this enumerates it exhaustively.
describe('classification is deterministic and total over the error partitions', () => {
  const KINDS = [
    'failure',
    'photo-not-found',
    'item-not-found',
    'not-a-draft',
    'stale-photo-set',
    'no-response',
  ];

  const cases: [number, string][] = [
    [404, DETAIL_PHOTO_NOT_FOUND],
    [404, DETAIL_ITEM_NOT_FOUND],
    [409, DETAIL_NOT_A_DRAFT],
    [409, DETAIL_STALE_PHOTO_SET],
    [503, 'object storage is not configured'],
    [500, 'unexpected error occurred'],
    [409, 'some other conflict'],
    [404, 'some other missing thing'],
  ];

  it('the same error classifies to the same kind every time', () => {
    for (const [status, detail] of cases) {
      const first = classifyDeleteError(api(status, detail));
      const second = classifyDeleteError(api(status, detail));
      expect(second).toEqual(first);
    }
  });

  it('every answer with a status lands on one of the six kinds, never a throw', () => {
    for (const [status, detail] of cases) {
      expect(KINDS).toContain(classifyDeleteError(api(status, detail)).kind);
    }
    for (const status of [400, 403, 404, 409, 413, 499, 500, 502, 503, 504]) {
      expect(KINDS).toContain(classifyDeleteError(api(status, 'x')).kind);
    }
    expect(KINDS).toContain(classifyDeleteError(new TypeError('x')).kind);
  });

  it('the real ApiError shape and the plain-Error idiom agree on every case', () => {
    for (const [status, detail] of cases) {
      expect(classifyDeleteError(plain(status, detail))).toEqual(
        classifyDeleteError(api(status, detail)),
      );
    }
  });
});

describe('deletePhotoOutcome — success and the error path', () => {
  it('a resolved call is success', async () => {
    await expect(deletePhotoOutcome(async () => {})).resolves.toEqual({
      kind: 'success',
    });
  });

  it('a rejected call is classified rather than thrown', async () => {
    const out = await deletePhotoOutcome(async () => {
      throw api(409, DETAIL_NOT_A_DRAFT);
    });
    expect(out.kind).toBe('not-a-draft');
  });

  it('success is the absence of an error, never an error outcome', async () => {
    for (const [status, detail] of [
      [503, 'object storage is not configured'],
      [500, 'unexpected error occurred'],
      [404, DETAIL_PHOTO_NOT_FOUND],
      [404, DETAIL_ITEM_NOT_FOUND],
      [409, DETAIL_NOT_A_DRAFT],
      [409, DETAIL_STALE_PHOTO_SET],
    ] as [number, string][]) {
      const out = await deletePhotoOutcome(async () => {
        throw api(status, detail);
      });
      expect(out.kind).not.toBe('success');
    }
  });
});

// S-4's When partitions the failure by class: a 503 (storage unavailable, or the
// object delete failing) or a 500-class row failure. Both keep P in the strip
// and surface a message; neither is silent and neither is retried.
describe('S-4 a 503/500-class failure keeps the photo and surfaces it', () => {
  it.each([
    [503, 'object storage is not configured'],
    [503, 'the object could not be deleted'],
    [500, 'unexpected error occurred'],
  ])('a %i answer is a failure carrying the API detail', (status, detail) => {
    const out = classifyDeleteError(api(status, detail));
    expect(out).toMatchObject({
      kind: 'failure',
      retryable: false,
      message: expect.stringContaining(detail),
    });
  });
});

// Which outcomes tell the UI to keep the photo (nothing was removed) versus to
// drop it from the strip (the server says it is already gone). Derived from the
// spec's Thens, not from the classifier's branches: S-4/S-4b/S-4d/S-37 keep P,
// S-4a/S-2a remove it, S-4c leaves the surface entirely.
describe('the outcome decides whether the photo is kept, and only photo-not-found removes it', () => {
  const keeps = [
    api(503, 'storage down'),
    api(500, 'boom'),
    api(409, DETAIL_NOT_A_DRAFT),
    api(409, DETAIL_STALE_PHOTO_SET),
    new TypeError('Failed to fetch'),
  ];
  const removes = [api(404, DETAIL_PHOTO_NOT_FOUND)];

  it.each(keeps.map((e, i) => [i, e] as const))(
    'outcome #%i keeps the photo',
    (_i, error) => {
      expect(classifyDeleteError(error).kind).not.toBe('photo-not-found');
    },
  );

  it('a 404 photo-not-found is the one outcome that drops the stale photo', () => {
    for (const error of removes) {
      expect(classifyDeleteError(error).kind).toBe('photo-not-found');
    }
  });

  it('a 404 item-not-found leaves the surface rather than keeping a strip', () => {
    expect(classifyDeleteError(api(404, DETAIL_ITEM_NOT_FOUND)).kind).toBe(
      'item-not-found',
    );
  });
});

// The classifier is a decision, not an action: it must not mutate the error it
// was handed and must not itself re-issue anything. The one place a request can
// be repeated is deletePhotoOutcome, and only where the call is invoked.
describe('classification performs no action of its own', () => {
  it('leaves the thrown error object unmutated', () => {
    const err = api(409, DETAIL_STALE_PHOTO_SET) as ApiError & {
      status: number;
      detail: string;
    };
    const snapshot = {
      status: err.status,
      detail: err.detail,
      message: err.message,
    };
    classifyDeleteError(err);
    expect({
      status: err.status,
      detail: err.detail,
      message: err.message,
    }).toEqual(snapshot);
  });

  it('deletePhotoOutcome calls the delete exactly once, whatever the outcome', async () => {
    const ok = vi.fn(async () => {});
    await deletePhotoOutcome(ok);
    expect(ok).toHaveBeenCalledTimes(1);

    for (const error of [
      api(409, DETAIL_STALE_PHOTO_SET),
      api(404, DETAIL_PHOTO_NOT_FOUND),
      api(503, 'storage down'),
      new TypeError('Failed to fetch'),
    ]) {
      const del = vi.fn(async () => {
        throw error;
      });
      await deletePhotoOutcome(del);
      expect(del).toHaveBeenCalledTimes(1);
    }
  });
});
