import { expect, test, type Page } from '@playwright/test';

// The M2-15 flow on the local stack (read-api, write-api on the stand-in provider, the app), with scripts
// off and on: a tester signs in, comments, suggests, supports, switches a bill signal, revises a supported
// edit (any revision is accepted; the suggestion becomes "edited"), withdraws, and opens the inbox. Every
// write is a form that write-api serves; the app only links to it. Owner controls need scripts, so without
// them the revise and withdraw go through write-api's account items page. FLOW_URL is the app, WRITE_URL is write-api.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');

// A bill and section the local seed holds (scripts/local.sh seed); FLOW_BILL and FLOW_SECTION override them.
const BILL = `/bills/${process.env.FLOW_BILL ?? 'us-119-hr-4313'}/v/rh`;
const SECTION = process.env.FLOW_SECTION ?? 's3';
// A suggested edit starts from a line (M2-19). A line with nothing nested under it is one line; FLOW_LINE overrides it.
const LINE = process.env.FLOW_LINE ?? '5';

async function signInIfAsked(page: Page) {
	const signIn = page.getByTestId('signin-google');
	if (await signIn.count()) {
		await page.getByRole('link', { name: 'Sign in with Google' }).click();
		await page.getByRole('link', { name: /^Tester/ }).click();
	}
}

// Scripts on is write-fetch.spec.ts: signed in, the same links open an in-page form and write by fetch.
for (const scripts of [false]) {
	test.describe(`scripts ${scripts ? 'on' : 'off'}`, () => {
		test.use({ baseURL: flow, javaScriptEnabled: scripts });

		test('sign in, comment, suggest, support, signal, accepted revision, withdraw, inbox', async ({
			page
		}) => {
			const tag = scripts ? 'scripted' : 'plain';
			const panel = () => page.locator(`[data-testid="review-panel"][data-section="${SECTION}"]`);

			// Comment: the app links to the form; sign-in comes first and returns to the form.
			await page.goto(BILL);
			await panel().locator('a[data-write="comment"]').click();
			expect(page.url().startsWith(write)).toBe(true);
			await signInIfAsked(page);
			await expect(page.getByTestId('public-warning')).toContainText(
				'Comments and suggested edits are public'
			);
			await page.getByLabel('Last line').fill(await page.getByLabel('First line').inputValue());
			await page.getByLabel('Your comment').fill(`Comment from the ${tag} run`);
			await page.getByRole('button', { name: 'Publish comment' }).click();
			await expect(page).toHaveURL(/\/threads\/[^/?]+\?written=comment$/);
			await expect(page.locator('[data-testid="write-status"][data-op="comment"]')).toContainText(
				'Your comment is published'
			);
			await expect(page.getByTestId('written-notice')).toHaveCount(0);
			await expect(page.getByTestId('comments')).toContainText(`Comment from the ${tag} run`);

			// The comment shows in line in the bill text, under the last line it targets (M2-20).
			// (The bill page may be cached for a minute: a reload asks again.)
			await page.goto(BILL);
			await page.reload();
			await expect(
				page
					.locator(`#${SECTION}`)
					.getByTestId('inline-thread')
					.filter({
						hasText: `Comment from the ${tag} run`
					})
					.first()
			).toBeVisible();

			// Suggest an edit: from a line's address, not from the section (M2-19).
			await page.goto(BILL);
			await expect(panel().locator('a[data-write="suggest"]')).toHaveCount(0);
			await page.goto(`${BILL}/s/${SECTION}/l/${LINE}`);
			await page.getByTestId('range-actions').locator('a[data-write="suggest"]').click();
			await expect(page.getByLabel('First line')).toHaveValue(LINE);
			await page.getByLabel('Short title').fill(`Edit ${tag}`);
			await page.getByLabel('Replacement words').fill('publish the weekday hours online');
			await page.getByLabel('Why').fill('People need to find them');
			await page.getByRole('button', { name: 'Publish suggested edit' }).click();
			await expect(page).toHaveURL(/\/suggestions\/[^/?]+\?written=suggest$/);
			await expect(page.getByTestId('suggestion-user')).toContainText(`Edit ${tag}`);
			const suggestionUrl = page.url().split('?')[0];

			// Support it; a count is never shown from the write (only a published batch count).
			await page.locator('a[data-write="support"]').click();
			await page.getByRole('button', { name: 'Support', exact: true }).click();
			const supported = page.locator('[data-testid="write-status"][data-op="support"]');
			await expect(supported).toContainText('Your support is recorded');
			await expect(supported).not.toContainText(/\d/);
			await expect(page.locator('a[data-write="support"]')).toHaveAttribute('aria-pressed', 'true');
			// The withdraw link is script-only (M2-24): without scripts it is not on the page at all.
			await expect(page.locator('a[data-write="unsupport"]')).toHaveCount(0);
			await expect(page.getByTestId('support-count')).toContainText('No count is published yet');

			// A revision that removes words of a supported edit is accepted. Without scripts the revise link
			// is on write-api's account items page, the one place a person's own suggestions are listed.
			// Each row's revise link is its own list item, so it is found by the suggestion's id in the address.
			const suggestionId = suggestionUrl.split('/').pop()!;
			await page.goto(`${write}/account/items`);
			await page.locator(`a[href*="/forms/revise?"][href*="id=${suggestionId}&"]`).first().click();
			await page.getByLabel('Replacement words').fill('post the hours on a website');
			await page.getByRole('button', { name: 'Publish revision' }).click();
			await expect(page).toHaveURL(/written=revise/);
			// The suggestion now shows its new words.
			await page.goto(suggestionUrl);
			await expect(page.locator('body')).toContainText('post the hours on a website');

			// A bill signal switches directly between support and oppose. Its Withdraw is script-only (M2-24): the
			// signals page below withdraws it.
			await page.goto(BILL);
			for (const [op, button] of [
				['bill-support', 'Support the bill'],
				['bill-oppose', 'Oppose the bill']
			]) {
				await page.getByTestId('bill-signal').locator(`a[data-write="${op}"]`).click();
				await page.getByRole('button', { name: button }).click();
				// Without scripts the return address marks the chosen control selected, and says so at the control.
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

			await expect(
				page.getByTestId('bill-signal').locator('a[data-write="bill-withdraw"]')
			).toHaveCount(0);

			// My signals page lists the support and withdraws it.
			await page.getByTestId('account-link').click();
			await page.getByRole('link', { name: 'Your signals and markup requests' }).click();
			await expect(page.getByTestId('my-signals')).toContainText('Support for suggested edit');
			await page
				.getByTestId('my-signals')
				.getByRole('button', { name: 'Withdraw' })
				.first()
				.click();

			// The inbox opens from the account page and from the app's /inbox address.
			await page.goto('/inbox');
			await page.getByTestId('inbox-link').click();
			await expect(page.getByRole('heading', { name: 'Inbox' })).toBeVisible();

			// Withdraw the suggested edit from write-api's account items page (no scripts on the app page).
			await page.goto(`${write}/account/items`);
			const row = page
				.getByTestId('my-items')
				.locator('li', { has: page.locator(`a[href$="/suggestions/${suggestionId}"]`) });
			await row.getByRole('button', { name: 'Withdraw' }).click();
			await expect(row).toHaveCount(0);
		});
	});
}
