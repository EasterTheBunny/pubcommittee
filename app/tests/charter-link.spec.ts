import { expect, test } from '@playwright/test';

// The draft charter (M2-17) is linked from every page's footer, and the page renders without scripts.
test.use({ javaScriptEnabled: false });

for (const path of ['/catalog', '/bills/us-119-hr-4127/v/rh']) {
	test(`${path}: the footer links the charter with scripts disabled`, async ({ page }) => {
		const res = await page.goto(path);
		expect(res?.status()).toBe(200);
		const link = page.getByTestId('charter-link');
		await expect(link).toHaveCount(1);
		await expect(link).toHaveAttribute('href', /\/blob\/main\/charter\/CHARTER\.md$/);
		await expect(page.locator('footer')).toContainText('support and moderation rules');
	});
}
