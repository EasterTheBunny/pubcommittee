import { expect, test } from '@playwright/test';

// The bill header of M2-20 on the local stack (FLOW_URL): real data from read-api, scripts on and off. The
// review parts (comments in line, the section suggestions page) are driven by write-flow.spec.ts and
// walkthrough.spec.ts, which write items as the seeded accounts; here only what the seed already holds.
const flow = process.env.FLOW_URL;
test.skip(!flow, 'FLOW_URL not set');
test.use({ baseURL: flow });

const BILL = `/bills/${process.env.FLOW_BILL ?? 'us-119-hr-4313'}`;
const ends = (path: string) => new RegExp(`${path.slice(1)}$`);

for (const scripts of [true, false]) {
	test.describe(`scripts ${scripts ? 'on' : 'off'}`, () => {
		test.use({ javaScriptEnabled: scripts });

		test('the header holds the title, facts, reasons, signal, version choice and share', async ({
			page
		}) => {
			await page.goto(BILL);
			const header = page.getByRole('region', { name: 'Bill header' });
			await expect(header.getByRole('heading', { level: 1 })).toBeVisible();
			await expect(header.getByTestId('bill-facts')).toContainText(/House HR \d+/);
			await expect(header.getByTestId('bill-facts')).toContainText('Sponsor:');
			await expect(header.getByTestId('bill-facts')).toContainText('Status:');
			await expect(header.getByTestId('in-review-because')).toContainText('In review because');
			await expect(header.getByTestId('bill-signal')).toBeVisible();
			await expect(header.getByTestId('bill-summary')).toBeVisible();
			await header.getByTestId('share-box').getByTestId('share-open').click();
			await expect(header.getByTestId('share-link')).toBeVisible();
			await expect(header.getByTestId('share-preview')).toHaveAttribute('src', /card\.svg$/);
		});

		test('the version drop-down goes to the chosen version; Go shows only without scripts', async ({
			page
		}) => {
			await page.goto(BILL);
			const form = page.locator('form[method="GET"]', { has: page.getByLabel('Version') });
			await expect(form).toHaveAttribute('action', ends(BILL));
			const options = await form.getByLabel('Version').locator('option').count();
			expect(options).toBeGreaterThan(1);
			const go = form.getByRole('button', { name: 'Go' });
			if (scripts) await expect(go).toHaveCount(0);
			else await expect(go).toBeVisible();
			await form.getByLabel('Version').selectOption({ index: options - 1 });
			if (!scripts) await go.click();
			await expect(page).toHaveURL(/\/v\/[a-z]+$/);
			await expect(page.getByTestId('bill-signal')).toBeVisible();
		});

		test('"What changed" shows on a later version and opens below the version choice', async ({
			page
		}) => {
			await page.goto(`${BILL}/v/rh`);
			const wc = page.getByTestId('what-changed');
			if ((await wc.count()) === 0) test.skip(true, 'no change summary is seeded for this version');
			await wc.locator('summary').click();
			await expect(wc.getByTestId('what-changed-panel')).toBeVisible();
			const sel = await page.getByLabel('Version').boundingBox();
			const box = await wc.getByTestId('what-changed-panel').boundingBox();
			expect(box!.y).toBeGreaterThan(sel!.y);
		});

		test('the page has no horizontal scroll', async ({ page }) => {
			await page.goto(BILL);
			const overflow = await page.evaluate(
				() => document.documentElement.scrollWidth - document.documentElement.clientWidth
			);
			expect(overflow).toBeLessThanOrEqual(0);
		});
	});
}
