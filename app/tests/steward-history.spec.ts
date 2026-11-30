import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test';

// M2-25: steward history and public steward notes on suggested edits.
//
// "stub": the app on tests/stub-api.mjs (STUB_URL), which serves a suggested edit sug-steward with two steward
// actions, the second with a note a moderator removed. "local stack": FLOW_URL is the app, WRITE_URL write-api,
// READ_URL read-api; the accounts are the seeded tester, steward, and moderator, with words unique to each run.
const stub = process.env.STUB_URL;
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
const read = (process.env.READ_URL ?? 'http://localhost:8080').replace(/\/$/, '');
const run = Date.now().toString(36);

test.describe('on the stub', () => {
	test.skip(!stub, 'STUB_URL not set');
	test.use({ baseURL: stub, serviceWorkers: 'block' });

	for (const scripts of [true, false]) {
		test.describe(`scripts ${scripts ? 'on' : 'off'}`, () => {
			test.use({ javaScriptEnabled: scripts });

			test('the suggested edit lists its steward history, oldest first, with the note labelled user', async ({
				page
			}) => {
				await page.goto('/suggestions/sug-steward');
				await expect(page.getByTestId('steward-status')).toContainText('wording fix pending');
				const rows = page.getByTestId('steward-history').getByTestId('steward-entry');
				await expect(rows).toHaveCount(2);
				await expect(rows.nth(0)).toContainText('2026-03-02');
				await expect(rows.nth(0).getByTestId('steward-role')).toHaveText('steward-1');
				await expect(rows.nth(0).getByTestId('steward-action')).toHaveText('marked well formed');
				const note = rows.nth(0).getByTestId('steward-note');
				await expect(note).toContainText('Reads as a complete sentence.');
				await expect(note).toHaveAttribute('data-content-class', 'user');
				await expect(rows.nth(1).getByTestId('steward-role')).toHaveText('steward-2');
				await expect(rows.nth(1).getByTestId('steward-note')).toHaveCount(0);
				await expect(rows.nth(1).getByTestId('steward-note-removed')).toContainText('removed');
				// The offered wording is nowhere on the page.
				await expect(page.getByTestId('wording-fix-offer')).toHaveCount(0);
			});

			test("the author's decisions on wording fixes are entries of the history, dated, with no role id (M2-26)", async ({
				page
			}) => {
				await page.goto('/suggestions/sug-decided');
				const rows = page.getByTestId('steward-history').getByTestId('steward-entry');
				await expect(rows).toHaveCount(4);
				await expect(rows.nth(0)).toContainText('steward-1 offered a wording fix to the author');
				await expect(rows.nth(1)).toContainText('2026-03-03');
				await expect(rows.nth(1).getByTestId('steward-action')).toHaveText(
					'the author rejected the wording fix'
				);
				await expect(rows.nth(1).getByTestId('steward-role')).toHaveCount(0);
				await expect(rows.nth(2)).toContainText('steward-1 offered a wording fix to the author');
				await expect(rows.nth(3).getByTestId('steward-action')).toHaveText(
					'the author accepted the wording fix'
				);
				await expect(rows.nth(3).getByTestId('steward-role')).toHaveCount(0);
			});

			test('the suggested edit without an action has no history', async ({ page }) => {
				await page.goto('/suggestions/sug-1');
				await expect(page.getByTestId('steward-status')).toContainText('not reviewed');
				await expect(page.getByTestId('steward-history')).toHaveCount(0);
			});

			test('the section suggestions page shows the status and only the latest action', async ({
				page
			}) => {
				await page.goto('/bills/us-119-hr-1/v/rh/sec/s2');
				const item = page.locator('[data-suggestion="sug-steward"]');
				await expect(item.getByTestId('sec-steward')).toContainText('wording fix pending');
				const latest = item.getByTestId('steward-latest').getByTestId('steward-entry');
				await expect(latest).toHaveCount(1);
				await expect(latest).toContainText('offered a wording fix to the author');
				await expect(latest).toContainText('steward-2');
				await expect(
					page.locator('[data-suggestion="sug-1"]').getByTestId('steward-latest')
				).toHaveCount(0);
			});

			test('the public log shows the note and the placeholder, labelled', async ({ page }) => {
				await page.goto('/log');
				const note = page.getByTestId('log-note');
				await expect(note).toContainText('Reads as a complete sentence.');
				await expect(note).toHaveAttribute('data-content-class', 'user');
				await expect(page.getByTestId('log-note-removed')).toHaveCount(1);
			});
		});
	}
});

