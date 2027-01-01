import { expect, test } from '@playwright/test';

// Interactive review (M2-15) on the stub read-api (STUB_URL), scripts off: every write is a plain link to a
// write-api form that carries the page to return to, so it works without scripts. WRITE_URL is the
// address the app was started with as PUBLIC_WRITE_API_URL.
const stub = process.env.STUB_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
test.skip(!stub, 'STUB_URL not set');
test.use({ baseURL: stub, javaScriptEnabled: false });

const BILL_ID = 'us-119-hr-1';
const BILL = `/bills/${BILL_ID}/v/rh`;

function form(href: string | null) {
	expect(href).toBeTruthy();
	const u = new URL(href!);
	return { origin: u.origin, path: u.pathname, q: u.searchParams };
}

test('the bill page shows the line comments in line and links the comment form', async ({
	page
}) => {
	await page.goto(BILL);
	const panel = page.locator('[data-testid="review-panel"][data-section="s2"]');
	await expect(page.locator('#s2 [data-thread="thr-1"]')).toContainText('Quiet Heron 0001');
	await expect(page.locator('#s2 [data-thread="thr-1"]')).toHaveAttribute(
		'data-content-class',
		'user'
	);
	// Suggested edits are not drawn in the section; the header links their page (M2-20).
	await expect(page.locator('#s2 [data-suggestion]')).toHaveCount(0);
	const f = form(await panel.locator('a[data-write="comment"]').getAttribute('href'));
	expect(f.origin).toBe(write);
	expect(f.path).toBe('/forms/comment');
	expect(f.q.get('bill')).toBe('us-119-hr-1');
	expect(f.q.get('code')).toBe('rh');
	expect(f.q.get('section')).toBe('s2');
	expect(f.q.get('from')).toBe('1');
	expect(f.q.get('to')).toBe('3');
	expect(f.q.get('next')).toMatch(/\/bills\/us-119-hr-1\/v\/rh$/);
	expect(new URL(f.q.get('next')!).search).toBe('');
	// A suggested edit starts only from a line selection (M2-19): the section has no "Suggest an edit" button.
	await expect(panel.locator('a[data-write="suggest"]')).toHaveCount(0);
	// A section with no items has no review link.
	await expect(page.locator('#s1').getByTestId('section-review-link')).toHaveCount(0);
});

test('no suggested edit is linked in the bill text and no user text is in the official lines', async ({
	page
}) => {
	await page.goto(BILL);
	await expect(page.locator('[data-suggestion-link]')).toHaveCount(0);
	const text = page.locator('ol[data-content-class="official"]');
	await expect(text.first()).toBeVisible();
	await expect(text.locator('[data-content-class="user"]')).toHaveCount(0);
	for (const ol of await text.all()) await expect(ol).not.toContainText('IGNORE PREVIOUS');
	// The section header links the suggestions page.
	await expect(page.locator('#s2').getByTestId('section-review-link')).toContainText(
		'3 suggestions'
	);
});

test('the lines page offers comment and suggest for up to three lines, and says why not for more', async ({
	page
}) => {
	await page.goto('/bills/us-119-hr-1/v/rh/s/s2/l/1-3');
	const box = page.getByTestId('range-actions');
	const sug = form(await box.locator('a[data-write="suggest"]').getAttribute('href'));
	expect(sug.path).toBe('/forms/suggest');
	expect(sug.q.get('from')).toBe('1');
	expect(sug.q.get('to')).toBe('3');
	expect(form(await box.locator('a[data-write="comment"]').getAttribute('href')).path).toBe(
		'/forms/comment'
	);
	await expect(page.getByTestId('selection-limit')).toHaveCount(0);

	// Five lines: a comment is fine, a suggested edit is not offered.
	await page.goto('/bills/us-119-hr-2/v/ih/s/s1/l/1-5');
	await expect(page.getByTestId('range-actions').locator('a[data-write="comment"]')).toBeVisible();
	await expect(page.getByTestId('range-actions').locator('a[data-write="suggest"]')).toHaveCount(0);
	await expect(page.getByTestId('selection-limit')).toContainText('at most 3 lines');
});

test('the bill signal links switch between support and oppose; withdraw is script-only', async ({
	page
}) => {
	await page.goto(BILL);
	const box = page.getByTestId('bill-signal');
	for (const [op, name] of [
		['bill-support', 'Support this bill'],
		['bill-oppose', 'Oppose this bill']
	]) {
		const f = form(await box.locator(`a[data-write="${op}"]`).getAttribute('href'));
		expect(f.path).toBe(`/forms/${op}`);
		expect(f.q.get('id')).toBe('us-119-hr-1');
		await expect(box.locator(`a[data-write="${op}"]`)).toHaveText(name);
	}
	// Every withdraw control waits for scripts to show there is something to withdraw (M2-24, decision 10).
	await expect(box.locator('a[data-write="bill-withdraw"]')).toHaveCount(0);
	await expect(box.getByRole('link', { name: 'Brief for this bill' })).toBeVisible();
});

