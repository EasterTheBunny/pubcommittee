import { defineConfig, devices } from '@playwright/test';

// M2-18 local gate, browser part: app/tests/write-flow.spec.ts (scripts off) and write-fetch.spec.ts (scripts on),
// unchanged, against the running stack. The driver copies them here next to this file (they live in an ES module
// package, which cannot see a module path given by NODE_PATH). FLOW_URL: the app; WRITE_URL: write-api.
export default defineConfig({
	testDir: '.',
	testMatch: /(write-flow|write-fetch)\.spec\.ts/,
	outputDir: process.env.PW_OUTPUT ?? '/tmp/pw-m2-18',
	fullyParallel: false,
	workers: 1,
	reporter: [['list']],
	timeout: 60_000,
	projects: [{ name: 'desktop', use: { ...devices['Desktop Chrome'] } }]
});
