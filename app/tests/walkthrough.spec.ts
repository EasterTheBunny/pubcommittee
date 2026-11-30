import { expect, test, type Page } from '@playwright/test';
import { charterRules } from '../src/lib/rules.ts';

// M2-19, the operator's walkthrough fixes, on the local stack (FLOW_URL is the app, WRITE_URL is write-api):
// every seeded role signs in with either stand-in option; each role sees exactly the controls it may use; a
// suggested edit is linked at its lines, covers at most three lines unless the person is a steward, and has its
// own comment thread; every control shows pressed, busy, selected, and a result next to it; a markup request
// can be withdrawn; flag, remove, and suspend offer the charter's rule ids. Scripts on unless a test says not.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
test.use({ baseURL: flow, javaScriptEnabled: true });
test.describe.configure({ mode: 'serial' });

const BILL = `/bills/${process.env.FLOW_BILL ?? 'us-119-hr-4313'}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
// A line with nothing nested under it (one line), and the first line of the section (a large block).
const LINE = process.env.FLOW_LINE ?? '5';
const BLOCK_LINE = process.env.FLOW_BLOCK_LINE ?? '3';
// Four lines from there: a suggested edit keeps exactly the lines chosen (M2-24), so the limit is met by choosing
// more than three of them, not by the block a line starts.
const BLOCK_END = String(Number(BLOCK_LINE) + 3);

type Provider = 'Google' | 'Facebook';
const persona = {
	tester: /^Tester/,
	steward: /^Steward/,
	moderator: /^Moderator/
};

// Sign in at write-api's stand-in provider, then come back to the bill with the cookie set.
async function signIn(page: Page, provider: Provider, who: keyof typeof persona) {
	await page.goto(BILL);
	await page.getByTestId('account-link').click();
	await page.getByRole('link', { name: `Sign in with ${provider}` }).click();
	await page.getByRole('link', { name: persona[who] }).click();
	await page.goto(BILL);
	await expect(page.getByTestId('signed-in-as')).toBeVisible();
}

const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');
const linesPage = (line = LINE) => `${BILL}/s/${SECTION}/l/${line}`;

// Opens the suggestion form from a line's address and publishes; returns the suggestion's address.
async function suggest(page: Page, title: string, line = LINE) {
	await page.goto(linesPage(line));
	await page.getByTestId('range-actions').locator('a[data-write="suggest"]').click();
	await dialog(page).getByLabel('Short title').fill(title);
	await dialog(page).getByLabel('Replacement words').fill('publish the weekday hours online');
	await dialog(page).getByLabel('Why').fill('People need to find them');
	await dialog(page).getByRole('button', { name: 'Publish suggested edit' }).click();
	await expect(page).toHaveURL(/\/suggestions\/[^/?]+\?written=suggest$/);
	return new URL(page.url()).pathname;
}

let suggestionPath = '';

for (const [provider, who] of [
	['Facebook', 'steward'],
	['Facebook', 'moderator'],
	['Facebook', 'tester'],
	['Google', 'steward'],
	['Google', 'moderator']
] as [Provider, keyof typeof persona][]) {
	test(`the ${who} signs in with ${provider}`, async ({ page }) => {
		await signIn(page, provider, who);
		// write-api knows the person by their roles: the steward and the moderator are invited on both options.
		const roles = await page.evaluate(async (api) => {
			const me = await (await fetch(`${api}/v1/me`, { credentials: 'include' })).json();
			return me.roles ?? [];
		}, write);
		expect(roles).toEqual(who === 'tester' ? [] : [who]);
	});
}

test('a tester wrote a suggested edit: author controls, no flag, no steward or moderator controls', async ({
	page
}) => {
	await signIn(page, 'Facebook', 'tester');
	suggestionPath = await suggest(page, 'Walkthrough edit');
	// Owner controls are drawn only with scripts, after the page confirms the author: wait for that.
	await expect(page.getByTestId('signed-in-as')).toBeVisible();
	const author = page.getByTestId('author-actions');
	await expect(author).toBeVisible();
	for (const op of ['revise', 'withdraw-suggestion']) {
		await expect(author.locator(`a[data-write="${op}"]`)).toBeVisible();
	}
	await expect(page.getByTestId('other-actions')).toHaveCount(0);
	await expect(page.locator('a[data-write="flag"]')).toHaveCount(0);
	await expect(page.getByTestId('staff-actions')).toHaveCount(0);
	for (const op of ['steward', 'remove', 'suspend']) {
		await expect(page.locator(`a[data-write="${op}"]`)).toHaveCount(0);
	}
	// Support is open to any invited account, the author included (the API accepts it).
	await expect(page.locator('a[data-write="support"]')).toBeVisible();
});

test('a comment on the suggested edit shows on its page and thread, never in the bill view', async ({
	page
}) => {
	await signIn(page, 'Facebook', 'tester');
	await page.goto(suggestionPath);
	await page.locator('a[data-write="suggestion-comment"]').click();
	await dialog(page).getByLabel('Your comment').fill('A comment on the suggestion itself');
	await dialog(page).getByRole('button', { name: 'Publish comment' }).click();
	const box = page.getByTestId('suggestion-comments');
	await expect(box.getByTestId('comments')).toContainText('A comment on the suggestion itself');
	// Next to the control, not only at the top of the page.
	await expect(
		box.locator('[data-testid="write-status"][data-op="suggestion-comment"]')
	).toContainText('Your comment is published');
	// Your own comment: withdraw, no flag.
	await expect(box.locator('a[data-write="withdraw-comment"]')).toBeVisible();
	await expect(box.locator('a[data-write="flag"]')).toHaveCount(0);

	// Its thread page shows it too.
	await box.getByTestId('suggestion-thread-link').click();
	await expect(page.getByTestId('comments')).toContainText('A comment on the suggestion itself');
	await expect(page.getByTestId('thread-suggestion-link')).toBeVisible();

	// The bill view links the section's suggestions page from the section header (not in line) and draws
	// no comment of the suggested edit in the text or the panel (M2-20).
	await page.goto(BILL);
	const id = suggestionPath.split('/').pop()!;
	await expect(page.locator(`#${SECTION}`).getByTestId('section-review-link')).toContainText(
		'suggestion'
	);
	await expect(page.locator(`[data-suggestion-link="${id}"]`)).toHaveCount(0);
	// Neither the text, the review panels beside it, nor anything else on the bill page holds the comment.
	await expect(page.locator('body')).not.toContainText('A comment on the suggestion itself');
	await expect(page.locator('a[data-write="suggest"]')).toHaveCount(0);
});

