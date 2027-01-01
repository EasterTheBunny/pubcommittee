import { expect, test } from '@playwright/test';

// The bill view, round 2 (M2-20), on the stub read-api (STUB_URL), with scripts on and off, at desktop and
// phone widths (the phone project runs this file too). Review items are the stub's: two suggested edits and one
// line comment thread on Sec. 2 of the second version, plus the suggested edit's own thread.
const stub = process.env.STUB_URL;
test.skip(!stub, 'STUB_URL not set');
test.use({ baseURL: stub });

const BILL = '/bills/us-119-hr-1';
const RH = `${BILL}/v/rh`;
// The app writes relative addresses (`../../bills/...`); compare where they end.
const ends = (path: string) => new RegExp(`${path.slice(1)}$`);

for (const scripts of [true, false]) {
	test.describe(`scripts ${scripts ? 'on' : 'off'}`, () => {
		test.use({ javaScriptEnabled: scripts });

		test('the bill text has no in-line suggestion links; the section header links its suggestions page', async ({
			page
		}) => {
			await page.goto(RH);
			await expect(page.locator('[data-suggestion-link]')).toHaveCount(0);
			await expect(page.locator('#s2 .ln-sug')).toHaveCount(0);
			const link = page.locator('#s2').getByTestId('section-review-link');
			await expect(link).toHaveText('3 suggestions · 2 comments');
			await expect(link).toHaveAttribute('href', ends(`${RH}/sec/s2`));
			// a section with nothing to review shows no link
			await expect(page.locator('#s1').getByTestId('section-review-link')).toHaveCount(0);
		});

		test('a line comment thread shows under its last line; a suggestion thread never does', async ({
			page
		}) => {
			await page.goto(RH);
			const thread = page.locator('#s2 [data-thread="thr-1"]');
			await expect(thread).toHaveAttribute('data-content-class', 'user');
			await expect(thread.locator('[data-comment]')).toHaveCount(2);
			await expect(page.locator('[data-thread="ts-sug-1"]')).toHaveCount(0);
			// under line 2: after it in the document, outside the official list
			await expect(page.locator('[data-content-class="official"] [data-thread]')).toHaveCount(0);
			const order = await page.evaluate(() => {
				const l2 = document.getElementById('s2-l2')!;
				const t = document.querySelector('[data-thread="thr-1"]')!;
				const l3 = document.getElementById('s2-l3')!;
				const f = Node.DOCUMENT_POSITION_FOLLOWING;
				return [!!(l2.compareDocumentPosition(t) & f), !!(t.compareDocumentPosition(l3) & f)];
			});
			expect(order).toEqual([true, true]);
		});

		test('the section suggestions page lists each edit beside the official words, with no comments', async ({
			page
		}) => {
			await page.goto(`${RH}/sec/s2`);
			await expect(page.getByTestId('sec-title')).toContainText('3 suggested edits on Sec. 2.');
			const items = page.getByTestId('sec-suggestions').locator('> li');
			await expect(items).toHaveCount(3);
			const first = page.locator('[data-suggestion="sug-1"]');
			await expect(first.locator('[data-content-class="official"]')).toContainText(
				'Offices close at six.'
			);
			await expect(first.locator('ins')).toContainText('seven');
			await expect(first.locator('del')).toContainText('six.');
			await expect(first.getByTestId('open-suggestion')).toHaveAttribute(
				'href',
				ends('/suggestions/sug-1')
			);
			// comments are hidden here
			await expect(page.locator('[data-thread], [data-comment]')).toHaveCount(0);
			await expect(page.getByTestId('suggestion-comments')).toHaveCount(0);
		});

		test('a long replacement is collapsed to a common height and expands', async ({ page }) => {
			await page.goto(`${RH}/sec/s2`);
			const long = page.locator('[data-suggestion="sug-long"]');
			await expect(long.getByTestId('side-by-side')).toHaveAttribute('data-long', 'true');
			await expect(
				page.locator('[data-suggestion="sug-1"] [data-testid="side-by-side"]')
			).toHaveAttribute('data-long', 'false');
			const body = long.locator('.clamp-body');
			const rem = await page.evaluate(() =>
				parseFloat(getComputedStyle(document.documentElement).fontSize)
			);
			const before = await body.evaluate((el) => el.getBoundingClientRect().height);
			expect(before).toBeLessThanOrEqual(8 * rem + 1);
			await long.getByText('See more').click();
			const after = await body.evaluate((el) => el.getBoundingClientRect().height);
			expect(after).toBeGreaterThan(before);
			await expect(long.getByText('See less')).toBeVisible();
		});

		test('a suggestion page shows the side-by-side view and its whole thread', async ({ page }) => {
			await page.goto('/suggestions/sug-1');
			const sbs = page.getByTestId('anchored-lines');
			await expect(sbs.locator('ins')).toContainText('seven');
			await expect(sbs.locator('[data-content-class="official"]')).toContainText('Offices close');
			await expect(page.getByTestId('suggestion-comments').locator('[data-comment]')).toHaveCount(
				1
			);
		});

		test('the header: title, facts, signal, version drop-down, and share panel', async ({
			page
		}) => {
			await page.goto(RH);
			const header = page.getByRole('region', { name: 'Bill header' });
			await expect(header.getByRole('heading', { level: 1, name: 'Stub Hours Act' })).toBeVisible();
			await expect(header.getByTestId('bill-facts')).toContainText('House HR 1');
			await expect(header.getByTestId('bill-facts')).toContainText('Sponsor: Rep. Stub');
			await expect(header.getByTestId('bill-facts')).toContainText('Status: reported');
			await expect(header.getByTestId('bill-signal')).toBeVisible();
			// share: one control that opens a panel
			const share = header.getByTestId('share-box');
			await expect(share.getByTestId('share-panel')).toBeHidden();
			await share.getByTestId('share-open').click();
			await expect(share.getByTestId('share-link')).toHaveAttribute('href', ends(RH));
			await expect(share.getByTestId('share-image')).toBeVisible();
			if (scripts) await expect(share.getByTestId('share-copy')).toBeVisible();
			else await expect(share.getByTestId('share-copy')).toHaveCount(0);
		});

		test('the version drop-down is a GET form: pick a version, go', async ({ page }) => {
			await page.goto(RH);
			const form = page.locator('form[method="GET"]', { has: page.getByLabel('Version') });
			await expect(form).toHaveAttribute('action', ends(BILL));
			const select = form.getByLabel('Version');
			await expect(select.locator('option')).toHaveCount(2);
			await select.selectOption('ih');
			if (!scripts) await form.getByRole('button', { name: 'Go' }).click();
			else await expect(form.getByRole('button', { name: 'Go' })).toBeHidden();
			await expect(page).toHaveURL(/\/bills\/us-119-hr-1\/v\/ih$/);
			await expect(page.getByText('You are reading an older version.')).toBeVisible();
		});

		test('"What changed" shows only with a change summary and opens below the version choice', async ({
			page
		}) => {
			await page.goto(RH);
			const wc = page.getByTestId('what-changed');
			await expect(wc.getByTestId('what-changed-panel')).toBeHidden();
			await wc.locator('summary').click();
			const panel = wc.getByTestId('what-changed-panel');
			await expect(panel).toContainText('Closing time moves from five to six.');
			const row = await page.getByTestId('version-row').boundingBox();
			const select = await page.getByLabel('Version').boundingBox();
			const box = await panel.boundingBox();
			expect(box!.y).toBeGreaterThan(select!.y + select!.height - 1);
			expect(row!.height).toBeGreaterThan(select!.height);
			// the first version has no earlier one to compare with
			await page.goto(`${BILL}/v/ih`);
			await expect(page.getByTestId('what-changed')).toHaveCount(0);
		});

		test('the summary takes a short height on load and "See more" expands it', async ({ page }) => {
			await page.goto(RH);
			const summary = page.getByTestId('bill-summary');
			await expect(summary).toHaveAttribute('data-long', 'true');
			const rem = await page.evaluate(() =>
				parseFloat(getComputedStyle(document.documentElement).fontSize)
			);
			const body = summary.locator('.clamp-body');
			const before = await body.evaluate((el) => el.getBoundingClientRect().height);
			expect(before).toBeLessThanOrEqual(6.5 * rem + 1);
			await summary.getByText('See more').click();
			const after = await body.evaluate((el) => el.getBoundingClientRect().height);
			expect(after).toBeGreaterThan(before * 1.5);
			await expect(summary).toContainText('Summary point 8');
		});

		test('no horizontal scroll, and the signal sits in the header', async ({ page }) => {
			for (const path of [RH, `${RH}/sec/s2`, '/suggestions/sug-1']) {
				await page.goto(path);
				const overflow = await page.evaluate(
					() => document.documentElement.scrollWidth - document.documentElement.clientWidth
				);
				expect(overflow, path).toBeLessThanOrEqual(0);
			}
			await page.goto(RH);
			const h = await page.getByRole('region', { name: 'Bill header' }).boundingBox();
			const s = await page.getByTestId('bill-signal').boundingBox();
			expect(s!.y).toBeGreaterThanOrEqual(h!.y);
			expect(s!.y + s!.height).toBeLessThanOrEqual(h!.y + h!.height + 1);
			// on a phone the header and the signal card stack
			const vw = page.viewportSize()!.width;
			if (vw < 600) {
				const t = await page.getByRole('heading', { level: 1 }).boundingBox();
				expect(s!.y).toBeGreaterThan(t!.y + t!.height);
			}
		});
	});
}
