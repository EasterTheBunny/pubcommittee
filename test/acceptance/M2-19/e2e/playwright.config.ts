import { defineConfig, devices } from '@playwright/test';

// M2-19 local checks, browser part: app/tests/walkthrough.spec.ts, unchanged except for the import of the
// charter rule ids, against the running stack. The driver copies it here next to this file (it lives in an ES
// module package, which cannot see a module path given by NODE_PATH). FLOW_URL: the app; WRITE_URL: write-api.
export default defineConfig({
	testDir: '.',
	testMatch: /walkthrough\.spec\.ts/,
	outputDir: process.env.PW_OUTPUT ?? '/tmp/pw-m2-19',
	fullyParallel: false,
	workers: 1,
	reporter: [['list']],
	timeout: 60_000,
	projects: [{ name: 'desktop', use: { ...devices['Desktop Chrome'] } }]
});