test('a steward sees the steward action and the flag, not the author or moderator controls', async ({
	page
}) => {
	await signIn(page, 'Facebook', 'steward');
	await page.goto(suggestionPath);
	await expect(page.getByTestId('other-actions').locator('a[data-write="flag"]')).toBeVisible();
	await expect(page.getByTestId('staff-actions').locator('a[data-write="steward"]')).toBeVisible();
	await expect(page.getByTestId('author-actions')).toHaveCount(0);
	for (const op of ['revise', 'withdraw-suggestion', 'remove', 'suspend']) {
		await expect(page.locator(`a[data-write="${op}"]`)).toHaveCount(0);
	}
});

test('a moderator sees remove and suspend and the flag, not the steward or author controls', async ({
	page
}) => {
	await signIn(page, 'Google', 'moderator');
	await page.goto(suggestionPath);
	const staff = page.getByTestId('staff-actions');
	await expect(staff.locator('a[data-write="remove"]')).toBeVisible();
	await expect(staff.locator('a[data-write="suspend"]')).toBeVisible();
	await expect(page.locator('a[data-write="flag"]').first()).toBeVisible();
	await expect(page.locator('a[data-write="steward"]')).toHaveCount(0);
	await expect(page.getByTestId('author-actions')).toHaveCount(0);
});

test('a suggested edit covers at most three lines unless the person is a steward', async ({
	page
}) => {
	await signIn(page, 'Facebook', 'tester');
	// The selection stops at the bar: a long block offers no suggested edit and says why.
	await page.goto(`${BILL}#${SECTION}-l${BLOCK_LINE}-${BLOCK_END}`);
	const bar = page.getByRole('region', { name: 'Selected lines' });
	await expect(bar.getByTestId('selection-limit')).toContainText('at most 3 lines');
	await expect(bar.locator('a[data-write="suggest"]')).toHaveCount(0);
	await expect(bar.locator('a[data-write="comment"]')).toBeVisible();

	// The API refuses it too, with a clear message; the request is sent as the page would.
	const asked = await page.evaluate(
		async ({ api, anchor }) => {
			const me = await (await fetch(`${api}/v1/me`, { credentials: 'include' })).json();
			const res = await fetch(`${api}/v1/suggestions`, {
				method: 'POST',
				credentials: 'include',
				headers: { 'content-type': 'application/json', 'x-csrf-token': me.csrf_token },
				body: JSON.stringify({ anchor, title: 'Too long', replacement: 'x', reason: 'y' })
			});
			return { status: res.status, body: await res.json() };
		},
		{
			api: write,
			anchor: {
				bill: (BILL.match(/bills\/([^/]+)/) ?? [])[1],
				code: 'rh',
				section: SECTION,
				from: Number(BLOCK_LINE),
				to: Number(BLOCK_END)
			}
		}
	);
	expect(asked.status).toBe(400);
	expect(asked.body.detail).toContain('at most 3 lines');

	// A steward has no limit, and is told that more reads poorly on a phone.
	const steward = await page.context().browser()!.newContext({ baseURL: flow });
	const sp = await steward.newPage();
	await signIn(sp, 'Google', 'steward');
	await sp.goto(`${BILL}#${SECTION}-l${BLOCK_LINE}-${BLOCK_END}`);
	const sbar = sp.getByRole('region', { name: 'Selected lines' });
	await expect(sbar.getByTestId('selection-limit')).toContainText('reads poorly on a phone');
	await sbar.locator('a[data-write="suggest"]').click();
	await expect(dialog(sp).getByTestId('form-hint')).toContainText('reads poorly on a phone');
	await dialog(sp).getByLabel('Short title').fill('Steward long edit');
	await dialog(sp).getByLabel('Why').fill('A whole block');
	await dialog(sp).getByRole('button', { name: 'Publish suggested edit' }).click();
	await expect(sp).toHaveURL(/\/suggestions\/[^/?]+\?written=suggest$/);
	await steward.close();
});

