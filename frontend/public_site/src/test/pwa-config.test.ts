import { describe, expect, it } from 'vitest';
// Vite hands the config over as text; no fs, no node types.
import config from '../../vite.config.ts?raw';

// The PWA rules live in the build config, not in a module the app imports, so
// this reads the config the way the build does. It proves the intent is still
// written down; only a built `dist/sw.js` proves what workbox generated.
describe('the service worker', () => {
  it('never answers an /inventory or /admin navigation from cache, so the Access login redirect reaches the browser', () => {
    const denylist = config.split('navigateFallbackDenylist:')[1].split(']')[0];
    for (const path of ['/admin', '/public', '/cdn-cgi', '/inventory']) {
      expect(denylist).toContain(`/^\\${path}/`);
    }
  });

  it('never precaches env.js, which pins BACKEND_API to build time', () => {
    expect(config).toContain("globIgnores: ['**/env.js']");
  });

  it('updates itself without prompting, so a stale shell cannot serve an old env.js', () => {
    expect(config).toContain("registerType: 'autoUpdate'");
  });

  it('caches no API response at all', () => {
    expect(config).toContain('runtimeCaching: []');
  });
});
