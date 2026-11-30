import { expect, test } from '@playwright/test';

// The published counts on the bill page, as in the demo (M2-24, decision 9), on the stub read-api (STUB_URL), with
// scripts off and on, at desktop and phone width: the header card shows support and oppose with their shares of
// reviewers and a two-colour bar from the latest batch; a count under N reads "fewer than N" and draws no bar; a
// section shows the rider chip only when its tag count is published. Nothing here moves on a person's own click.
const stub = process.env.STUB_URL;
test.skip(!stub, 'STUB_URL not set');
test.use({ baseURL: stub });

for (const scripts of [false, true]) {
	test.describe(`scripts ${scripts ? 'on' : 'off'}`, () => {
		test.use({ javaScriptEnabled: scripts });

		test('the header card shows the counts, their shares, the bar, and the batch time', async ({
			page
		}) => {
			await page.goto('/bills/us-119-hr-1');
			const card = page.getByTestId('bill-signal');
			await expect(card.getByTestId('signal-support')).toContainText('31');
			await expect(card.getByTestId('signal-support')).toContainText('25% of reviewers');
			await expect(card.getByTestId('signal-oppose')).toContainText('20');
			await expect(card.getByTestId('signal-oppose')).toContainText('16.1% of reviewers');
			await expect(card.getByTestId('signal-bar')).toHaveAttribute('data-drawn', 'true');
			const s = await card
				.getByTestId('bar-support')
				.evaluate((e) => (e as HTMLElement).style.width);
			const o = await card
				.getByTestId('bar-oppose')
				.evaluate((e) => (e as HTMLElement).style.width);
			expect(s).toBe('25%');
			expect(o).toBe('16.1%');
			await expect(card.getByTestId('signal-batch')).toContainText('2026-03-01 09:00 UTC');
		});

		test('a count below N reads "fewer than N" and draws no bar for either side', async ({
			page
		}) => {
			await page.goto('/bills/us-119-hr-3');
			const card = page.getByTestId('bill-signal');
			await expect(card.getByTestId('signal-support')).toContainText('fewer than 5');
			await expect(card.getByTestId('signal-oppose')).not.toContainText('% of reviewers');
			await expect(card.getByTestId('signal-bar')).toHaveAttribute('data-drawn', 'false');
			await expect(card.getByTestId('bar-support')).toHaveCount(0);
			await expect(card.getByTestId('bar-oppose')).toHaveCount(0);
		});

		test('a section shows the rider chip only when its tag count is published', async ({
			page
		}) => {
			await page.goto('/bills/us-119-hr-1/v/rh');
			const chips = page.getByTestId('rider-chip');
			await expect(chips).toHaveCount(1);
			await expect(page.locator('#s2').getByTestId('rider-chip')).toContainText(
				'Tagged as an unrelated rider by 45% of opposers'
			);
			await expect(page.locator('#s3').getByTestId('rider-chip')).toHaveCount(0);
		});

		test('a bill with no batch shows no counts', async ({ page }) => {
			await page.goto('/bills/us-119-hr-2');
			await expect(page.getByTestId('signal-counts')).toHaveCount(0);
			await expect(page.getByTestId('rider-chip')).toHaveCount(0);
		});
	});
}
