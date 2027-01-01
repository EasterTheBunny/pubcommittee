import { expect, test, type APIRequestContext, type Response } from '@playwright/test';
import { REVIEW_PAGE_MAX_AGE_DEFAULT, reviewPageMaxAge } from '../src/lib/server/reviewCache.ts';

// M2-23: review pages are cached for REVIEW_PAGE_MAX_AGE seconds (default 20), by the web host and by the service
// worker. FLOW_URL is an app started without the variable; REVIEW_ALT_URL (with REVIEW_ALT_AGE) one started with it.
const flow = process.env.FLOW_URL;
const alt = process.env.REVIEW_ALT_URL;
const altAge = Number(process.env.REVIEW_ALT_AGE ?? 5);
const BILL = process.env.FLOW_BILL ?? 'us-119-hr-4313';
// Every page that shows review items, and pages that do not.
const reviewPages = [
	`/bills/${BILL}`,
	`/bills/${BILL}/v/rh`,
	`/bills/${BILL}/v/rh/s/s3`,
	`/bills/${BILL}/v/rh/s/s3/l/3`,
	`/bills/${BILL}/v/rh/sec/s3`,
	`/bills/${BILL}/s/s3`,
	`/bills/${BILL}/s/s3/l/3`
];
const otherPages = ['/', '/policy', '/log'];

test('the configured age is a whole number of seconds, else 20', () => {
	expect(REVIEW_PAGE_MAX_AGE_DEFAULT).toBe(20);
	expect(reviewPageMaxAge({})).toBe(20);
	expect(reviewPageMaxAge({ REVIEW_PAGE_MAX_AGE: '5' })).toBe(5);
	expect(reviewPageMaxAge({ REVIEW_PAGE_MAX_AGE: '0' })).toBe(0);
	for (const bad of ['', 'abc', '-3', '1.5', '9999999999'])
		expect(reviewPageMaxAge({ REVIEW_PAGE_MAX_AGE: bad })).toBe(20);
});

async function ageOf(request: APIRequestContext, base: string, path: string) {
	const res = await request.get(base + path, { maxRedirects: 0 });
	return { status: res.status(), cc: res.headers()['cache-control'] ?? '' };
}

test('review pages say max-age=20 by default, and other pages keep 60', async ({ request }) => {
	test.skip(!flow, 'FLOW_URL not set');
	for (const p of reviewPages) {
		const r = await ageOf(request, flow!, p);
		expect(r.status, p).toBe(200);
		expect(r.cc, p).toBe('public, max-age=20');
	}
	for (const p of otherPages)
		expect((await ageOf(request, flow!, p)).cc, p).toBe('public, max-age=60');
});

test('a configured age is used by every review page', async ({ request }) => {
	test.skip(!alt, 'REVIEW_ALT_URL not set');
	for (const p of reviewPages) {
		expect((await ageOf(request, alt!, p)).cc, p).toBe(`public, max-age=${altAge}`);
	}
	for (const p of otherPages)
		expect((await ageOf(request, alt!, p)).cc, p).toBe('public, max-age=60');
});

test('the service worker does not serve a review page copy older than its age', async ({
	page,
	browserName
}) => {
	test.skip(!alt, 'REVIEW_ALT_URL not set');
	test.skip(browserName !== 'chromium');
	const path = `/bills/${BILL}/v/rh`;
	// A copy the worker serves carries the time it saved it; a page from the network does not.
	const fromCopy = (r: Response | null) => r?.headers()['x-pc-cached-at'] !== undefined;
	await page.goto(alt + path);
	await page.evaluate(() => navigator.serviceWorker.ready);
	await page.reload();
	await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
	await expect
		.poll(() =>
			page.evaluate(
				(p) => caches.match(new URL(p, location.href).href, { ignoreVary: true }).then(Boolean),
				path
			)
		)
		.toBe(true);
	// Inside the age the copy is served.
	expect(fromCopy(await page.reload())).toBe(true);
	// Past the age the page comes from the network again.
	await page.waitForTimeout((altAge + 1) * 1000);
	expect(fromCopy(await page.reload())).toBe(false);
});
