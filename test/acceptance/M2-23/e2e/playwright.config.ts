import { defineConfig, devices } from '@playwright/test';

// M2-23 local checks, browser part: app/tests/oppose-reasons.spec.ts and review-cache.spec.ts against the
// running stack. The driver (../gate.sh) copies them here next to this file, because they live in an ES module
// package that cannot see a module path given by NODE_PATH. FLOW_URL: the app; WRITE_URL: write-api.
export default defineConfig({
	testDir: '.',
	outputDir: process.env.PW_OUTPUT ?? '/tmp/pw-m2-23',
	fullyParallel: false,
	workers: 1,
	reporter: [['list']],
	timeout: 60_000,
	projects: [
		{ name: 'desktop', use: { ...devices['Desktop Chrome'] } },
		// The Oppose form at phone width; the cache check needs only one width.
		{ name: 'phone', use: { ...devices['Pixel 7'] }, testMatch: /oppose-reasons\.spec\.ts/ }
	]
});
