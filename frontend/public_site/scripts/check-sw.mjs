// Asserts what workbox actually generated, which no source-level test can:
// vite.config.ts states the intent, `dist/sw.js` is what ships. Run after a
// build (`bun run check:sw`, or `task front-check-sw`).
//
// These four rules are the ones that already cost a production incident: a
// cached /inventory navigation swallows the Cloudflare Access login redirect,
// and a precached env.js pins BACKEND_API to build time.
import { readFileSync } from 'node:fs';

const SW = 'dist/sw.js';

let sw;
try {
  sw = readFileSync(SW, 'utf8');
} catch {
  console.error(`${SW} not found — run \`bun run build\` first.`);
  process.exit(1);
}

const failures = [];
const check = (name, ok, detail) => {
  if (!ok) failures.push(`${name}${detail ? `\n    ${detail}` : ''}`);
};

// FE-PWA-001 / BR-SEC-009: navigations to these prefixes are never answered
// from the shell cache.
const denylist = sw.match(/denylist:\[(.*?)\]/)?.[1] ?? '';
for (const prefix of ['admin', 'public', 'cdn-cgi', 'inventory']) {
  check(
    `navigateFallbackDenylist covers /${prefix}`,
    denylist.includes(`/^\\/${prefix}/`),
    `denylist was: ${denylist || '(none)'}`,
  );
}

// FE-PWA-002: env.js is runtime config; precaching it pins BACKEND_API.
const precache = sw.match(/precacheAndRoute\(\[(.*?)\]/s)?.[1] ?? '';
check('env.js is not precached', !precache.includes('env.js'));
check(
  'the app shell is precached',
  precache.includes('index.html'),
  'precache manifest looks empty',
);

// FE-PWA-003: a stale shell must not survive a deploy.
check('the worker takes over immediately', sw.includes('skipWaiting'));
check('the worker claims open clients', sw.includes('clientsClaim'));

// FE-PWA-004: no API response is ever cached. The one registerRoute is the
// navigation fallback; a runtimeCaching entry would add more.
const routes = (sw.match(/registerRoute\(/g) ?? []).length;
check(
  'no runtime caching beyond the navigation fallback',
  routes <= 1,
  `found ${routes} registerRoute calls`,
);

if (failures.length > 0) {
  console.error(`${SW} does not match the PWA rules:`);
  for (const f of failures) console.error(`  ✗ ${f}`);
  process.exit(1);
}
console.log(
  `${SW}: navigation denylist, precache, update and caching rules all hold`,
);
