/// <reference types="vitest/config" />
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import { VitePWA } from 'vite-plugin-pwa';

// In dev, /admin, /public and /env.js proxy to the local main-api (docker
// stack), so the app is same-origin exactly like production behind Caddy.
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    VitePWA({
      // autoUpdate, not prompt: a stale service worker once served an old
      // env.js (with the pre-proxy BACKEND_API) long after a deploy, sending
      // every /admin call cross-origin into the Access login redirect.
      registerType: 'autoUpdate',
      devOptions: { enabled: false },
      manifest: {
        name: 'Bright Vintage Finds — Inventory',
        short_name: 'Inventory',
        description: 'Intake and inventory for the resell business',
        display: 'standalone',
        start_url: '/inventory',
        theme_color: '#3b2f2a',
        background_color: '#faf7f2',
      },
      workbox: {
        // Installable app shell only; API responses are never cached.
        navigateFallback: '/index.html',
        // The shell must not answer for the API or for Cloudflare Access's
        // same-origin callback, or login round-trips land on index.html.
        // /inventory* is denylisted too: it is Access-protected, so serving it
        // from cache swallows the login redirect an expired session needs, and
        // the app comes up signed out with every /admin fetch failing.
        navigateFallbackDenylist: [
          /^\/admin/,
          /^\/public/,
          /^\/cdn-cgi/,
          /^\/inventory/,
        ],
        // env.js is runtime config, not a build asset: precaching it pins
        // BACKEND_API to whatever it was at build time.
        globIgnores: ['**/env.js'],
        runtimeCaching: [],
        cleanupOutdatedCaches: true,
        clientsClaim: true,
        skipWaiting: true,
      },
    }),
  ],
  resolve: {
    // '/src' is root-relative, so no node:path / @types/node needed.
    alias: { '@': '/src' },
  },
  server: {
    proxy: {
      '/admin': 'http://localhost:3000',
      '/public': 'http://localhost:3000',
      '/env.js': 'http://localhost:3000',
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    coverage: {
      provider: 'v8',
      reporter: ['text', 'html'],
      include: ['src/**/*.{ts,tsx}'],
      // shadcn-generated primitives, the entry point and type-only files carry
      // no rules of their own; the registry tracks behaviour, not chrome.
      exclude: [
        'src/components/ui/**',
        'src/main.tsx',
        'src/test/**',
        'src/**/*.d.ts',
      ],
      thresholds: { lines: 80 },
    },
  },
});
