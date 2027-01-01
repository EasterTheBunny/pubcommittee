import {
	expect,
	test,
	type Browser,
	type BrowserContext,
	type Locator,
	type Page
} from '@playwright/test';

// M2-24, the operator's walkthrough round 4, on the local stack (FLOW_URL is the app, WRITE_URL is write-api,
// READ_URL is read-api): one test per decision of design/tasks/m2/24-walkthrough-round-4.md, scripts on and off
// where the page differs. Items are written as the seeded accounts (tester, steward, moderator) at the stand-in
// provider, with words unique to each run.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
const read = (process.env.READ_URL ?? 'http://localhost:8080').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
test.use({ baseURL: flow, serviceWorkers: 'block' });

const BILL_ID = process.env.FLOW_BILL ?? 'us-119-hr-4313';
const BILL = `/bills/${BILL_ID}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
const run = Date.now().toString(36);

type Who = 'Tester' | 'Steward' | 'Moderator';
const persona = { Tester: /^Tester/, Steward: /^Steward/, Moderator: /^Moderator/ };

async function signIn(page: Page, who: Who, from = BILL) {
	await page.goto(from);
	await page.getByTestId('account-link').click();
	await page.getByRole('link', { name: 'Sign in with Google' }).click();
	await page.getByRole('link', { name: persona[who] }).click();
}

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
	await signIn(page, who);
	return { ctx, page };
}

// A moderator action on a write-api form page asks first (M2-26): the button opens a popup, and "Confirm" sends.
async function confirmed(scope: Page | Locator, name: string) {
	await scope.getByRole('button', { name, exact: true }).click();
	await scope.getByTestId('confirm-popup').getByRole('button', { name: 'Confirm' }).click();
}

type Reply = { status: number; body: Record<string, any> | null };
// One write by fetch from a signed-in page with scripts, as the app's own scripts do.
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
const suggest = async (
	page: Page,
	from: number,
	to: number,
	title: string,
	replacement = `words ${run}`
) =>
	api(page, 'POST', '/v1/suggestions', {
		anchor: anchor(from, to),
		title,
		replacement,
		reason: 'because'
	});
const thread = async (page: Page, body: string, from = 5, to = 5) =>
	(await api(page, 'POST', '/v1/threads', { anchor: anchor(from, to), body })).body!;
const readSuggestion = async (page: Page, id: string) =>
	(await page.request.get(`${read}/v1/suggestions/${id}`)).json();
const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');

test.describe('exact lines and free revision', () => {
	test('1. a suggested edit is stored on exactly the lines chosen; more than the limit is refused', async ({
		browser
	}) => {
		const t = await actor(browser, 'Tester');
		for (const [from, to] of [
			[14, 14],
			[14, 16],
			[15, 17],
			[15, 16]
		]) {
			const r = await suggest(t.page, from, to, `Exact ${from}-${to} ${run}`);
			expect(r.status, `${from}-${to}`).toBe(201);
			expect(r.body!.anchor.from).toBe(from);
			expect(r.body!.anchor.to).toBe(to);
			expect(r.body!.anchor.extended).not.toBe(true);
		}
		const tooMany = await suggest(t.page, 14, 18, `Too many ${run}`);
		expect(tooMany.status).toBe(400);
		expect(tooMany.body!.detail).toMatch(/at most 3 lines/);
		// A block link and an exact line link both resolve.
		for (const range of ['14', '14-16', '12-20']) {
			const res = await t.page.goto(`${BILL}/s/${SECTION}/l/${range}`);
			expect(res?.status(), range).toBe(200);
		}
		await t.ctx.close();
	});

	test('2. a free revision after support marks the suggestion edited, keeps support, and shows its history', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const backer = await actor(browser, 'Steward');
		const id = (await suggest(author.page, 15, 15, `Revise me ${run}`, `first words ${run}`)).body!
			.id as string;
		expect(
			(await api(backer.page, 'PUT', `/v1/signals/support/${id}`, { value: 'support' })).status
		).toBe(200);
		const rev = await api(author.page, 'POST', `/v1/suggestions/${id}/revisions`, {
			base_revision: 1,
			title: `Rewritten ${run}`,
			replacement: `completely different ${run}`,
			reason: 'new reason'
		});
		expect(rev.status).toBe(201);
		expect((await readSuggestion(author.page, id)).edited).toBe(true);
		const page = author.page;
		await page.goto(`/suggestions/${id}`);
		await page.reload();
		await expect(page.getByTestId('edited-note')).toContainText('Edited');
		await page.getByTestId('revision-history-link').click();
		await expect(page.getByTestId('revision')).toHaveCount(2);
		await expect(page.getByTestId('revisions')).toContainText(`first words ${run}`);
		await expect(page.getByTestId('revisions')).toContainText(`completely different ${run}`);
		// The supporter still supports it.
		const mine = await api(backer.page, 'GET', '/v1/me/signals');
		expect(JSON.stringify(mine.body)).toContain(id);
		await author.ctx.close();
		await backer.ctx.close();
	});
});

test.describe('steward work is visible', () => {
	test('3. the steward status shows to all; the offered wording only to the author, with the decide control', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const other = await actor(browser, 'Moderator');
		const id = (await suggest(author.page, 16, 16, `Steward me ${run}`, `own words ${run}`)).body!
			.id as string;
		const act = (body: unknown) =>
			api(steward.page, 'POST', `/v1/steward/suggestions/${id}/actions`, body);
		expect((await act({ action: 'mark-well-formed' })).status).toBe(200);

		const anon = await browser.newContext({ baseURL: flow, serviceWorkers: 'block' });
		const visitor = await anon.newPage();
		await visitor.goto(`/suggestions/${id}`);
		await expect(visitor.getByTestId('steward-status')).toContainText('well formed');

		expect(
			(
				await act({
					action: 'offer-wording-fix',
					wording_fix: { replacement: `steward wording ${run}` }
				})
			).status
		).toBe(200);
		await visitor.goto(`/suggestions/${id}`);
		await visitor.reload();
		await expect(visitor.getByTestId('steward-status')).toContainText('wording fix pending');
		await expect(visitor.getByTestId('wording-fix-offer')).toHaveCount(0);
		await expect(visitor.locator('a[data-write="wording-fix"]')).toHaveCount(0);
		await expect(visitor.getByText(`steward wording ${run}`)).toHaveCount(0);

		// Another signed-in person sees neither the wording nor the control.
		await other.page.goto(`/suggestions/${id}`);
		await expect(other.page.getByTestId('signed-in-as')).toBeVisible();
		await expect(other.page.getByTestId('wording-fix-offer')).toHaveCount(0);
		await expect(other.page.locator('a[data-write="wording-fix"]')).toHaveCount(0);

		// The author sees the wording beside theirs and can accept it.
		await author.page.goto(`/suggestions/${id}`);
		const offer = author.page.getByTestId('wording-fix-offer');
		await expect(offer).toContainText(`steward wording ${run}`);
		await offer.locator('a[data-write="wording-fix"]').click();
		await dialog(author.page).getByLabel('Decision').selectOption('accept');
		await dialog(author.page).getByRole('button', { name: 'Decide' }).click();
		await expect(author.page.getByTestId('wording-fix-offer')).toHaveCount(0);
		expect((await readSuggestion(author.page, id)).replacement).toBe(`steward wording ${run}`);
		// With no fix pending the control is gone for the author too.
		await expect(author.page.locator('a[data-write="wording-fix"]')).toHaveCount(0);
		for (const c of [author.ctx, steward.ctx, other.ctx, anon]) await c.close();
	});
});

test.describe('share is a popup, with scripts off too', () => {
	test.use({ javaScriptEnabled: false });
	test('4. the Share button opens a popup without scripts; on a thread it sits at the top right', async ({
		page,
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const t = await thread(author.page, `Share me ${run}`, 6, 6);
		await author.ctx.close();
		await page.goto(`/threads/${t.id}`);
		const box = page.getByTestId('share-box');
		await expect(page.getByTestId('share-panel')).toBeHidden();
		await box.getByTestId('share-open').click();
		await expect(page.getByTestId('share-panel')).toBeVisible();
		await expect(page.getByTestId('share-link')).toBeVisible();
		await page.getByTestId('share-close').click();
		await expect(page.getByTestId('share-panel')).toBeHidden();
		const share = await box.getByTestId('share-open').boundingBox();
		const h1 = await page.locator('h1').boundingBox();
		const first = await page.getByTestId('anchored-lines').boundingBox();
		expect(share!.y + share!.height).toBeLessThanOrEqual(first!.y + 1);
		if (page.viewportSize()!.width > 700) expect(share!.x).toBeGreaterThan(h1!.x + 200);
	});
});

test.describe('owner and moderator controls are script-only', () => {
	test('5a. without scripts no Withdraw or moderator control renders on any app page', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const t = await thread(author.page, `Controls ${run}`, 7, 7);
		const id = (await suggest(author.page, 14, 14, `Controls ${run}`)).body!.id as string;
		await author.ctx.close();
		for (const who of ['Tester', 'Moderator', 'Steward'] as Who[]) {
			const { ctx, page } = await actor(browser, who, false);
			for (const path of [`/threads/${t.id}`, `/suggestions/${id}`]) {
				await page.goto(path);
				for (const op of [
					'withdraw-comment',
					'withdraw-suggestion',
					'remove',
					'suspend',
					'steward',
					'revise'
				]) {
					await expect(page.locator(`a[data-write="${op}"]`), `${who} ${path} ${op}`).toHaveCount(
						0
					);
				}
				// Flag and Reply stay.
				if (path.startsWith('/threads')) {
					await expect(page.locator('a[data-write="reply"]')).toHaveCount(1);
				}
			}
			await ctx.close();
		}
	});

	test('5b. with scripts, signed-out visitors see no Withdraw or moderator control; the owner and the moderator do', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const t = await thread(author.page, `Scripted controls ${run}`, 8, 8);
		const anon = await browser.newContext({ baseURL: flow, serviceWorkers: 'block' });
		const visitor = await anon.newPage();
		await visitor.goto(`/threads/${t.id}`);
		await expect(visitor.getByTestId('comments')).toContainText(`Scripted controls ${run}`);
		await visitor.waitForTimeout(500);
		for (const op of ['withdraw-comment', 'remove', 'suspend']) {
			await expect(visitor.locator(`a[data-write="${op}"]`)).toHaveCount(0);
		}
		await author.page.goto(`/threads/${t.id}`);
		await expect(author.page.locator('a[data-write="withdraw-comment"]')).toBeVisible();
		await expect(author.page.locator('a[data-write="flag"]')).toHaveCount(0);
		const mod = await actor(browser, 'Moderator');
		await mod.page.goto(`/threads/${t.id}`);
		await expect(mod.page.locator('a[data-write="remove"]')).toBeVisible();
		await expect(mod.page.locator('a[data-write="withdraw-comment"]')).toHaveCount(0);
		for (const c of [author.ctx, anon, mod.ctx]) await c.close();
	});
});

test.describe('the no-script ways in, on write-api', () => {
	test('6. a signed-in author withdraws from the items page without scripts', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const t = await thread(author.page, `Withdraw from the list ${run}`, 9, 9);
		await author.ctx.close();
		const { ctx, page } = await actor(browser, 'Tester', false);
		await page.goto('/');
		await page.getByTestId('account-link').click();
		await page.getByRole('link', { name: /Your comments and suggested edits/ }).click();
		const row = page
			.getByTestId('my-items')
			.locator('li', { hasText: `Withdraw from the list ${run}` });
		await expect(row).toHaveCount(1);
		await row.getByRole('button', { name: 'Withdraw' }).click();
		await page.goto(`${write}/account/items`);
		await expect(page.getByText(`Withdraw from the list ${run}`)).toHaveCount(0);
		await page.goto(`/threads/${t.id}`);
		await expect(page.getByTestId('comments')).toContainText('This comment was withdrawn');
		await ctx.close();
	});

	test('7. a moderator removes an unflagged item through the target field, undoes it, and the queue links and resolves flags', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const flagger = await actor(browser, 'Steward');
		const a = await thread(author.page, `Remove by reference ${run}`, 10, 10);
		const b = await thread(author.page, `Flagged then removed ${run}`, 11, 11);
		expect(
			(await api(flagger.page, 'POST', '/v1/flags', { target: `thread/${b.id}`, rule: 'spam' }))
				.status
		).toBe(201);
		await author.ctx.close();
		await flagger.ctx.close();
		const { ctx, page } = await actor(browser, 'Moderator', false);
		await page.goto(`${write}/account/moderation`);
		// Each flag links to its item.
		const link = page.getByTestId('flag-item').first().getByRole('link');
		await expect(link).toHaveAttribute('href', /\/(threads|suggestions)\//);
		// The target field: an unflagged item by its reference; a bad reference says why.
		await page.getByTestId('remove-by-reference').getByRole('link').click();
		await page.getByLabel(/^Item/).fill('nonsense');
		await page.getByLabel('Rule id').selectOption('spam');
		await confirmed(page, 'Remove item');
		await expect(page.getByTestId('form-error')).toContainText('target must be');
		await page.getByLabel(/^Item/).fill(`thread/${a.id}`);
		await confirmed(page, 'Remove item');
		await page.goto(`/threads/${a.id}`);
		await expect(page.getByTestId('item-gone')).toContainText('removed');
		// Removing the flagged one from anywhere resolves its flag.
		await page.goto(
			`${write}/forms/remove?target=${encodeURIComponent(`thread/${b.id}`)}&rule=spam&next=${encodeURIComponent(`${write}/account/moderation`)}`
		);
		await confirmed(page, 'Remove item');
		await expect(page.getByTestId('flags').getByText(`thread/${b.id}`)).toHaveCount(0);
		// The moderator's own history offers Undo; undoing needs a reason.
		await page.getByTestId('action').first().getByRole('link', { name: /^Undo/ }).click();
		await confirmed(page, 'Undo');
		await expect(page.locator('input#f-reason:invalid')).toHaveCount(1);
		// Escape dismisses the popup the refused send left open.
		await page.keyboard.press('Escape');
		await page.getByLabel('Reason').fill('restoring it');
		await confirmed(page, 'Undo');
		await page.goto(`/threads/${b.id}`);
		await expect(page.getByTestId('comments')).toContainText(`Flagged then removed ${run}`);
		await ctx.close();
	});

	test('8. dismiss works from the queue and a steward can be suspended and restored', async ({
		browser
	}) => {
		const steward = await actor(browser, 'Steward');
		const flagger = await actor(browser, 'Tester');
		const t = await thread(steward.page, `A steward's comment ${run}`, 12, 12);
		expect(
			(await api(flagger.page, 'POST', '/v1/flags', { target: `thread/${t.id}`, rule: 'spam' }))
				.status
		).toBe(201);
		const { ctx, page } = await actor(browser, 'Moderator', false);
		await page.goto(`${write}/account/moderation`);
		const row = page
			.getByTestId('flags')
			.locator('li', { hasText: `thread/${t.id}` })
			.first();
		await confirmed(row.locator('xpath=following-sibling::li[1]'), 'Dismiss');
		await expect(page.getByTestId('flags').getByText(`thread/${t.id}`)).toHaveCount(0);
		await page.goto(
			`${write}/forms/suspend?target=${encodeURIComponent(`thread/${t.id}`)}&rule=spam&next=${encodeURIComponent(`${write}/account/moderation`)}`
		);
		await page.getByLabel('Reason').fill('testing');
		await confirmed(page, 'Suspend author');
		await expect(page.getByTestId('action').first()).toContainText('suspension');
		await page.getByTestId('action').first().getByRole('link', { name: /^Undo/ }).click();
		await page.getByLabel('Reason').fill('lifted');
		await confirmed(page, 'Undo');
		await expect(page.getByTestId('action').first()).toContainText('undone');
		for (const c of [steward.ctx, flagger.ctx, ctx]) await c.close();
	});
});