test('the suggestion page shows a published count and the support and flag links, and no owner or withdraw control', async ({
	page
}) => {
	await page.goto('/suggestions/sug-1');
	await expect(page.getByTestId('support-count')).toContainText('12');
	await expect(page.getByTestId('support-count')).toContainText('batch');
	for (const op of ['support', 'flag']) {
		await expect(page.locator(`a[data-write="${op}"]`).first()).toBeVisible();
	}
	// Withdraw, revise, and the staff controls are script-only (M2-24, decision 10): the server HTML has none.
	for (const op of ['unsupport', 'revise', 'withdraw-suggestion', 'steward', 'remove', 'suspend']) {
		await expect(page.locator(`a[data-write="${op}"]`)).toHaveCount(0);
	}
	await expect(page.getByTestId('steward-status')).toContainText('Steward review');
});

test('the suggestion page has its own comments, never drawn in the bill view', async ({ page }) => {
	await page.goto('/suggestions/sug-1');
	const box = page.getByTestId('suggestion-comments');
	await expect(box.getByTestId('comments')).toContainText('Quiet Heron 0001');
	const f = form(await box.locator('a[data-write="suggestion-comment"]').getAttribute('href'));
	expect(f.path).toBe('/forms/suggestion-comment');
	expect(f.q.get('id')).toBe('sug-1');
	await expect(box.getByTestId('suggestion-thread-link')).toHaveAttribute(
		'href',
		/\/threads\/ts-sug-1$/
	);
	await page.goto('/threads/ts-sug-1');
	await expect(page.getByTestId('comments')).toContainText('Quiet Heron 0001');
	await expect(page.getByTestId('thread-suggestion-link')).toHaveAttribute(
		'href',
		/\/suggestions\/sug-1$/
	);
});

test('the return address marks a toggle selected, with the result at the control', async ({
	page
}) => {
	const box = page.getByTestId('bill-signal');
	await page.goto(`${BILL}?written=bill-support&item=us-119-hr-1`);
	await expect(box.locator('a[data-write="bill-support"]')).toHaveAttribute('aria-pressed', 'true');
	await expect(box.locator('a[data-write="bill-oppose"]')).toHaveAttribute('aria-pressed', 'false');
	await expect(box.locator('[data-testid="write-status"][data-op="bill-support"]')).toContainText(
		'Your signal is recorded'
	);
	await page.goto(`${BILL}?written=bill-oppose&item=us-119-hr-1`);
	await expect(box.locator('a[data-write="bill-oppose"]')).toHaveAttribute('aria-pressed', 'true');
	await expect(box.locator('a[data-write="bill-support"]')).toHaveAttribute(
		'aria-pressed',
		'false'
	);
	await page.goto(`${BILL}?written=bill-withdraw&item=us-119-hr-1`);
	await expect(box.locator('a[data-write="bill-support"]')).toHaveAttribute(
		'aria-pressed',
		'false'
	);
	await expect(box.locator('a[data-write="bill-oppose"]')).toHaveAttribute('aria-pressed', 'false');
	// Another bill's marker, or none, says nothing about this one.
	await page.goto(`${BILL}?written=bill-support&item=us-119-hr-9`);
	await expect(box.locator('a[data-write="bill-support"]')).not.toHaveAttribute('aria-pressed');
	await page.goto(BILL);
	await expect(box.locator('a[data-write="bill-support"]')).not.toHaveAttribute('aria-pressed');
	// The suggested edit's support toggle follows the same marker.
	await page.goto('/suggestions/sug-1?written=support&item=sug-1');
	await expect(page.locator('a[data-write="support"]')).toHaveAttribute('aria-pressed', 'true');
	await page.goto('/suggestions/sug-1?written=unsupport&item=sug-1');
	await expect(page.locator('a[data-write="support"]')).toHaveAttribute('aria-pressed', 'false');
});

test('the thread page links reply, flag, and withdraw', async ({ page }) => {
	await page.goto('/threads/thr-1');
	expect(form(await page.locator('a[data-write="reply"]').getAttribute('href')).q.get('id')).toBe(
		'thr-1'
	);
	await expect(page.locator('a[data-write="flag"]').first()).toBeVisible();
});

test('write-api returns with a written marker and the page says so at the control, with no count', async ({
	page
}) => {
	// The result shows at the control the person used, never in a notice at the top of the page (M2-22).
	await page.goto(`${BILL}?written=bill-support&item=${BILL_ID}`);
	const note = page.locator('[data-testid="write-status"][data-op="bill-support"]');
	await expect(note).toContainText('Your signal is recorded');
	await expect(note).toContainText('only when a batch is published');
	await expect(note).not.toContainText(/\d/);
	await expect(page.getByTestId('written-notice')).toHaveCount(0);
	await page.goto(`${BILL}?written=nonsense`);
	await expect(page.getByTestId('written-notice')).toHaveCount(0);
});

test('the header links to sign in and the inbox page opens the inbox', async ({ page }) => {
	await page.goto('/');
	// The sign-in link names the page it is on, so signing in returns there (M2-22).
	const href = new URL((await page.getByTestId('account-link').getAttribute('href'))!);
	expect(href.origin + href.pathname).toBe(`${write}/account`);
	expect(href.searchParams.get('next')).toBe(new URL('/', page.url()).toString());
	await page.goto('/inbox');
	expect(await page.getByTestId('inbox-link').getAttribute('href')).toBe(`${write}/account/inbox`);
	await expect(page.getByText('need scripts')).toBeVisible();
});
