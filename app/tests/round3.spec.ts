import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test';

// M2-22, the operator's walkthrough round 3, on the local stack (FLOW_URL is the app, WRITE_URL is write-api,
// READ_URL is read-api): one test per decision of design/tasks/m2/22-walkthrough-round-3.md, scripts on and off
// where the page differs, and at phone width where the decision is about phones. Items are written as the
// seeded accounts (tester, steward) at the stand-in provider.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
const read = (process.env.READ_URL ?? 'http://localhost:8080').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
// The service worker and the page cache (a minute) would show a page from before a write: these tests read fresh pages.
test.use({ baseURL: flow, serviceWorkers: 'block' });

const BILL_ID = process.env.FLOW_BILL ?? 'us-119-hr-4313';
const BILL = `/bills/${BILL_ID}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
// Lines of the seeded bill: 13 to 17 sit inside the block of line 12; line 6 has line 7 nested under it.
const FROM = Number(process.env.FLOW_FROM ?? 13);
const TO = Number(process.env.FLOW_TO ?? 17);
const NESTED_LINE = Number(process.env.FLOW_NESTED_LINE ?? 6);

type Who = 'Tester' | 'Steward' | 'Moderator';
const persona = { Tester: /^Tester/, Steward: /^Steward/, Moderator: /^Moderator/ };

// Signs in from the page `from`, as a reader would: the header link, the provider, the person. The sign-in
// comes back to `from` itself (decision 8), so nothing else is loaded here.
async function signIn(page: Page, who: Who, from = BILL) {
	await page.goto(from);
	await page.getByTestId('account-link').click();
	await page.getByRole('link', { name: 'Sign in with Google' }).click();
	await page.getByRole('link', { name: persona[who] }).click();
	return from;
}

// A page with scripts, signed in; for the writes a test only needs as setup.
async function actor(browser: Browser, who: Who): Promise<{ ctx: BrowserContext; page: Page }> {
	const ctx = await browser.newContext({
		baseURL: flow,
		javaScriptEnabled: true,
		serviceWorkers: 'block'
	});
	const page = await ctx.newPage();
	await signIn(page, who);
	await expect(page.getByTestId('signed-in-as')).toBeVisible();
	return { ctx, page };
}

type Reply = { status: number; body: Record<string, any> | null };
// One write by fetch from the page, as the app's own scripts do (credentialed CORS, anti-forgery token).
async function api(page: Page, method: string, path: string, body?: unknown): Promise<Reply> {
	return page.evaluate(
		async ({ write, method, path, body }) => {
			const me = await (await fetch(`${write}/v1/me`, { credentials: 'include' })).json();
			const r = await fetch(`${write}${path}`, {
				method,
				credentials: 'include',
				headers: {
					'x-csrf-token': me.csrf_token,
					...(body === undefined ? {} : { 'content-type': 'application/json' })
				},
				body: body === undefined ? undefined : JSON.stringify(body)
			});
			const t = await r.text();
			return { status: r.status, body: t ? JSON.parse(t) : null };
		},
		{ write, method, path, body }
	);
}

const anchor = (from: number, to: number) => ({
	bill: BILL_ID,
	code: 'rh',
	section: SECTION,
	from,
	to
});
const newThread = async (page: Page, body: string, from = 5, to = 5) =>
	(await api(page, 'POST', '/v1/threads', { anchor: anchor(from, to), body })).body!;
const newSuggestion = async (page: Page, title: string, from = 15, to = 15) => {
	const r = await api(page, 'POST', '/v1/suggestions', {
		anchor: anchor(from, to),
		title,
		replacement: 'publish the hours online',
		reason: 'People need to find them'
	});
	expect(r.status).toBe(201);
	return r.body!.id as string;
};
// Each run writes its own words, so what an earlier run left in the seeded data is never mistaken for it.
const run = Date.now().toString(36);
const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');
const status = (page: Page, op: string) =>
	page.locator(`[data-testid="write-status"][data-op="${op}"]`);

test.describe('scripts on', () => {
	test.use({ javaScriptEnabled: true });

	test('1. a new comment thread stays on the page and shows in line at once', async ({ page }) => {
		await signIn(page, 'Tester');
		await expect(page).toHaveURL(new RegExp(`${BILL}$`));
		const panel = page.locator(`[data-testid="review-panel"][data-section="${SECTION}"]`);
		await panel.locator('a[data-write="comment"]').click();
		await dialog(page).getByLabel('First line').fill('5');
		await dialog(page).getByLabel('Last line').fill('5');
		await dialog(page).getByLabel('Your comment').fill(`A thread that stays on the page ${run}`);
		await dialog(page).getByRole('button', { name: 'Publish comment' }).click();
		await expect(
			page
				.locator(`#${SECTION}`)
				.getByTestId('inline-thread')
				.filter({ hasText: `A thread that stays on the page ${run}` })
		).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`${BILL}$`));
		// The result is at the control, never in a notice at the top (decision 12).
		await expect(panel.locator('[data-testid="write-status"][data-op="comment"]')).toContainText(
			'Your comment is published'
		);
		await expect(page.getByTestId('written-notice')).toHaveCount(0);
	});

	test('2. a withdrawn comment with no replies is hidden from the bill view; its link shows it', async ({
		browser
	}) => {
		const tester = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const alone = await newThread(tester.page, 'Withdrawn and alone', 5, 5);
		const answered = await newThread(tester.page, 'Withdrawn but answered', 8, 8);
		const reply = await api(steward.page, 'POST', `/v1/threads/${answered.id}/comments`, {
			body: 'An answer to it'
		});
		expect(reply.status).toBe(201);
		// The header's comment count equals the comments drawn in line: a hidden thread is in neither.
		const shown = async () => {
			// The bill page may be cached for a minute: a reload asks again.
			await tester.page.goto(BILL);
			await tester.page.reload();
			const text = await tester.page
				.locator(`#${SECTION}`)
				.getByTestId('section-review-link')
				.textContent();
			const drawn = await tester.page
				.locator(`#${SECTION}`)
				.getByTestId('inline-thread')
				.locator('[data-comment]')
				.count();
			return { counted: Number(/(\d+) comment/.exec(text ?? '')![1]), drawn };
		};
		const section = tester.page.locator(`#${SECTION}`);
		const before = await shown();
		expect(before.counted).toBe(before.drawn);
		await expect(section.locator(`[data-thread="${alone.id}"]`)).toBeVisible();
		for (const t of [alone, answered]) {
			expect((await api(tester.page, 'DELETE', `/v1/comments/${t.root.id}`)).status).toBe(204);
		}
		// The lone one is gone from the bill view and from the header count; the answered one keeps its place.
		const after = await shown();
		expect(after.counted).toBe(after.drawn);
		await expect(section.locator(`[data-thread="${answered.id}"]`)).toContainText(
			'This comment was withdrawn'
		);
		await expect(section.locator(`[data-thread="${alone.id}"]`)).toHaveCount(0);
		// Its own address shows it as withdrawn.
		await tester.page.goto(`/threads/${alone.id}`);
		await expect(tester.page.getByTestId('comments')).toContainText('This comment was withdrawn');
		await tester.ctx.close();
		await steward.ctx.close();
	});

	test('3. a comment keeps exactly the selected lines, even part of a block', async ({ page }) => {
		await signIn(page, 'Tester');
		await page.locator(`a.ln-no[data-line-number="${FROM}"]`).click();
		await page.locator(`a.ln-no[data-line-number="${TO}"]`).click({ modifiers: ['Shift'] });
		const bar = page.getByRole('region', { name: 'Selected lines' });
		await expect(bar).toContainText(`lines ${FROM}–${TO}`);
		await bar.locator('a[data-write="comment"]').click();
		await expect(dialog(page).getByLabel('First line')).toHaveValue(String(FROM));
		await expect(dialog(page).getByLabel('Last line')).toHaveValue(String(TO));
		await dialog(page).getByLabel('Your comment').fill(`Exactly these lines ${run}`);
		await dialog(page).getByRole('button', { name: 'Publish comment' }).click();
		const thread = page
			.locator(`#${SECTION}`)
			.getByTestId('inline-thread')
			.filter({ hasText: `Exactly these lines ${run}` });
		await expect(thread).toContainText(`lines ${FROM}–${TO}`);
		// Stored as asked: read-api lists the thread at FROM to TO (the block of line 14 reaches line 20).
		await expect
			.poll(async () => {
				const r = await page.request.get(`${read}/v1/bills/${BILL_ID}/v/rh/threads?limit=200`);
				const items = (await r.json()).items as {
					anchor: { from: number; to: number };
					root: { body: string };
				}[];
				const mine = items.find((t) => t.root.body === `Exactly these lines ${run}`);
				return mine ? `${mine.anchor.from}-${mine.anchor.to}` : '';
			})
			.toBe(`${FROM}-${TO}`);
	});

	test('4. share sits above the bill text, right of the details, on a line and a suggested edit', async ({
		page,
		browser
	}, info) => {
		const tester = await actor(browser, 'Tester');
		const id = await newSuggestion(tester.page, 'Share at the top');
		await tester.ctx.close();
		for (const [path, text] of [
			[`${BILL}/s/${SECTION}/l/${FROM}`, '[aria-label="Bill text"]'],
			[`/suggestions/${id}`, '[data-testid="anchored-lines"]']
		]) {
			await page.goto(path);
			const share = await page.getByTestId('share-box').getByTestId('share-open').boundingBox();
			const h1 = await page.getByRole('heading', { level: 1 }).boundingBox();
			const body = await page.locator(text).first().boundingBox();
			expect(share, path).not.toBeNull();
			expect(share!.y + share!.height, path).toBeLessThanOrEqual(body!.y + 1);
			// On a phone the control wraps under the details; on a wider screen it sits to their right.
			if (info.project.name !== 'phone') expect(share!.x, path).toBeGreaterThan(h1!.x + 200);
			expect(await page.getByTestId('share-box').count(), path).toBe(1);
		}
	});

	test('5. a new replacement starts from the official words of the selected lines', async ({
		page
	}) => {
		const lines = await (
			await page.request.get(`${read}/v1/bills/${BILL_ID}/v/rh/s/${SECTION}`)
		).json();
		// A suggested edit keeps exactly the lines chosen: nested lines are not added.
		const words = (lines.section.lines as { n: number; text: string }[])
			.filter((l) => l.n === NESTED_LINE)
			.map((l) => l.text)
			.join('\n');
		await signIn(page, 'Tester');
		// From a line's own address, and from the selection bar of the bill text.
		await page.goto(`${BILL}/s/${SECTION}/l/${NESTED_LINE}`);
		await page.getByTestId('range-actions').locator('a[data-write="suggest"]').click();
		await expect(dialog(page).getByLabel('Replacement words')).toHaveValue(words);
		await dialog(page).getByRole('button', { name: 'Cancel' }).click();
		await page.goto(BILL);
		await page.locator(`a.ln-no[data-line-number="${NESTED_LINE}"]`).click();
		await page
			.getByRole('region', { name: 'Selected lines' })
			.locator('a[data-write="suggest"]')
			.click();
		await expect(dialog(page).getByLabel('Replacement words')).toHaveValue(words);
	});

	test('6. after supporting, only Support shows selected', async ({ page, browser }) => {
		const other = await actor(browser, 'Steward');
		const id = await newSuggestion(other.page, 'Support state');
		await other.ctx.close();
		await signIn(page, 'Tester');
		await page.goto(`/suggestions/${id}`);
		const support = page.locator('a[data-write="support"]');
		const withdraw = page.locator('a[data-write="unsupport"]');
		await expect(withdraw).toHaveCount(0);
		await support.click();
		await expect(support).toHaveAttribute('aria-pressed', 'true');
		await expect(withdraw).toBeVisible();
		await expect(withdraw).not.toHaveAttribute('aria-pressed', /.*/);
		await expect(status(page, 'support')).toContainText('Your support is recorded');
		await withdraw.click();
		await expect(support).toHaveAttribute('aria-pressed', 'false');
		await expect(withdraw).toHaveCount(0);
	});

	test('7. the author can withdraw only while all support and comments are their own', async ({
		page,
		browser
	}) => {
		const steward = await actor(browser, 'Steward');
		await signIn(page, 'Tester');
		const mine = await newSuggestion(page, 'Mine alone');
		const supported = await newSuggestion(page, 'Supported by another');
		const talked = await newSuggestion(page, 'Commented by another');
		// Own support and own comment do not stop the withdrawal.
		await api(page, 'PUT', `/v1/signals/support/${mine}`, { value: 'support' });
		await api(page, 'POST', `/v1/suggestions/${mine}/comments`, { body: 'My own note' });
		await api(steward.page, 'PUT', `/v1/signals/support/${supported}`, { value: 'support' });
		await api(steward.page, 'POST', `/v1/suggestions/${talked}/comments`, { body: 'A question' });
		await page.goto(`/suggestions/${mine}`);
		await expect(page.locator('a[data-write="withdraw-suggestion"]')).toBeVisible();
		for (const id of [supported, talked]) {
			await page.goto(`/suggestions/${id}`);
			await expect(page.locator('a[data-write="revise"]')).toBeVisible();
			await expect(page.locator('a[data-write="withdraw-suggestion"]')).toHaveCount(0);
			const refused = await api(page, 'DELETE', `/v1/suggestions/${id}`);
			expect(refused.status).toBe(409);
			expect(refused.body?.detail).toContain('can no longer be withdrawn');
		}
		await page.goto(`/suggestions/${mine}`);
		await page.locator('a[data-write="withdraw-suggestion"]').click();
		await expect(status(page, 'withdraw-suggestion')).toContainText(
			'Your suggested edit is withdrawn'
		);
		await steward.ctx.close();
	});

	test('8. signing in from a suggested edit comes back to it', async ({ page, browser }) => {
		const tester = await actor(browser, 'Tester');
		const id = await newSuggestion(tester.page, 'Return after sign-in');
		await tester.ctx.close();
		const from = await signIn(page, 'Steward', `/suggestions/${id}`);
		await expect(page).toHaveURL(new RegExp(`${from}$`));
		await expect(page.getByTestId('signed-in-as')).toBeVisible();
	});

	test('9. the owner never sees a flag on their suggested edit or comment, not even while it loads', async ({
		page,
		browser
	}) => {
		await signIn(page, 'Tester');
		const id = await newSuggestion(page, 'Owned edit');
		await api(page, 'POST', `/v1/suggestions/${id}/comments`, { body: 'My own comment' });
		const thread = await newThread(page, 'My own thread', 9, 9);
		const section = `${BILL}/sec/${SECTION}`;
		// A slow ownership answer must not let the flag show meanwhile.
		await page.route(`${write}/v1/me/owned`, async (route) => {
			await new Promise((r) => setTimeout(r, 1200));
			await route.continue();
		});
		await page.addInitScript(() => {
			// Every moment a flag link is on screen is written down: for the owner there must be none.
			const seen: string[] = [];
			(window as any).__flagSeen = seen;
			const t0 = performance.now();
			const look = () => {
				for (const a of document.querySelectorAll('a[data-write="flag"]'))
					if ((a as HTMLElement).offsetParent !== null)
						seen.push(`${Math.round(performance.now() - t0)}ms ${a.outerHTML.slice(0, 160)}`);
			};
			new MutationObserver(look).observe(document, {
				subtree: true,
				childList: true,
				attributes: true
			});
			setInterval(look, 20);
		});
		for (const path of [
			`/suggestions/${id}`,
			`/threads/${thread.id}`,
			`/threads/ts-${id}`,
			section
		]) {
			await page.goto(path);
			await expect(page.getByTestId('signed-in-as')).toBeVisible();
			await page.waitForTimeout(2200);
			expect(await page.evaluate(() => (window as any).__flagSeen.slice(0, 2)), path).toEqual([]);
			await expect(page.locator('a[data-write="flag"]'), path).toHaveCount(0);
		}
		// Someone else does get it, on the suggested edit and on the comment.
		const other = await actor(browser, 'Steward');
		await other.page.goto(`/suggestions/${id}`);
		await expect(other.page.locator('a[data-write="flag"]').first()).toBeVisible();
		await other.page.goto(`/threads/ts-${id}`);
		await expect(other.page.locator('a[data-write="flag"]').first()).toBeVisible();
		await other.ctx.close();
	});

	test('13. sections fold under a caret', async ({ page }) => {
		await page.goto(BILL);
		const box = page.getByTestId('sections-list');
		const summary = box.locator('summary');
		await expect(summary).toHaveText('Sections');
		const caret = await summary.evaluate((el) => getComputedStyle(el, '::before').content);
		expect(caret).not.toBe('none');
		const was = await box.evaluate((el) => (el as HTMLDetailsElement).open);
		await summary.click();
		expect(await box.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(!was);
		await summary.click();
		expect(await box.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(was);
	});
});

