import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [
    sveltekit({
      preprocess: vitePreprocess(),
      adapter: adapter({
        pages: '../backend/internal/transport/http/web/dist',
        assets: '../backend/internal/transport/http/web/dist',
        fallback: 'index.html',
        precompress: false,
        strict: false
      }),
      // SvelteKit 3 polls for a new build hourly by default; the SPA did not before.
      version: { pollInterval: 0 }
    })
  ],
  test: {
    include: ['src/**/*.test.ts'],
    environment: 'node',
    coverage: {
      // Every source module counts, imported by a test or not. Screens are covered by Playwright.
      include: ['src/**/*.ts'],
      exclude: ['src/**/*.test.ts', 'src/**/*.d.ts'],
      reporter: ['text'],
      thresholds: { lines: 92, statements: 92, branches: 83, functions: 95 }
    }
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8090',
      '/health': 'http://127.0.0.1:8090',
      '/ready': 'http://127.0.0.1:8090',
      '/mcp': 'http://127.0.0.1:8090'
    }
  }
});
