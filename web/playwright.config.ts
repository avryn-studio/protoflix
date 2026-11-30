import { defineConfig } from '@playwright/test'
import { API_PORT, BASE_URL, STATE, WEB_PORT } from './e2e/env.ts'

/*
 * End-to-end playback (frontend.md §3.11, lot F4): the real server, real
 * files, a real browser. `npm run e2e`.
 *
 * The browser is Google Chrome by default (E2E_CHANNEL=msedge for Edge):
 * Playwright's own Chromium cannot decode H.264 and AAC, so it would turn
 * every film into a conversion.
 */
export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.e2e.ts',
  globalSetup: './e2e/setup.ts',
  globalTeardown: './e2e/teardown.ts',
  // One server, one account: the scenarios run one after another.
  workers: 1,
  fullyParallel: false,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  reporter: [['list']],
  use: {
    baseURL: BASE_URL,
    channel: process.env.E2E_CHANNEL ?? 'chrome',
    storageState: STATE,
    viewport: { width: 1920, height: 1080 },
    // Films play muted: no sound card needed, and autoplay is allowed.
    launchOptions: { args: ['--autoplay-policy=no-user-gesture-required', '--mute-audio'] },
    trace: 'retain-on-failure',
  },
  webServer: {
    command: `npx vite --port ${WEB_PORT} --strictPort`,
    url: BASE_URL,
    reuseExistingServer: false,
    env: { PROTOFLIX_API_TARGET: `http://127.0.0.1:${API_PORT}` },
    timeout: 60_000,
  },
})
