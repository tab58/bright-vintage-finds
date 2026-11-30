// What a confirmed photo delete's outcome means to the UI, decided as a pure
// function so the item page only renders the decision. The API carries no error
// code field, so the branch key is the exact `detail` string; these four
// constants are that contract, and both the branch and its tests read them.
//
// An error is classified from its status and detail. Two shapes reach here:
//  - the real client throws ApiError (api/client.ts), which carries both; and
//  - the repo's test idiom rejects with a plain Error whose message is
//    "<status>: <detail>", which the fallback parses.
// Anything else — a fetch rejection, a timeout, or the Access re-auth throw
// (a request that never reached the origin) — has no status at all and is
// reported as no-response: the client cannot know whether the server acted.
import { ApiError } from '@/api/client';

export const DETAIL_ITEM_NOT_FOUND = 'item not found';
export const DETAIL_PHOTO_NOT_FOUND = 'photo not found';
export const DETAIL_NOT_A_DRAFT =
  'photos can only be deleted while the item is a draft';
export const DETAIL_STALE_PHOTO_SET = "the item's photos changed; try again";

// Six error outcomes (success is the absence of an error, so it is not here).
// The kind is what the caller branches on; retryable marks the two the owner
// may retry by hand — the stale refusal and an unknown-result timeout — and
// everything else must not be silently re-issued.
export type DeleteOutcome =
  | { kind: 'failure'; message: string; retryable: false }
  | { kind: 'photo-not-found'; retryable: false }
  | { kind: 'item-not-found'; retryable: false }
  | { kind: 'not-a-draft'; message: string; retryable: false }
  | { kind: 'stale-photo-set'; message: string; retryable: true }
  | { kind: 'no-response'; message: string; retryable: true };

export type DeleteResult = DeleteOutcome | { kind: 'success' };

// The status and detail of a server answer, or null when the error never
// reached the origin (or is not an error at all).
function answer(e: unknown): { status: number; detail: string } | null {
  if (e instanceof ApiError) return { status: e.status, detail: e.detail };
  if (e instanceof Error) {
    const m = /^(\d{3}): ([\s\S]*)$/.exec(e.message);
    if (m) return { status: Number(m[1]), detail: m[2] };
  }
  return null;
}

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function classifyDeleteError(e: unknown): DeleteOutcome {
  const a = answer(e);
  if (!a) {
    return { kind: 'no-response', message: message(e), retryable: true };
  }
  if (a.status === 404 && a.detail === DETAIL_PHOTO_NOT_FOUND) {
    return { kind: 'photo-not-found', retryable: false };
  }
  if (a.status === 404 && a.detail === DETAIL_ITEM_NOT_FOUND) {
    return { kind: 'item-not-found', retryable: false };
  }
  if (a.status === 409 && a.detail === DETAIL_NOT_A_DRAFT) {
    return { kind: 'not-a-draft', message: a.detail, retryable: false };
  }
  if (a.status === 409 && a.detail === DETAIL_STALE_PHOTO_SET) {
    return { kind: 'stale-photo-set', message: a.detail, retryable: true };
  }
  // Any other answer — a 503/500-class failure, or a 4xx whose detail is not
  // one of the pinned strings — keeps the photo and surfaces the message.
  return { kind: 'failure', message: message(e), retryable: false };
}

// Runs the delete and returns the full outcome, including success. The caller
// passes the call so this module stays free of the API module's import graph.
export async function deletePhotoOutcome(
  del: () => Promise<void>,
): Promise<DeleteResult> {
  try {
    await del();
    return { kind: 'success' };
  } catch (e) {
    return classifyDeleteError(e);
  }
}
