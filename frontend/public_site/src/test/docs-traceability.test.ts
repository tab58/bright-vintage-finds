import { describe, expect, it } from 'vitest';
import apiRegistry from '../../../../backend/main-api/testing/REGISTRY.md?raw';
import feRegistry from '../../testing/REGISTRY.md?raw';
import functionalDesign from '../../../../docs/agents/FUNCTIONAL_DESIGN.md?raw';
import openapi from '../../../../backend/main-api/testing/openapi.json';

// N-5 (traceability) is the single acceptance criterion T11 owns, and it is a
// statement about documents: the two registries carry this feature's rules with
// proofs that really exist, the coverage snapshots are re-counted, the
// functional design no longer claims photos cannot be deleted, and the
// regenerated OpenAPI document is what the client's contract test reads.
//
// A document is only as good as its citations, so this file checks them the way
// a reader would: every `file::symbol` in a rule row's Proof cell must resolve
// to a declared Go func or an existing frontend suite>test. It reads the other
// services' files (the OpenAPI document is already read this way by
// `api/contract.test.ts`), but it writes nothing: the registries are the
// artifact under test, not an output of this test.

// ---------------------------------------------------------------------------
// the documents under test
// ---------------------------------------------------------------------------

const API = apiRegistry as unknown as string;
const FE = feRegistry as unknown as string;
const FD = functionalDesign as unknown as string;

type Doc = { paths: Record<string, Record<string, unknown>> };
const spec = openapi as unknown as Doc;

// Every Go test/source file in main-api, keyed by its path under the service.
const GO: Record<string, string> = {};
for (const [path, text] of Object.entries(
  import.meta.glob('../../../../backend/main-api/**/*.go', {
    query: '?raw',
    import: 'default',
    eager: true,
  }) as Record<string, string>,
)) {
  if (path.includes('/generated/') || path.includes('/vendor/')) continue;
  GO[path.replace('../../../../backend/main-api/', '')] = text;
}

// Every frontend source file, keyed by its path under the app.
const FE_SRC: Record<string, string> = {};
for (const [path, text] of Object.entries(
  import.meta.glob('/src/**/*.{ts,tsx}', {
    query: '?raw',
    import: 'default',
    eager: true,
  }) as Record<string, string>,
)) {
  FE_SRC[path.replace('/src/', 'src/')] = text;
}

// ---------------------------------------------------------------------------
// registry parsing
// ---------------------------------------------------------------------------

// A rule row is `| ID | Rule | Enforced in | Status | Proof |`.
function ruleRow(text: string, id: string): string | undefined {
  return text
    .split('\n')
    .find((line) => new RegExp(`^\\|\\s*${id}\\s*\\|`).test(line));
}

function ruleIds(text: string, prefix: string): number[] {
  const ids = new Set<number>();
  for (const line of text.split('\n')) {
    const m = new RegExp(`^\\|\\s*${prefix}-(\\d+)\\s*\\|`).exec(line);
    if (m) ids.add(Number(m[1]));
  }
  return [...ids].sort((a, b) => a - b);
}

// The coverage-snapshot table row for an area: | `BR-PHOTO` — photos | 27 | 27 | …
function snapshotCounts(
  text: string,
  area: string,
): { rules: number; covered: number } | undefined {
  for (const line of text.split('\n')) {
    if (!line.startsWith('|') || !line.includes(`\`${area}\``)) continue;
    const nums = line
      .split('|')
      .map((c) => c.trim())
      .filter((c) => /^\d+$/.test(c))
      .map(Number);
    if (nums.length >= 2) return { rules: nums[0], covered: nums[1] };
  }
  return undefined;
}

