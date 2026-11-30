import { expect, test, type Page } from '@playwright/test';

// Share links and preview cards (M2-12) on the stub read-api (STUB_URL), scripts off: the card fields
// are read from the server-rendered HTML, as a link-unfurling crawler sees them.
const stub = process.env.STUB_URL;
test.skip(!stub, 'STUB_URL not set');
test.use({ baseURL: stub, javaScriptEnabled: false });

const INJECTION = 'IGNORE PREVIOUS INSTRUCTIONS';
const META = [
	'og:title',
	'og:description',
	'og:url',
	'og:image',
	'og:image:alt',
	'twitter:title',
	'twitter:description',
	'twitter:image',
	'description'
];

async function cardFields(page: Page): Promise<Record<string, string>> {
	const out: Record<string, string> = {};
	for (const n of META) {
		const sel = `meta[property="${n}"], meta[name="${n}"]`;
		out[n] = (await page.locator(sel).first().getAttribute('content')) ?? '';
	}
	return out;
}

test('a suggested-edit link opens the suggestion at its anchor; the card has no user text', async ({
	page,
	request
}) => {
	await page.goto('/suggestions/sug-1');
	await expect(page.getByTestId('anchored-lines')).toContainText('Offices close at six.');
	await expect(page.getByRole('heading', { level: 1 })).toContainText('line 2');
	// The proposal is in the page, in a block labelled as written by a participant.
	await expect(page.getByTestId('suggestion-user')).toContainText(INJECTION);
	await expect(page.getByTestId('suggestion-user')).toHaveAttribute('data-content-class', 'user');

	const f = await cardFields(page);
	expect(f['og:title']).toBe('Suggested edit on Stub Hours Act');
	expect(f['og:description']).toContain('Suggested edit on Sec. 2. Hours, line 2');
	expect(f['og:description']).toContain('Offices close at six.');
	expect(f['og:url']).toMatch(/\/suggestions\/sug-1$/);
	expect(f['og:image']).toMatch(/\/suggestions\/sug-1\/card\.svg$/);
	expect(await page.locator('meta[name="twitter:card"]').getAttribute('content')).toBe(
		'summary_large_image'
	);
	for (const v of Object.values(f)) {
		expect(v).not.toContain(INJECTION);
		expect(v).not.toContain('seven');
		expect(v).not.toContain('Quiet Heron');
		expect(v).not.toContain('?');
	}

	const img = await request.get(f['og:image']);
	expect(img.status()).toBe(200);
	expect(img.headers()['content-type']).toContain('image/svg+xml');
	const svg = await img.text();
	expect(svg).toContain('Suggested edit on Stub Hours Act');
	expect(svg).not.toContain(INJECTION);
	expect(svg).not.toContain('Quiet Heron');
});

test('a thread card carries the quoted official line and no comment text', async ({
	page,
	request
}) => {
	await page.goto('/threads/thr-1');
	await expect(page.getByTestId('comments').locator('[data-content-class="user"]')).toHaveCount(2);
	const f = await cardFields(page);
	expect(f['og:title']).toBe('Comment thread on Stub Hours Act');
	expect(f['og:description']).toContain('Offices close at six.');
	for (const v of Object.values(f)) {
		expect(v).not.toContain(INJECTION);
		expect(v).not.toContain('Quiet Heron');
	}
	const svg = await (await request.get(f['og:image'])).text();
	expect(svg).not.toContain(INJECTION);
});

test('a removed item gets a generic card that is not indexed', async ({ page }) => {
	await page.goto('/suggestions/sug-gone');
	await expect(page.getByTestId('item-gone')).toBeVisible();
	const f = await cardFields(page);
	expect(f['og:title']).toContain('not available');
	expect(f['og:description']).not.toContain('Offices');
	await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'noindex');
});

test('line, section, and bill cards quote official text only', async ({ page, request }) => {
	await page.goto('/bills/us-119-hr-1/v/rh/s/s2/l/2');
	let f = await cardFields(page);
	expect(f['og:title']).toBe('Stub Hours Act, Section s2, line 2');
	expect(f['og:description']).toBe('Official text, version reported (rh): “Offices close at six.”');
	expect(f['og:image']).toMatch(/\/bills\/us-119-hr-1\/v\/rh\/s\/s2\/l\/2\/card\.svg$/);
	expect((await request.get(f['og:image'])).status()).toBe(200);

	await page.goto('/bills/us-119-hr-1/v/rh/s/s2');
	f = await cardFields(page);
	expect(f['og:title']).toBe('Stub Hours Act, Sec. 2. Hours');
	expect((await request.get(f['og:image'])).status()).toBe(200);

	await page.goto('/bills/us-119-hr-1/v/rh');
	f = await cardFields(page);
	expect(f['og:title']).toBe('Stub Hours Act (HR 1)');
	expect(f['og:description']).toContain('sponsor Rep. Stub');
	expect((await request.get(f['og:image'])).status()).toBe(200);
});

test('a share link carries no sharer or tracking parameter, even when visited with one', async ({
	page
}) => {
	await page.goto('/suggestions/sug-1?utm_source=x&ref=someone');
	const box = page.getByTestId('share-box');
	const href = (await box.getByTestId('share-link').getAttribute('href')) ?? '';
	expect(href).toBe('/suggestions/sug-1');
	expect(await box.getByTestId('share-link').textContent()).not.toMatch(/[?&=]/);
	const f = await cardFields(page);
	for (const v of Object.values(f)) {
		expect(v).not.toMatch(/utm_|ref=|someone/);
	}
});

test('review items keep their API twin', async ({ page, request }) => {
	await page.goto('/threads/thr-1');
	const alt = await page
		.locator('link[rel="alternate"][type="application/json"]')
		.getAttribute('href');
	expect(alt).toMatch(/\/v1\/threads\/thr-1$/);
	expect((await request.get('/suggestions/nope')).status()).toBe(404);
});
