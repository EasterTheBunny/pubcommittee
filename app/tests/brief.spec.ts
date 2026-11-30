import { expect, test } from '@playwright/test';

// The brief page on the stub read-api (STUB_URL), with scripts off: every part is in the server HTML.
const stub = process.env.STUB_URL;
test.skip(!stub, 'STUB_URL not set');
test.use({ baseURL: stub, javaScriptEnabled: false });

test('the brief page lists the totals and the brief-eligible edit without scripts', async ({
	page
}) => {
	await page.goto('/bills/us-119-hr-1/brief');
	// The total reviewers and the share of them (25% of 124 reviewers are 31 supporters).
	await expect(page.getByTestId('brief-reviewers')).toHaveText('124');
	await expect(page.getByTestId('signal-support')).toHaveText('31 (25% of reviewers)');
	await expect(page.getByTestId('signal-oppose')).toHaveText('20 (16.1% of reviewers)');
	// Each reason is a share of the opposers; one under N reads "fewer than N" with no number (M2-23).
	const reasons = page.getByTestId('brief-reasons').getByRole('listitem');
	await expect(reasons).toHaveCount(3);
	await expect(reasons.nth(0)).toHaveText(/Too complex:\s*12\s*\(60% of opposers\)/);
	await expect(reasons.nth(1)).toHaveText(/Unrelated riders:\s*9\s*\(45% of opposers\)/);
	await expect(reasons.nth(2)).toHaveText(/Disagree with the policy:\s*fewer than 5\s*$/);
	await expect(page.getByTestId('brief-riders')).toContainText('Section 2. Hours');
	// A suppressed rider section is listed as "fewer than N", with no number, after the published ones.
	const riders = page.getByTestId('brief-riders').getByRole('listitem');
	await expect(riders).toHaveCount(2);
	await expect(riders.nth(0)).toContainText('Section 2. Hours: 9 (45% of opposers)');
	await expect(riders.nth(1)).toHaveText(/^\s*Section 3\. Fees:\s*fewer than 5\s*$/);
	const item = page.getByTestId('brief-item');
	await expect(item).toHaveCount(1);
	await expect(item.getByRole('heading', { level: 3 })).toHaveText(
		'Section 2., line 2: suggested replacement'
	);
	await expect(item).toContainText('Offices close at six.');
	await expect(item.getByTestId('item-support')).toHaveText('12 (9.7% of reviewers)');
	await expect(item).toContainText('fewer than 5 support');
	await expect(page.getByTestId('brief-disclosure')).toContainText('3 tracked bills');
});

test('user text sits only in blocks labelled as written by a participant', async ({ page }) => {
	await page.goto('/bills/us-119-hr-1/brief');
	const users = page.locator('[data-content-class="user"]');
	await expect(users).toHaveCount(3);
	for (const text of [
		'Offices close at seven.',
		'Workers finish late.',
		'Cost to small offices.'
	]) {
		await expect(page.locator('[data-content-class="user"]', { hasText: text })).toHaveCount(1);
		await expect(
			page.locator('[data-content-class="official"], [data-content-class="platform"]', {
				hasText: text
			})
		).toHaveCount(0);
	}
});

test('a bill with no published counts has no brief', async ({ page }) => {
	await page.goto('/bills/us-119-hr-2/brief');
	await expect(page.getByTestId('brief-empty')).toBeVisible();
});