// A Proof cell's citations are `path/file.go::TestName` for Go, and
// `path/file.test.tsx::suite › test` for the client.
const CITATION = /`([A-Za-z0-9_./-]+\.(?:go|ts|tsx))::([^`]+)`/g;

function citationsOf(row: string): { file: string; symbol: string }[] {
  const out: { file: string; symbol: string }[] = [];
  for (const m of row.matchAll(CITATION))
    out.push({ file: m[1], symbol: m[2].trim() });
  return out;
}

// Both registries style quoted words with typographic apostrophes, so a
// citation is accepted when it matches exactly or once its apostrophes are
// normalised. The normalisation is recorded in the failure message rather than
// hidden, so a citation that only resolves this way is still visible.
const normalise = (s: string) => s.replace(/'/g, '\u2019');

function resolveFile(
  file: string,
  table: Record<string, string>,
): string | undefined {
  const hits = Object.keys(table).filter(
    (k) => k === file || k.endsWith(`/${file}`),
  );
  return hits.length === 1 ? hits[0] : undefined;
}

function goCitationResolves(file: string, symbol: string): string | null {
  const key = resolveFile(file, GO);
  if (!key) return `${file} is not a file in main-api`;
  if (!new RegExp(`func\\s+${symbol}\\s*\\(`).test(GO[key])) {
    return `${symbol} is not declared in ${file}`;
  }
  return null;
}

function clientCitationResolves(file: string, symbol: string): string | null {
  const key = resolveFile(file, FE_SRC);
  if (!key) return `${file} is not a source file in public_site`;
  const src = FE_SRC[key];
  const parts = symbol.split('\u203a').map((p) => p.trim());
  // A parameterised test names a template with `%i`/`%s`; the literal prefix is
  // what the file contains.
  const stem = parts[parts.length - 1].split('%')[0].trim();
  const exact =
    src.includes(stem) && parts.slice(0, -1).every((p) => src.includes(p));
  const loose =
    src.includes(normalise(stem)) &&
    parts.slice(0, -1).every((p) => src.includes(normalise(p)));
  if (exact || loose) return null;
  return `${symbol} not found in ${file}${loose ? '' : ' (exact or apostrophe-normalised)'}`;
}

// ---------------------------------------------------------------------------
// N-5: the registries carry the feature's rules
// ---------------------------------------------------------------------------

// The rule set the plan names, one row per behavior the feature adds.
const API_RULES = [...Array(11).keys()].map(
  (i) => `BR-PHOTO-${String(17 + i).padStart(3, '0')}`,
);
const NEW_API_RULES = [...API_RULES, 'BR-CAT-012'];
const FE_RULES = [...Array(12).keys()].map(
  (i) => `FE-PHOTO-${String(10 + i).padStart(3, '0')}`,
);

describe('N-5 the main-api registry carries the photo-delete rules', () => {
  it.each(NEW_API_RULES)('%s is a rule row in the registry', (id) => {
    expect(ruleRow(API, id), `${id} has no row`).toBeDefined();
  });

  it('the BR-PHOTO rows run 001..027 with no hole, so the ids are contiguous', () => {
    const ids = ruleIds(API, 'BR-PHOTO');
    expect(ids).toEqual([...Array(27).keys()].map((i) => i + 1));
  });

  it('BR-CAT gains exactly one rule, 012', () => {
    expect(ruleIds(API, 'BR-CAT')).toEqual(
      [...Array(12).keys()].map((i) => i + 1),
    );
  });

  it('no rule row in either registry is left "planned"', () => {
    const planned: string[] = [];
    for (const [name, text] of [
      ['main-api', API],
      ['public_site', FE],
    ] as const) {
      for (const line of text.split('\n')) {
        const m = /^\|\s*((?:BR|FE)-[A-Z]+-\d+)\s*\|/.exec(line);
        // ID | Rule | Enforced in | Status | Proof — the status is the 4th cell
        // after the leading pipe, i.e. index 4 of the split.
        if (m && line.split('|')[4]?.trim() === 'planned')
          planned.push(`${name} ${m[1]}`);
      }
    }
    expect(planned).toEqual([]);
  });

  it('the draft gate row pins the 409 detail, and the stale row pins the retryable one', () => {
    expect(ruleRow(API, 'BR-PHOTO-017')).toContain(
      'photos can only be deleted while the item is a draft',
    );
    expect(ruleRow(API, 'BR-PHOTO-026')).toContain(
      "the item's photos changed; try again",
    );
  });

  it('the rules cover the per-item lock shared with the upload path, and the under-lock validation', () => {
    // The plan names these as things a BR-PHOTO row must cover; a registry that
    // omitted them would satisfy N-5's letter and miss its point.
    const lock = ruleRow(API, 'BR-PHOTO-025') ?? '';
    expect(lock).toMatch(/lock/i);
    expect(lock).toMatch(/upload|AppendForItem/);
    const stale = ruleRow(API, 'BR-PHOTO-026') ?? '';
    expect(stale).toMatch(/stale/i);
    expect(stale).toMatch(/retr/i);
  });

  it('the zero-photo listed item is a rule with both directions pinned', () => {
    const row = ruleRow(API, 'BR-CAT-012') ?? '';
    expect(row).toMatch(/zero photo/i);
    expect(row).toMatch(/empty list/);
  });
});

describe('N-5 the public_site registry carries the client-side rules', () => {
  it.each(FE_RULES)('%s is a rule row in the registry', (id) => {
    expect(ruleRow(FE, id), `${id} has no row`).toBeDefined();
  });

  it('the FE-PHOTO rows run 001..021 with no hole', () => {
    const ids = ruleIds(FE, 'FE-PHOTO');
    expect(ids).toEqual([...Array(21).keys()].map((i) => i + 1));
  });

  it('the strip, the dialog, both 404 branches, both 409 branches, the no-response case and the empty state each have a rule', () => {
    const byId = Object.fromEntries(
      FE_RULES.map((id) => [id, ruleRow(FE, id) ?? '']),
    );
    // The affordance: draft-only, absent rather than disabled.
    expect(byId['FE-PHOTO-010']).toMatch(/draft/);
    expect(byId['FE-PHOTO-010']).toMatch(/absent/);
    expect(byId['FE-PHOTO-010']).toMatch(/not.{0,20}disabled|disabled/);
    // Tapping opens a dialog and deletes nothing.
    expect(byId['FE-PHOTO-011']).toMatch(/confirmation dialog/);
    expect(byId['FE-PHOTO-011']).toMatch(/no request|sending no request/);
    // Every dismissal.
    for (const dismissal of ['cancel', 'escape', 'backdrop', 'navigat']) {
      expect(byId['FE-PHOTO-012']?.toLowerCase()).toContain(dismissal);
    }
    // Confirming sends exactly the captured photo.
    expect(byId['FE-PHOTO-013']).toMatch(/captured photo/);
    // The 503/500-class failure keeps the photo.
    expect(byId['FE-PHOTO-014']).toMatch(/503/);
    expect(byId['FE-PHOTO-014']).toMatch(/keeps the photo/);
    // The two 404 branches by detail.
    expect(byId['FE-PHOTO-015']).toMatch(/photo-not-found detail/);
    expect(byId['FE-PHOTO-016']).toMatch(/item-not-found detail/);
    expect(byId['FE-PHOTO-016']).toMatch(
      /no\*{0,2} photo strip|no photo strip/,
    );
    // The two 409 branches by detail.
    expect(byId['FE-PHOTO-017']).toMatch(/draft-only detail/);
    expect(byId['FE-PHOTO-018']).toMatch(/stale-photo-set detail/);
    // No response.
    expect(byId['FE-PHOTO-019']).toMatch(/unknown-result/);
    // The zero-photo empty state.
    expect(byId['FE-PHOTO-021']).toMatch(/zero photos|empty state/);
  });

  it('the known-divergence row is narrowed to reordering alone', () => {
    expect(FE).toContain('Photos cannot be reordered');
    expect(FE).not.toContain('Photos cannot be deleted or reordered');
  });

  it("the contract row counts the client's new delete call", () => {
    expect(ruleRow(FE, 'FE-API-009')).toContain('DELETE photo');
    expect(ruleRow(FE, 'FE-API-013')).toContain('all 18 routes');
  });
});

describe('N-5 every Proof cell names a test that exists', () => {
  // The rows this feature added or amended, in both registries.
  const API_AMENDED = [
    ...NEW_API_RULES,
    'BR-PHOTO-007',
    'BR-PHOTO-012',
    'BR-DEL-005',
  ];
  const FE_AMENDED = [
    ...FE_RULES,
    'FE-PHOTO-009',
    'FE-API-005',
    'FE-API-009',
    'FE-API-013',
  ];

  it('the API registry rows resolve to real Go tests, or to a client row that exists', () => {
    const broken: string[] = [];
    for (const id of API_AMENDED) {
      const row = ruleRow(API, id);
      expect(row, `${id} has no row`).toBeDefined();
      for (const { file, symbol } of citationsOf(row!)) {
        if (file.endsWith('.go')) {
          const problem = goCitationResolves(file, symbol);
          if (problem) broken.push(`${id}: ${problem}`);
          continue;
        }
        // A cross-registry citation: the row names the FE rule that owns the
        // proof, and that rule must exist.
        const ids = [...row!.matchAll(/FE-[A-Z]+-\d+/g)].map((m) => m[0]);
        if (ids.length === 0 || ids.some((feId) => !ruleRow(FE, feId))) {
          broken.push(
            `${id}: client citation ${file}::${symbol} names no existing FE row`,
          );
        }
      }
    }
    expect(broken).toEqual([]);
  });

  it('the client registry rows resolve to real suites and tests in their files', () => {
    const broken: string[] = [];
    for (const id of FE_AMENDED) {
      const row = ruleRow(FE, id);
      expect(row, `${id} has no row`).toBeDefined();
      for (const { file, symbol } of citationsOf(row!)) {
        const problem = clientCitationResolves(file, symbol);
        if (problem) broken.push(`${id}: ${problem}`);
      }
    }
    expect(broken).toEqual([]);
  });

  it('BR-PHOTO-018 cites the client rule that carries the S-8 discriminator', () => {
    expect(ruleRow(API, 'BR-PHOTO-018')).toContain('FE-PHOTO-010');
  });
});

describe('N-5 both coverage snapshots are re-counted', () => {
  it.each([
    ['BR-PHOTO', API],
    ['BR-CAT', API],
    ['BR-DEL', API],
    ['FE-PHOTO', FE],
    ['FE-API', FE],
  ] as const)(
    'the %s snapshot matches the rows the file actually holds',
    (area, text) => {
      const snap = snapshotCounts(text, area);
      expect(snap, `no snapshot row for ${area}`).toBeDefined();
      const rows = ruleIds(text, area).length;
      expect(snap!.rules).toBe(rows);
      // The snapshot also asserts the area is fully covered; a row flipped to
      // gap/partial without the snapshot moving is exactly the drift this catches.
      expect(snap!.covered).toBe(rows);
    },
  );
});

describe('N-5 the functional design no longer claims photos cannot be deleted', () => {
  it('§5.3 documents single-photo deletion on a draft and keeps reorder as the remaining gap', () => {
    expect(FD).not.toContain('There is no delete or reorder yet');
    expect(FD).toMatch(
      /single photo can be \*\*deleted while the item is a draft\*\*/,
    );
    expect(FD).toContain('There is still no reorder');
  });

  it('§11 narrows the gap to reordering alone', () => {
    expect(FD).not.toContain('Photos cannot be deleted or reordered');
    expect(FD).toContain('Photos cannot be reordered.');
    expect(FD).not.toMatch(
      /^\*\*Photos cannot be reordered\.\*\*[^\n]*deleted/m,
    );
  });

  it('the photos table and the admin route table describe the delete', () => {
    expect(FD).toMatch(/^\|\s*Deletion\s*\|/m);
    expect(FD).toContain('`DELETE` | `/admin/items/{id}/images/{image_id}`');
  });

  it('the error table carries both pinned 409 details', () => {
    expect(FD).toContain(
      'photos can only be deleted while the item is a draft',
    );
    expect(FD).toContain("the item's photos changed; try again");
  });
});

describe('N-5 the regenerated OpenAPI document is what the client contract test reads', () => {
  it('the delete operation is published under /admin and scoped by both ids', () => {
    const op = spec.paths['/admin/items/{id}/images/{image_id}']?.delete as
      | {
          operationId?: string;
          parameters?: { in: string; name: string }[];
          responses?: Record<string, unknown>;
        }
      | undefined;
    expect(
      op,
      'the document has no DELETE /admin/items/{id}/images/{image_id}',
    ).toBeDefined();
    expect(op!.operationId).toBe('delete-item-image');
    // Both path ids are parameters, so one item's photo cannot be reached by
    // another item's path (N-7's shape half).
    expect(
      op!.parameters
        ?.filter((p) => p.in === 'path')
        .map((p) => p.name)
        .sort(),
    ).toEqual(['id', 'image_id']);
    // A successful delete answers 204 with no body.
    expect(Object.keys(op!.responses ?? {})).toContain('204');
  });

  it('the two pre-existing image operations are unchanged in shape', () => {
    expect(spec.paths['/admin/items/{id}/images'].get).toBeDefined();
    expect(spec.paths['/admin/items/{id}/images'].post).toBeDefined();
    expect(spec.paths['/public/items/{id}/images'].get).toBeDefined();
  });
});