test('every control shows busy, selected, and its result next to it', async ({ page }) => {
	await signIn(page, 'Facebook', 'tester');
	await page.route(`${write}/v1/signals/**`, async (route) => {
		await new Promise((r) => setTimeout(r, 700));
		await route.continue();
	});
	const box = page.getByTestId('bill-signal');
	const support = box.locator('a[data-write="bill-support"]');
	const oppose = box.locator('a[data-write="bill-oppose"]');
	const withdraw = box.locator('a[data-write="bill-withdraw"]');
	const status = (op: string) => box.locator(`[data-testid="write-status"][data-op="${op}"]`);

	// Pressed: the control moves while the mouse is down.
	await support.hover();
	await page.mouse.down();
	expect(await support.evaluate((el) => getComputedStyle(el).transform)).not.toBe('none');
	await page.mouse.move(0, 0);
	await page.mouse.up();

	await support.click();
	await expect(support).toHaveAttribute('aria-busy', 'true');
	await expect(support).toHaveAttribute('aria-pressed', 'true');
	await expect(support).not.toHaveAttribute('aria-busy', 'true');
	await expect(oppose).toHaveAttribute('aria-pressed', 'false');
	await expect(status('bill-support')).toContainText('Your signal is recorded');

	// Switching moves the selected state and the result.
	// Oppose opens its reasons (all optional, M2-23); sending the form with none is a plain Oppose.
	await oppose.click();
	await dialog(page).getByRole('button', { name: 'Oppose the bill' }).click();
	await expect(oppose).toHaveAttribute('aria-pressed', 'true');
	await expect(support).toHaveAttribute('aria-pressed', 'false');
	await expect(status('bill-oppose')).toContainText('Your signal is recorded');
	await expect(status('bill-support')).toHaveText('');

	// The state comes from the person's own list after a reload.
	await page.reload();
	await expect(oppose).toHaveAttribute('aria-pressed', 'true');
	await expect(support).toHaveAttribute('aria-pressed', 'false');

	// Withdraw: nothing selected, the withdraw control goes, the result stays.
	await withdraw.click();
	await expect(oppose).toHaveAttribute('aria-pressed', 'false');
	await expect(withdraw).toHaveCount(0);
	await expect(status('bill-withdraw')).toContainText('Your signal is withdrawn');

	// Support on a suggested edit is a toggle too.
	await page.unroute(`${write}/v1/signals/**`);
	await page.goto(suggestionPath);
	const sup = page.locator('a[data-write="support"]');
	await sup.click();
	await expect(sup).toHaveAttribute('aria-pressed', 'true');
	await page.reload();
	await expect(sup).toHaveAttribute('aria-pressed', 'true');
	await page.locator('a[data-write="unsupport"]').click();
	await expect(sup).toHaveAttribute('aria-pressed', 'false');
});