test.describe('withdraw controls of signals are script-only too', () => {
	test('9. no Withdraw of a signal, a support, or a request renders without scripts or signed out; with scripts only once there is something to withdraw; the signals page lists them', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const backer = await actor(browser, 'Steward');
		const id = (await suggest(author.page, 17, 17, `Withdraw support ${run}`)).body!.id as string;
		const signalOps = ['bill-withdraw', 'unsupport', 'markup-withdraw'];
		// Signed out, with scripts: none.
		const anon = await browser.newContext({ baseURL: flow, serviceWorkers: 'block' });
		const visitor = await anon.newPage();
		for (const path of [BILL, `/suggestions/${id}`]) {
			await visitor.goto(path);
			await visitor.waitForTimeout(500);
			for (const op of signalOps)
				await expect(visitor.locator(`a[data-write="${op}"]`)).toHaveCount(0);
		}
		// Signed in with scripts, nothing to withdraw yet: none; after supporting, the Withdraw shows.
		await backer.page.goto(`/suggestions/${id}`);
		await expect(backer.page.locator('a[data-write="support"]')).toBeVisible();
		await expect(backer.page.locator('a[data-write="unsupport"]')).toHaveCount(0);
		const sup = await api(backer.page, 'PUT', `/v1/signals/support/${id}`, { value: 'support' });
		expect(sup.status).toBe(200);
		const bill = await api(backer.page, 'PUT', `/v1/signals/bill_signal/${BILL_ID}`, {
			value: 'support'
		});
		expect(bill.status).toBe(200);
		await backer.page.reload();
		await expect(backer.page.locator('a[data-write="unsupport"]')).toBeVisible();
		await backer.page.goto(BILL);
		await expect(backer.page.locator('a[data-write="bill-withdraw"]')).toBeVisible();
		// Without scripts: none, even signed in with something to withdraw.
		const plain = await browser.newContext({
			baseURL: flow,
			javaScriptEnabled: false,
			serviceWorkers: 'block'
		});
		const noScript = await plain.newPage();
		await signIn(noScript, 'Steward');
		for (const path of [BILL, `/suggestions/${id}`]) {
			await noScript.goto(path);
			for (const op of signalOps)
				await expect(noScript.locator(`a[data-write="${op}"]`)).toHaveCount(0);
		}
		// The way without scripts: the signals page lists them, each with a Withdraw form.
		await noScript.goto(`${write}/account/signals`);
		const list = noScript.getByTestId('my-signals');
		const mine = list.locator('li', { hasText: id });
		await expect(mine.getByRole('button', { name: 'Withdraw' })).toBeVisible();
		await expect(
			list.locator('li', { hasText: BILL_ID }).getByRole('button', { name: 'Withdraw' }).first()
		).toBeVisible();
		await mine.getByRole('button', { name: 'Withdraw' }).click();
		await noScript.goto(`${write}/account/signals`);
		await expect(noScript.getByTestId('my-signals').locator('li', { hasText: id })).toHaveCount(0);
		await api(backer.page, 'DELETE', `/v1/signals/bill_signal/${BILL_ID}`);
		for (const c of [author.ctx, backer.ctx, anon, plain]) await c.close();
	});
});
