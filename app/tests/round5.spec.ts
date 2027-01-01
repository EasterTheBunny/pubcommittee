import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test';

// M2-26, the operator's walkthrough round 5, on the local stack (FLOW_URL is the app, WRITE_URL is write-api,
// READ_URL is read-api): one test per decision of design/tasks/m2/26-walkthrough-round-5.md, scripts on and off
// where the page differs. Items are written as the seeded accounts at the stand-in providers (the tester, the
// steward and the moderator of Google; the steward and the moderator of Facebook are other accounts), with
// words unique to each run.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
const read = (process.env.READ_URL ?? 'http://localhost:8080').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
test.use({ baseURL: flow, serviceWorkers: 'block' });

const BILL_ID = process.env.FLOW_BILL ?? 'us-119-hr-4313';
const BILL = `/bills/${BILL_ID}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
const run = Date.now().toString(36);
const PENDING =
	"A steward's wording fix is waiting for the author's decision. " +
	'Steward actions on this suggested edit resume once the author accepts or rejects it.';

type Provider = 'Google' | 'Facebook';
type Who = 'Tester' | 'Steward' | 'Moderator';
const persona = { Tester: /^Tester/, Steward: /^Steward/, Moderator: /^Moderator/ };

async function actor(
	browser: Browser,
	who: Who,
	provider: Provider = 'Google',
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
	await page.getByRole('link', { name: `Sign in with ${provider}` }).click();
	await page.getByRole('link', { name: persona[who] }).click();
	await page.waitForURL((u) => u.origin === new URL(flow!).origin);
	return { ctx, page };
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

const suggest = async (page: Page, line: number, title: string) =>
	(
		await api(page, 'POST', '/v1/suggestions', {
			anchor: { bill: BILL_ID, code: 'rh', section: SECTION, from: line, to: line },
			title,
			replacement: `plain words ${title}`,
			reason: 'because'
		})
	).body!.id as string;
const act = (page: Page, id: string, body: unknown) =>
	api(page, 'POST', `/v1/steward/suggestions/${id}/actions`, body);
const decide = (page: Page, id: string, decision: 'accept' | 'reject') =>
	api(page, 'POST', `/v1/suggestions/${id}/wording-fix`, { decision });
const FIX = (n: string) => ({
	action: 'offer-wording-fix',
	note: `Plainer ${run}`,
	wording_fix: { replacement: `Each clinic shall post hours ${n} ${run}` }
});
const readSuggestion = async (page: Page, id: string) =>
	(await page.request.get(`${read}/v1/suggestions/${id}`)).json();
const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');
const popup = (scope: Page | ReturnType<Page['locator']>) => scope.getByTestId('confirm-popup');

// The history as the page shows it, by text of each entry.
async function history(page: Page, id: string): Promise<string[]> {
	await page.goto(`/suggestions/${id}`);
	await page.reload();
	return page.getByTestId('steward-history').getByTestId('steward-entry').allInnerTexts();
}

test.describe('several stewards and the author on one suggested edit', () => {
	test('1. two stewards each mark an edit well formed with their own notes; both entries show, with and without scripts', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const one = await actor(browser, 'Steward');
		const two = await actor(browser, 'Steward', 'Facebook');
		const id = await suggest(author.page, 14, `Two stewards ${run}`);
		const a = await act(one.page, id, { action: 'mark-well-formed', note: `First look ${run}` });
		const b = await act(two.page, id, { action: 'mark-well-formed', note: `Second look ${run}` });
		expect([a.status, b.status]).toEqual([200, 200]);
		expect(a.body!.actor_role).not.toBe(b.body!.actor_role);
		for (const scripts of [true, false]) {
			const ctx = await author.page.context().browser()!.newContext({
				baseURL: flow,
				javaScriptEnabled: scripts,
				serviceWorkers: 'block'
			});
			const page = await ctx.newPage();
			await page.goto(`/suggestions/${id}`);
			const rows = page.getByTestId('steward-history').getByTestId('steward-entry');
			await expect(rows, `scripts ${scripts}`).toHaveCount(2);
			await expect(rows.nth(0)).toContainText(`First look ${run}`);
			await expect(rows.nth(1)).toContainText(`Second look ${run}`);
			await ctx.close();
		}
		for (const c of [author.ctx, one.ctx, two.ctx]) await c.close();
	});

	test('2. while a wording fix is pending the second steward sees the sentence, not the actions; the API refuses with it; after the author decides the action goes through', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const one = await actor(browser, 'Steward');
		const two = await actor(browser, 'Steward', 'Facebook');
		const id = await suggest(author.page, 15, `Pending fix ${run}`);
		expect((await act(one.page, id, FIX('a'))).status).toBe(200);

		// With scripts: the panel says it and offers no steward action.
		await two.page.goto(`/suggestions/${id}`);
		await two.page.reload();
		await expect(two.page.getByTestId('steward-fix-pending')).toHaveText(PENDING);
		await expect(two.page.locator('a[data-write="steward"]')).toHaveCount(0);
		// The API refuses every action, for either steward, with the same reason.
		for (const s of [one, two]) {
			for (const body of [{ action: 'mark-well-formed' }, { action: 'flag-changed' }, FIX('b')]) {
				const r = await act(s.page, id, body);
				expect(r.status).toBe(409);
				expect(r.body!.detail).toBe(PENDING);
			}
		}
		// Without scripts: the form page opens with the sentence, and sending it says the same.
		const plain = await two.ctx.browser()!.newContext({ baseURL: flow, javaScriptEnabled: false });
		const pp = await plain.newPage();
		await pp.goto(BILL);
		await pp.getByTestId('account-link').click();
		await pp.getByRole('link', { name: 'Sign in with Facebook' }).click();
		await pp.getByRole('link', { name: persona.Steward }).click();
		await pp.goto(
			`${write}/forms/steward?id=${id}&next=${encodeURIComponent(`${flow}/suggestions/${id}`)}`
		);
		await expect(pp.getByTestId('form-error')).toHaveText(PENDING);
		await pp.getByLabel('Action', { exact: true }).selectOption('mark-well-formed');
		await pp.getByRole('button', { name: 'Apply action' }).click();
		await expect(pp.getByTestId('form-error')).toHaveText(PENDING);
		await plain.close();

		// The author decides; then the second steward's action succeeds and both are in the history.
		expect((await decide(author.page, id, 'reject')).status).toBe(200);
		const ok = await act(two.page, id, {
			action: 'mark-well-formed',
			note: `After the fix ${run}`
		});
		expect(ok.status).toBe(200);
		const rows = await history(two.page, id);
		expect(rows).toHaveLength(3);
		expect(rows[0]).toContain('offered a wording fix');
		expect(rows[1]).toContain('the author rejected the wording fix');
		expect(rows[2]).toContain('marked well formed');
		for (const c of [author.ctx, one.ctx, two.ctx]) await c.close();
	});

	test('3. the author accepting or rejecting a fix is a dated entry; a fix offered after a rejection is its own entry; the offered words stay private', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const steward = await actor(browser, 'Steward');
		const id = await suggest(author.page, 16, `Decisions ${run}`);
		expect((await act(steward.page, id, FIX('a'))).status).toBe(200);
		expect((await decide(author.page, id, 'reject')).status).toBe(200);
		// The same steward offers again on the same day with the same note: its own entry.
		expect((await act(steward.page, id, FIX('b'))).status).toBe(200);
		expect((await decide(author.page, id, 'accept')).status).toBe(200);

		const expected = [
			'offered a wording fix to the author',
			'the author rejected the wording fix',
			'offered a wording fix to the author',
			'the author accepted the wording fix'
		];
		const today = new Date().toISOString().slice(0, 10);
		for (const scripts of [true, false]) {
			const ctx = await author.page.context().browser()!.newContext({
				baseURL: flow,
				javaScriptEnabled: scripts,
				serviceWorkers: 'block'
			});
			const page = await ctx.newPage();
			await page.goto(`/suggestions/${id}`);
			const rows = page.getByTestId('steward-history').getByTestId('steward-entry');
			await expect(rows, `scripts ${scripts}`).toHaveCount(4);
			for (const [i, words] of expected.entries()) {
				await expect(rows.nth(i).getByTestId('steward-action')).toHaveText(words);
			}
			await expect(rows.nth(1)).toContainText('the author rejected');
			await expect(rows.nth(1).locator('time')).toHaveText(/^\d{4}-\d{2}-\d{2}$/);
			await expect(rows.nth(1).getByTestId('steward-role')).toHaveCount(0);
			await expect(rows.nth(3).getByTestId('steward-role')).toHaveCount(0);
			expect(await rows.nth(3).locator('time').textContent()).toBe(today);
			// The rejected wording is on no public page (the accepted one is the new revision).
			await expect(page.locator('body')).not.toContainText(`Each clinic shall post hours a ${run}`);
			await ctx.close();
		}
		const api5 = await readSuggestion(author.page, id);
		expect(api5.steward_actions).toHaveLength(4);
		expect(JSON.stringify(api5.steward_actions)).not.toContain('Each clinic');
		expect(api5.steward_actions[1].by_author).toBe(true);
		expect(api5.steward_actions[1].actor_role).toBeUndefined();
		// The public log lists the decisions too.
		const log = await (
			await author.page.request.get(`${read}/v1/moderation-log?subject=suggestion/${id}`)
		).json();
		expect(
			log.items.filter((e: { reason: string }) => /^the author (accepted|rejected)/.test(e.reason))
		).toHaveLength(2);
		for (const c of [author.ctx, steward.ctx]) await c.close();
	});
});

test.describe('every moderator action asks first', () => {
	test('4. remove in the app: the button opens a popup naming the action, the item and the rule; Cancel sends nothing; Confirm removes', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const id = await suggest(author.page, 17, `Confirm remove ${run}`);
		// A steward note adds a second remove control to the page: each opens its own popup.
		const steward = await actor(browser, 'Steward');
		expect(
			(await act(steward.page, id, { action: 'mark-well-formed', note: `A note ${run}` })).status
		).toBe(200);
		await steward.ctx.close();
		const { ctx, page } = await actor(browser, 'Moderator');
		await page.goto(`/suggestions/${id}`);
		await page.reload();
		await page.getByTestId('staff-actions').locator('a[data-write="remove"]').click();
		await dialog(page).getByLabel('Rule').selectOption('spam');
		await dialog(page).getByRole('button', { name: 'Remove item' }).click();
		const pop = popup(dialog(page));
		await expect(pop).toBeVisible();
		await expect(pop).toContainText('remove');
		await expect(pop).toContainText(`suggestion/${id}`);
		await expect(pop).toContainText('spam');
		await expect(pop).toContainText('public moderation log');
		await pop.getByRole('button', { name: 'Cancel' }).click();
		await expect(pop).toBeHidden();
		expect((await readSuggestion(page, id)).state).toBe('visible');
		// Enter in a field does not send either.
		await dialog(page).getByLabel('Reason').fill('not yet');
		await dialog(page).getByLabel('Reason').press('Enter');
		await expect(pop).toBeHidden();
		expect((await readSuggestion(page, id)).state).toBe('visible');
		await dialog(page).getByRole('button', { name: 'Remove item' }).click();
		await pop.getByRole('button', { name: 'Confirm' }).click();
		await expect(page.getByTestId('item-gone')).toBeVisible();
		expect((await readSuggestion(page, id)).state).toBe('removed');
		await ctx.close();
		await author.ctx.close();
	});

	test('5. remove, suspend and dismiss on the form pages: no scripts, a popup, Cancel sends nothing, Confirm sends', async ({
		browser
	}) => {
		const author = await actor(browser, 'Tester');
		const flagger = await actor(browser, 'Steward');
		const a = await suggest(author.page, 18, `Form remove ${run}`);
		const b = await suggest(author.page, 19, `Form dismiss ${run}`);
		// The writer to suspend is another account (the Facebook tester), so the Google tester stays usable.
		const other = await actor(browser, 'Tester', 'Facebook');
		const c = await suggest(other.page, 20, `Form suspend ${run}`);
		expect(
			(await api(flagger.page, 'POST', '/v1/flags', { target: `suggestion/${b}`, rule: 'spam' }))
				.status
		).toBe(201);
		const { ctx, page } = await actor(browser, 'Moderator', 'Google', false);
		const here = `${write}/account/moderation`;
		const nextQ = encodeURIComponent(here);
		const sees = async (id: string) => (await readSuggestion(author.page, id)).state;

		// Remove.
		await page.goto(
			`${write}/forms/remove?target=${encodeURIComponent(`suggestion/${a}`)}&rule=spam&next=${nextQ}`
		);
		await page.getByRole('button', { name: 'Remove item', exact: true }).click();
		await expect(popup(page)).toBeVisible();
		await expect(popup(page)).toContainText(`suggestion/${a}`);
		await expect(popup(page)).toContainText('rule spam');
		await popup(page).getByRole('button', { name: 'Cancel' }).click();
		await expect(popup(page)).toBeHidden();
		expect(await sees(a)).toBe('visible');
		// Enter in a field of the form does not send it.
		await page.getByLabel('Reason').fill('only typing');
		await page.getByLabel('Reason').press('Enter');
		await expect(page).toHaveURL(/\/forms\/remove/);
		expect(await sees(a)).toBe('visible');
		await page.getByRole('button', { name: 'Remove item', exact: true }).click();
		await popup(page).getByRole('button', { name: 'Confirm' }).click();
		expect(await sees(a)).toBe('removed');

		// Dismiss, from the queue.
		await page.goto(here);
		const row = page
			.getByTestId('flags')
			.locator('li', { hasText: `suggestion/${b}` })
			.first();
		const dismiss = row.locator('xpath=following-sibling::li[1]');
		await dismiss.getByRole('button', { name: 'Dismiss', exact: true }).click();
		await expect(popup(dismiss)).toContainText(`dismiss the flag on suggestion/${b}`);
		await popup(dismiss).getByRole('button', { name: 'Cancel' }).click();
		await expect(page.getByTestId('flags').getByText(`suggestion/${b}`).first()).toBeVisible();
		await dismiss.getByRole('button', { name: 'Dismiss', exact: true }).click();
		await popup(dismiss).getByRole('button', { name: 'Confirm' }).click();
		await expect(page.getByTestId('flags').getByText(`suggestion/${b}`)).toHaveCount(0);

		// Suspend: Cancel first, so the writer is not suspended; the reason is needed before Confirm sends.
		await page.goto(
			`${write}/forms/suspend?target=${encodeURIComponent(`suggestion/${c}`)}&rule=spam&next=${nextQ}`
		);
		await page.getByRole('button', { name: 'Suspend author', exact: true }).click();
		await expect(popup(page)).toContainText('suspend the writer of');
		await popup(page).getByRole('button', { name: 'Cancel' }).click();
		await expect(page).toHaveURL(/\/forms\/suspend/);
		await page.getByRole('button', { name: 'Suspend author', exact: true }).click();
		await popup(page).getByRole('button', { name: 'Confirm' }).click();
		await expect(page.locator('input#f-reason:invalid')).toHaveCount(1);
		await expect(page).toHaveURL(/\/forms\/suspend/);
		// Escape dismisses the popup left open by the refused send.
		await page.keyboard.press('Escape');
		await expect(popup(page)).toBeHidden();
		await page.getByLabel('Reason').fill('testing the confirmation');
		await page.getByRole('button', { name: 'Suspend author', exact: true }).click();
		await popup(page).getByRole('button', { name: 'Confirm' }).click();
		await expect(page.getByTestId('action').first()).toContainText('suspension');
		// Lift it again, with its own confirmation, so the account is usable by later runs.
		await page.getByTestId('action').first().getByRole('link', { name: /^Undo/ }).click();
		await expect(page.getByTestId('confirm-popup')).toBeHidden();
		await page.getByLabel('Reason').fill('lifted');
		await page.getByRole('button', { name: 'Undo', exact: true }).click();
		await expect(popup(page)).toContainText('undo your suspension');
		await popup(page).getByRole('button', { name: 'Confirm' }).click();
		await expect(page.getByTestId('action').first()).toContainText('undone');
		for (const x of [ctx, author.ctx, flagger.ctx, other.ctx]) await x.close();
	});
});