test('a markup request is selected on the catalog card and the bill page, and can be withdrawn', async ({
	page
}) => {
	await signIn(page, 'Facebook', 'tester');
	await page.goto('/catalog');
	const card = page
		.locator('article')
		.filter({ has: page.locator('a[data-write="markup-request"]') })
		.first();
	const id = new URL(
		(await card.locator('a[data-write="markup-request"]').getAttribute('href'))!
	).searchParams.get('id')!;
	const ask = card.locator('a[data-write="markup-request"]');
	const withdraw = card.locator('a[data-write="markup-withdraw"]');
	await expect(withdraw).toHaveCount(0);
	await ask.click();
	await dialog(page).getByRole('button', { name: 'Request markup' }).click();
	await expect(ask).toHaveAttribute('aria-pressed', 'true');
	await expect(withdraw).toBeVisible();
	await expect(
		card.locator('[data-testid="write-status"][data-op="markup-request"]')
	).toContainText('Your markup request is recorded');

	// The same state on the bill's own page, and after a reload.
	await page.goto(`/bills/${id}`);
	await expect(page.locator('a[data-write="markup-request"]')).toHaveAttribute(
		'aria-pressed',
		'true'
	);
	await page.locator('a[data-write="markup-withdraw"]').click();
	await expect(page.locator('a[data-write="markup-request"]')).toHaveAttribute(
		'aria-pressed',
		'false'
	);
	await expect(page.locator('a[data-write="markup-withdraw"]')).toHaveCount(0);
	await page.goto('/catalog');
	await expect(
		page.locator('article').locator(`a[data-write="markup-request"][href*="id=${id}&"]`)
	).toHaveAttribute('aria-pressed', 'false');
});

test('flag, remove, and suspend offer the charter rule ids', async ({ page }) => {
	const options = ['', ...charterRules];
	// A steward flags with a chosen rule.
	await signIn(page, 'Facebook', 'steward');
	await page.goto(suggestionPath);
	await page.getByTestId('other-actions').locator('a[data-write="flag"]').click();
	const select = dialog(page).getByLabel('Rule');
	expect(
		await select.locator('option').evaluateAll((o) => o.map((x) => (x as HTMLOptionElement).value))
	).toEqual(options);
	await dialog(page).getByRole('button', { name: 'Send flag' }).click();
	// Nothing is chosen by default: the blank choice is refused before anything is sent.
	await expect(dialog(page)).toBeVisible();
	await select.selectOption('harassment');
	await dialog(page).getByRole('button', { name: 'Send flag' }).click();
	await expect(
		page.getByTestId('other-actions').locator('[data-testid="write-status"][data-op="flag"]')
	).toContainText('Your flag was sent');

	// The no-script form pages offer the same choice.
	for (const op of ['flag', 'remove', 'suspend']) {
		await page.goto(`${write}/forms/${op}?target=suggestion/x&next=${encodeURIComponent(flow!)}`);
		const values = await page
			.locator('select[name="rule"] option')
			.evaluateAll((o) => o.map((x) => (x as HTMLOptionElement).value));
		expect(values, op).toEqual(options);
	}

	// A moderator removes the suggested edit under a rule picked from the list.
	const mod = await page.context().browser()!.newContext({ baseURL: flow });
	const mp = await mod.newPage();
	await signIn(mp, 'Facebook', 'moderator');
	await mp.goto(suggestionPath);
	await mp.getByTestId('staff-actions').locator('a[data-write="remove"]').click();
	const rule = dialog(mp).getByLabel('Rule');
	expect(
		await rule.locator('option').evaluateAll((o) => o.map((x) => (x as HTMLOptionElement).value))
	).toEqual(options);
	await rule.selectOption('spam');
	// A moderator action asks first (M2-26): the button opens a popup, and "Confirm" sends.
	await dialog(mp).getByRole('button', { name: 'Remove item' }).click();
	await dialog(mp).getByTestId('confirm-popup').getByRole('button', { name: 'Confirm' }).click();
	await expect(mp.getByTestId('item-gone')).toBeVisible();
	await mod.close();
});

test.describe('without scripts', () => {
	test.use({ javaScriptEnabled: false });

	test('the lines page offers a suggested edit for one line and says why not for a long block', async ({
		page
	}) => {
		await page.goto(linesPage());
		await expect(
			page.getByTestId('range-actions').locator('a[data-write="suggest"]')
		).toBeVisible();
		await page.goto(linesPage(`${BLOCK_LINE}-${BLOCK_END}`));
		await expect(
			page.getByTestId('range-actions').locator('a[data-write="comment"]')
		).toBeVisible();
		await expect(page.getByTestId('range-actions').locator('a[data-write="suggest"]')).toHaveCount(
			0
		);
		await expect(page.getByTestId('selection-limit')).toContainText('at most 3 lines');
	});

	test('the form page refuses a long suggested edit with a clear message', async ({ page }) => {
		await page.goto(
			`${write}/forms/suggest?bill=us-119-hr-4313&code=rh&section=${SECTION}&from=${BLOCK_LINE}&to=${BLOCK_END}&next=${encodeURIComponent(flow + BILL)}`
		);
		await page.getByRole('link', { name: 'Sign in with Facebook' }).click();
		await page.getByRole('link', { name: persona.tester }).click();
		await page.getByLabel('Short title').fill('Too long');
		await page.getByLabel('Why').fill('A whole block');
		await page.getByRole('button', { name: 'Publish suggested edit' }).click();
		await expect(page.locator('body')).toContainText('at most 3 lines');
	});
});