type Who = 'Tester' | 'Steward' | 'Moderator';
const persona = { Tester: /^Tester/, Steward: /^Steward/, Moderator: /^Moderator/ };
const BILL_ID = process.env.FLOW_BILL ?? 'us-119-hr-4313';
const BILL = `/bills/${BILL_ID}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';

async function actor(
	browser: Browser,
	who: Who,
	javaScriptEnabled = true
): Promise<{ ctx: BrowserContext; page: Page }> {
	const ctx = await browser.newContext({
		baseURL: flow,
		javaScriptEnabled,
		serviceWorkers: 'block'
	});
	const page = await ctx.newPage();
	await page.goto(BILL);
	await page.getByTestId('account-link').click();
	await page.getByRole('link', { name: 'Sign in with Google' }).click();
	await page.getByRole('link', { name: persona[who] }).click();
	await page.waitForURL((u) => u.origin === new URL(flow!).origin);
	return { ctx, page };
}

type Reply = { status: number; body: Record<string, any> | null };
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

const suggest = async (page: Page, line: number, title: string, replacement: string) =>
	(
		await api(page, 'POST', '/v1/suggestions', {
			anchor: { bill: BILL_ID, code: 'rh', section: SECTION, from: line, to: line },
			title,
			replacement,
			reason: 'because'
		})
	).body!.id as string;

test.describe('on the local stack', () => {
	test.skip(!flow, 'FLOW_URL not set');
	test.use({ baseURL: flow, serviceWorkers: 'block' });

	test('1. a note on a steward action shows to every visitor on the page and in the log, with and without scripts', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const id = await suggest(author.page, 14, `Noted ${run}`, `plain words ${run}`);
		const act = (body: unknown) =>
			api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, body);
		const marked = await act({ action: 'mark-well-formed', note: `Uses the defined term ${run}` });
		expect(marked.status).toBe(200);
		expect(marked.body!.actor_role).toMatch(/^steward-\d+$/);
		// An action with no note shows without one.
		expect((await act({ action: 'flag-changed' })).status).toBe(200);
		// An over-long note is refused with a clear message.
		const long = await act({ action: 'mark-well-formed', note: 'x'.repeat(501) });
		expect(long.status).toBe(400);

		for (const scripts of [true, false]) {
			const ctx = await browser.newContext({
				baseURL: flow,
				javaScriptEnabled: scripts,
				serviceWorkers: 'block'
			});
			const page = await ctx.newPage();
			await page.goto(`/suggestions/${id}`);
			const rows = page.getByTestId('steward-history').getByTestId('steward-entry');
			await expect(rows, `scripts ${scripts}`).toHaveCount(2);
			await expect(rows.nth(0).getByTestId('steward-role')).toHaveText(/^steward-\d+$/);
			await expect(rows.nth(0).getByTestId('steward-action')).toHaveText('marked well formed');
			await expect(rows.nth(0).getByTestId('steward-note')).toContainText(
				`Uses the defined term ${run}`
			);
			await expect(rows.nth(1).getByTestId('steward-note')).toHaveCount(0);
			await page.goto('/log');
			await expect(
				page.getByTestId('log-note').filter({ hasText: `Uses the defined term ${run}` })
			).not.toHaveCount(0);
			await ctx.close();
		}
		const apiShape = await (await author.page.request.get(`${read}/v1/suggestions/${id}`)).json();
		expect(apiShape.steward_actions).toHaveLength(2);
		expect(JSON.stringify(apiShape.steward_actions)).not.toMatch(/account|author_key/i);
		for (const c of [author.ctx, steward.ctx]) await c.close();
	});

	test('2. a note on a wording fix is public; the offered wording only to the author', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const other = await actor(browser, 'Moderator');
		const id = await suggest(author.page, 15, `Fix me ${run}`, `own words ${run}`);
		const fixed = await api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, {
			action: 'offer-wording-fix',
			note: `The Act says Administrator ${run}`,
			wording_fix: { replacement: `steward wording ${run}` }
		});
		expect(fixed.status).toBe(200);
		const anon = await browser.newContext({ baseURL: flow, serviceWorkers: 'block' });
		for (const page of [await anon.newPage(), other.page]) {
			await page.goto(`/suggestions/${id}`);
			await expect(page.getByTestId('steward-status')).toContainText('wording fix pending');
			await expect(page.getByTestId('steward-note')).toContainText(`Administrator ${run}`);
			await expect(page.getByText(`steward wording ${run}`)).toHaveCount(0);
		}
		await author.page.goto(`/suggestions/${id}`);
		await expect(author.page.getByTestId('steward-note')).toContainText(`Administrator ${run}`);
		await expect(author.page.getByTestId('wording-fix-offer')).toContainText(
			`steward wording ${run}`
		);
		const logged = await (
			await author.page.request.get(`${read}/v1/moderation-log?limit=20`)
		).text();
		expect(logged).not.toContain(`steward wording ${run}`);
		for (const c of [author.ctx, steward.ctx, other.ctx, anon]) await c.close();
	});

	test('3. a note is flagged by another account and removed by a moderator; the history says so and the action stands', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const mod = await actor(browser, 'Moderator');
		const id = await suggest(author.page, 16, `Flag the note ${run}`, `words ${run}`);
		const entry = (
			await api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, {
				action: 'mark-well-formed',
				note: `A note to remove ${run}`
			})
		).body!;
		const target = `steward-note/${entry.id}`;
		// The steward cannot flag their own note.
		expect((await api(steward.page, 'POST', '/v1/flags', { target, rule: 'spam' })).status).toBe(
			403
		);
		expect((await api(author.page, 'POST', '/v1/flags', { target, rule: 'spam' })).status).toBe(
			201
		);

		// A note carries Flag to a signed-in person and, with scripts, the moderator's Remove; not without scripts.
		await mod.page.goto(`/suggestions/${id}`);
		await expect(mod.page.locator(`a[data-write="remove"]`).first()).toBeVisible();
		const anon = await browser.newContext({
			baseURL: flow,
			javaScriptEnabled: false,
			serviceWorkers: 'block'
		});
		const visitor = await anon.newPage();
		await visitor.goto(`/suggestions/${id}`);
		await expect(visitor.locator('a[data-write="remove"]')).toHaveCount(0);

		expect(
			(await api(mod.page, 'POST', '/v1/moderator/removals', { target, rule: 'spam' })).status
		).toBe(200);
		await visitor.goto(`/suggestions/${id}`);
		await visitor.reload();
		await expect(visitor.getByTestId('steward-note')).toHaveCount(0);
		await expect(visitor.getByTestId('steward-note-removed')).toContainText('removed');
		await expect(visitor.getByTestId('steward-status')).toContainText('well formed');
		await expect(visitor.getByText(`A note to remove ${run}`)).toHaveCount(0);
		await visitor.goto('/log');
		await expect(visitor.getByText(`A note to remove ${run}`)).toHaveCount(0);

		// The moderator's undo restores the note.
		const mine = await api(mod.page, 'GET', '/v1/moderator/actions');
		const undo = (mine.body!.items as { id: string; target: string }[]).find(
			(a) => a.target === target
		)!;
		expect(
			(await api(mod.page, 'POST', `/v1/moderator/actions/${undo.id}/undo`, { reason: 'restored' }))
				.status
		).toBe(200);
		await visitor.goto(`/suggestions/${id}`);
		await visitor.reload();
		await expect(visitor.getByTestId('steward-note')).toContainText(`A note to remove ${run}`);
		for (const c of [author.ctx, steward.ctx, mod.ctx, anon]) await c.close();
	});

	test('4. the section suggestions page shows the latest steward action', async ({ browser }) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const id = await suggest(author.page, 17, `Latest ${run}`, `words ${run}`);
		await api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, {
			action: 'mark-well-formed',
			note: `First ${run}`
		});
		await api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, {
			action: 'flag-changed',
			note: `Second ${run}`
		});
		const anon = await browser.newContext({
			baseURL: flow,
			javaScriptEnabled: false,
			serviceWorkers: 'block'
		});
		const page = await anon.newPage();
		await page.goto(`${BILL}/sec/${SECTION}`);
		const item = page.locator(`[data-suggestion="${id}"]`);
		await expect(item.getByTestId('sec-steward')).toContainText('well formed');
		const latest = item.getByTestId('steward-latest').getByTestId('steward-entry');
		await expect(latest).toHaveCount(1);
		await expect(latest).toContainText(`Second ${run}`);
		await expect(item.getByText(`First ${run}`)).toHaveCount(0);

		for (const c of [author.ctx, steward.ctx, anon]) await c.close();
	});

	// The feed events of steward actions come from job-notify (`scripts/local.sh job job-notify`); the
	// acceptance script runs it before this test and sets INBOX_AFTER_JOB=1.
	test("5. the author's inbox line for a steward action opens the suggested edit, where the history shows", async ({
		browser
	}) => {
		test.skip(!process.env.INBOX_AFTER_JOB, 'INBOX_AFTER_JOB not set: job-notify has not run');
		const author = await actor(browser, 'Tester');
		const inbox = await author.page.goto(`${write}/account/inbox`);
		expect(inbox?.status()).toBe(200);
		const link = author.page
			.locator('[data-testid="inbox"] a', { hasText: /^A steward (marked|offered|flagged|moved)/ })
			.first();
		await expect(link).toBeVisible();
		const href = (await link.getAttribute('href'))!;
		expect(href).toMatch(/\/suggestions\/[^/]+$/);
		expect(href).not.toContain('/v1/');
		await link.click();
		await expect(author.page.getByTestId('steward-history')).toBeVisible();
		await author.ctx.close();
	});
});