test.describe('scripts off', () => {
	test.use({ javaScriptEnabled: false });

	test('1. a new comment thread goes to its thread page, with the result there', async ({
		page
	}) => {
		await signIn(page, 'Tester');
		await expect(page).toHaveURL(new RegExp(`${BILL}$`));
		const panel = page.locator(`[data-testid="review-panel"][data-section="${SECTION}"]`);
		await panel.locator('a[data-write="comment"]').click();
		await page.getByLabel('Last line').fill(await page.getByLabel('First line').inputValue());
		await page.getByLabel('Your comment').fill(`A thread without scripts ${run}`);
		await page.getByRole('button', { name: 'Publish comment' }).click();
		await expect(page).toHaveURL(/\/threads\/[^/?]+\?written=comment$/);
		await expect(page.getByTestId('comments')).toContainText(`A thread without scripts ${run}`);
		await expect(status(page, 'comment')).toContainText('Your comment is published');
		await expect(page.getByTestId('written-notice')).toHaveCount(0);
	});

	test('5. the suggested edit form starts from the official words of the selected lines', async ({
		page,
		request
	}) => {
		const lines = await (await request.get(`${read}/v1/bills/${BILL_ID}/v/rh/s/${SECTION}`)).json();
		// A suggested edit keeps exactly the lines chosen: nested lines are not added.
		const words = (lines.section.lines as { n: number; text: string }[])
			.filter((l) => l.n === NESTED_LINE)
			.map((l) => l.text)
			.join('\n');
		await signIn(page, 'Tester', `${BILL}/s/${SECTION}/l/${NESTED_LINE}`);
		await page.getByTestId('range-actions').locator('a[data-write="suggest"]').click();
		await expect(page.getByLabel('Replacement words')).toHaveValue(words);
	});

	test('6. after supporting, only Support shows selected', async ({ page, browser }) => {
		const other = await actor(browser, 'Steward');
		const id = await newSuggestion(other.page, 'Support state, no scripts');
		await other.ctx.close();
		await signIn(page, 'Tester', `/suggestions/${id}`);
		await page.locator('a[data-write="support"]').click();
		await page.getByRole('button', { name: 'Support', exact: true }).click();
		await expect(page).toHaveURL(new RegExp(`/suggestions/${id}\\?`));
		await expect(page.locator('a[data-write="support"]')).toHaveAttribute('aria-pressed', 'true');
		// The withdraw link is script-only (M2-24): without scripts it is not on the page at all.
		await expect(page.locator('a[data-write="unsupport"]')).toHaveCount(0);
		await expect(status(page, 'support')).toContainText('Your support is recorded');
	});

	test('7. the form page says why a suggested edit cannot be withdrawn', async ({
		page,
		browser
	}) => {
		const tester = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const title = `Supported by another, no scripts ${run}`;
		const id = await newSuggestion(tester.page, title);
		await api(steward.page, 'PUT', `/v1/signals/support/${id}`, { value: 'support' });
		await tester.ctx.close();
		await steward.ctx.close();
		// Withdrawing is on write-api's own page, the one place it is offered without scripts.
		await signIn(page, 'Tester');
		await page.goto(`${write}/account/items`);
		const row = page.getByTestId('my-items').locator('li', { hasText: title });
		await expect(row).toContainText('cannot be withdrawn');
		await expect(row.getByRole('button', { name: 'Withdraw' })).toHaveCount(0);
	});

	test('8. signing in from a suggested edit comes back to it', async ({ page, browser }) => {
		const tester = await actor(browser, 'Tester');
		const id = await newSuggestion(tester.page, 'Return after sign-in, no scripts');
		await tester.ctx.close();
		const from = await signIn(page, 'Steward', `/suggestions/${id}`);
		await expect(page).toHaveURL(new RegExp(`${from}$`));
		await expect(page.getByTestId('suggestion-user')).toContainText('Return after sign-in');
	});

	test('13. sections fold under a caret', async ({ page }) => {
		await page.goto(BILL);
		const box = page.getByTestId('sections-list');
		const was = await box.evaluate((el) => (el as HTMLDetailsElement).open);
		await box.locator('summary').click();
		expect(await box.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(!was);
	});
});

// Decisions 10 and 11 read the same with or without scripts; run them on both viewports (phone project too).
for (const scripts of [true, false]) {
	test.describe(`bill text and header, scripts ${scripts ? 'on' : 'off'}`, () => {
		test.use({ javaScriptEnabled: scripts });

		test('10. nesting indents little and the first line number sits near the container edge', async ({
			page
		}, info) => {
			await page.goto(BILL);
			const phone = info.project.name === 'phone';
			const card = await page.locator(`#${SECTION}`).boundingBox();
			const x = async (n: number) =>
				(await page.locator(`#${SECTION} li[data-line="${n}"] .ln-text`).boundingBox())!.x;
			const shallow = await x(3); // depth 0
			const deep = await x(4); // depth 1
			const deeper = await x(5); // depth 2
			const step = deep - shallow;
			expect(deeper - deep).toBeCloseTo(step, 0);
			const no = (await page.locator(`#${SECTION} li[data-line="3"] .ln-no`).boundingBox())!;
			if (phone) {
				// Phone: a level moves the words 10px, the number sits within 16px of the container's edge.
				expect(step).toBeLessThanOrEqual(12);
				expect(no.x - card!.x).toBeLessThanOrEqual(16);
				const depth5 = await x(15);
				expect(depth5 - shallow).toBeLessThanOrEqual(60);
			} else {
				expect(step).toBeLessThanOrEqual(22);
				expect(no.x - card!.x).toBeLessThanOrEqual(24);
			}
			// No sideways scrolling at either width.
			expect(
				await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
			).toBe(true);
		});

		test('11. the version drop-down holds names and codes; the date is with the status', async ({
			page
		}) => {
			await page.goto(BILL);
			const options = await page.getByLabel('Version').locator('option').allTextContents();
			expect(options.length).toBeGreaterThan(1);
			for (const o of options) expect(o).not.toMatch(/\d{4}-\d{2}-\d{2}/);
			const facts = page.getByTestId('bill-facts');
			await expect(facts).toContainText('Review open');
			await expect(facts.getByTestId('version-date')).toContainText(/\d{4}-\d{2}-\d{2}/);
		});
	});
}
