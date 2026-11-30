import { expect, test, type Page } from '@playwright/test';

// The M2-15 flow with scripts on, on the local stack (FLOW_URL is the app, WRITE_URL is write-api). A tester
// signs in at write-api; back on the app, the signed-in state shows and the write links open an in-page form
// whose post goes by fetch to write-api with the session cookie (credentialed CORS from the app's origin) and
// the anti-forgery token. A failed call falls back to the write-api form page, which works without scripts
// (write-flow.spec.ts runs that path with scripts off).
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
test.use({ baseURL: flow, javaScriptEnabled: true });

// A bill and section the local seed holds (scripts/local.sh seed); FLOW_BILL and FLOW_SECTION override them.
const BILL = `/bills/${process.env.FLOW_BILL ?? 'us-119-hr-4313'}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
// A suggested edit starts from a line (M2-19). A line with nothing nested under it is one line; FLOW_LINE overrides it.
const LINE = process.env.FLOW_LINE ?? '5';
const panel = (page: Page) =>
	page.locator(`[data-testid="review-panel"][data-section="${SECTION}"]`);
// Each run writes its own words, so what an earlier run left in the seeded data is never mistaken for it.
const run = Date.now().toString(36);
const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');

// Sign in at write-api (its page), then come back to a bill with the cookie set.
async function signedInBill(page: Page) {
	await page.goto(BILL);
	await page.getByTestId('account-link').click();
	if (await page.getByTestId('signin-google').count()) {
		await page.getByRole('link', { name: 'Sign in with Google' }).click();
		await page.getByRole('link', { name: /^Tester/ }).click();
	}
	await page.goto(BILL);
	await expect(page.getByTestId('signed-in-as')).toBeVisible();
}

test('in-page writes go by fetch with credentialed CORS, never leaving the page', async ({
	page
}) => {
	const calls: { method: string; path: string; status: number; origin: string | undefined }[] = [];
	page.on('response', (r) => {
		const u = new URL(r.url());
		if (u.origin === write && u.pathname.startsWith('/v1/') && r.request().method() !== 'GET') {
			calls.push({
				method: r.request().method(),
				path: u.pathname,
				status: r.status(),
				origin: r.headers()['access-control-allow-origin']
			});
		}
	});
	await signedInBill(page);

	// Comment in place: the warning shows, the post is a fetch, and the thread page follows.
	await panel(page).locator('a[data-write="comment"]').click();
	await expect(dialog(page)).toBeVisible();
	await expect(dialog(page).getByTestId('public-warning')).toContainText(
		'Comments and suggested edits are public'
	);
	await dialog(page)
		.getByLabel('Last line')
		.fill(await dialog(page).getByLabel('First line').inputValue());
	await dialog(page).getByLabel('Your comment').fill(`Comment from the fetch run ${run}`);
	await dialog(page).getByRole('button', { name: 'Publish comment' }).click();
	// A new thread stays on the page: it shows in line at once, and the result shows at the control (M2-22).
	await expect(page).toHaveURL(BILL);
	await expect(
		page
			.locator(`#${SECTION}`)
			.getByTestId('inline-thread')
			.filter({ hasText: `Comment from the fetch run ${run}` })
	).toBeVisible();
	await expect(
		panel(page).locator('[data-testid="write-status"][data-op="comment"]')
	).toContainText('Your comment is published');
	await expect(page.getByTestId('written-notice')).toHaveCount(0);

	// Suggest from a line's address, then support: no count comes from the write.
	await page.goto(`${BILL}/s/${SECTION}/l/${LINE}`);
	await page.getByTestId('range-actions').locator('a[data-write="suggest"]').click();
	await expect(dialog(page).getByLabel('First line')).toHaveValue(LINE);
	await dialog(page).getByLabel('Short title').fill('Edit fetch');
	await dialog(page).getByLabel('Replacement words').fill('publish the weekday hours online');
	await dialog(page).getByLabel('Why').fill('People need to find them');
	await dialog(page).getByRole('button', { name: 'Publish suggested edit' }).click();
	await expect(page).toHaveURL(/\/suggestions\/[^/?]+\?written=suggest$/);
	const suggestionUrl = page.url().split('?')[0];
	await page.locator('a[data-write="support"]').click();
	const supported = page
		.getByTestId('support-box')
		.locator('[data-testid="write-status"][data-op="support"]');
	await expect(supported).toContainText('Your support is recorded');
	await expect(supported).not.toContainText(/\d/);
	// Only the control used shows selected, never "Withdraw my support" (M2-22).
	await expect(page.locator('a[data-write="support"]')).toHaveAttribute('aria-pressed', 'true');
	await expect(page.locator('a[data-write="unsupport"]')).not.toHaveAttribute('aria-pressed', /.*/);
	await expect(page.getByTestId('support-count')).toContainText('No count is published yet');
	expect(page.url().startsWith(write)).toBe(false);

	// A revision that removes words of a supported edit is accepted in place: the suggestion becomes "edited".
	await page.locator('a[data-write="revise"]').click();
	await dialog(page).getByLabel('Replacement words').fill('post the hours on a website');
	await dialog(page).getByRole('button', { name: 'Publish revision' }).click();
	await expect(page.locator('[data-testid="write-status"][data-op="revise"]')).toContainText(
		'Your revision is published'
	);

	// A bill signal switches and withdraws in place.
	await page.goto(BILL);
	for (const op of ['bill-support', 'bill-oppose', 'bill-withdraw']) {
		await page.getByTestId('bill-signal').locator(`a[data-write="${op}"]`).click();
		// Oppose opens its reasons (M2-23); sending the form with none is a plain Oppose.
		if (op === 'bill-oppose') {
			await dialog(page).getByRole('button', { name: 'Oppose the bill' }).click();
		}
		// The chosen control shows selected from the person's own list, with the result at the control.
		const box = page.getByTestId('bill-signal');
		for (const other of ['bill-support', 'bill-oppose']) {
			await expect(box.locator(`a[data-write="${other}"]`)).toHaveAttribute(
				'aria-pressed',
				op === other ? 'true' : 'false'
			);
		}
		await expect(box.locator(`[data-testid="write-status"][data-op="${op}"]`)).toContainText(
			'batch is published'
		);
	}

	// Withdraw support and the suggested edit.
	await page.goto(suggestionUrl);
	await page.locator('a[data-write="unsupport"]').click();
	await expect(page.locator('[data-testid="write-status"][data-op="unsupport"]')).toContainText(
		'Your support is withdrawn'
	);
	await page.locator('a[data-write="withdraw-suggestion"]').click();
	await expect(
		page.locator('[data-testid="write-status"][data-op="withdraw-suggestion"]')
	).toContainText('Your suggested edit is withdrawn');

	// Every write was a credentialed cross-origin call that write-api answered for the app's origin.
	expect(calls.length).toBeGreaterThanOrEqual(8);
	expect(calls.map((c) => c.method + ' ' + c.path)).toEqual(
		expect.arrayContaining(['POST /v1/threads', 'POST /v1/suggestions'])
	);
	for (const c of calls) {
		expect(c.status, `${c.method} ${c.path}`).toBeLessThan(500);
		expect(c.origin, `${c.method} ${c.path}`).toBe(new URL(flow!).origin);
	}

	// Sign out in place: the signed-in state goes, and the session is gone at write-api.
	await page.goto(BILL);
	await page.getByTestId('sign-out').click();
	await expect(page.getByTestId('signed-in-as')).toHaveCount(0);
	await page.reload();
	await expect(page.getByTestId('signed-in-as')).toHaveCount(0);
	await expect(page.getByTestId('account-link')).toContainText('Sign in or account');
});

test('a failed call falls back to the write-api form page', async ({ page }) => {
	await signedInBill(page);
	await page.route(`${write}/v1/threads`, (route) => route.abort());
	await panel(page).locator('a[data-write="comment"]').click();
	const d = dialog(page);
	await d.getByLabel('Last line').fill(await d.getByLabel('First line').inputValue());
	await d.getByLabel('Your comment').fill('Never sent');
	await d.getByRole('button', { name: 'Publish comment' }).click();
	await expect(page).toHaveURL(new RegExp(`^${write}/forms/comment`));
	await expect(page.getByTestId('public-warning')).toBeVisible();
});
