import { expect, test, type Page } from '@playwright/test';

// M2-23, reasons and rider picks on an Oppose, on the local stack (FLOW_URL is the app, WRITE_URL is
// write-api): choosing Oppose opens the reasons and, with "Unrelated riders", the sections of the latest
// version; one write stores the Oppose with its tags; Support and withdrawal clear them. Scripts on and off,
// at desktop and phone width. Each describe uses its own seeded account, and the tests of one describe run in
// order, so two runs of the file never share a signal.
const flow = process.env.FLOW_URL;
const write = (process.env.WRITE_URL ?? 'http://localhost:8082').replace(/\/$/, '');
test.skip(!flow, 'FLOW_URL not set');
// The service worker and the page cache (a minute) would show a page from before a write.
test.use({ baseURL: flow, serviceWorkers: 'block' });

const BILL_ID = process.env.FLOW_BILL ?? 'us-119-hr-4313';
// An older version of the bill: the sections offered come from the latest version, not from this one.
const BILL = `/bills/${BILL_ID}/v/rh`;
const SIGNAL = `/v1/signals/bill_signal/${BILL_ID}`;

type Who = 'Tester' | 'Steward';
const persona = { Tester: /^Tester/, Steward: /^Steward/ };

async function signIn(page: Page, who: Who) {
	await page.goto(BILL);
	await page.getByTestId('account-link').click();
	await page.getByRole('link', { name: 'Sign in with Google' }).click();
	await page.getByRole('link', { name: persona[who] }).click();
	await expect(page).toHaveURL(new RegExp(`${BILL}$`));
}

type Reply = { status: number; body: any };
// One write by fetch from the page, as the app's own scripts do (credentialed CORS, anti-forgery token).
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

// What the person holds on the bill, by `<kind>:<tag or section>`.
async function mine(page: Page): Promise<string[]> {
	const r = await api(page, 'GET', '/v1/me/signals');
	return (r.body.items as { item: { kind: string; id: string }; value: string }[])
		.filter((x) => x.item.id.startsWith(BILL_ID))
		.map((x) => `${x.item.kind}:${x.item.id.slice(BILL_ID.length + 1)}=${x.value}`)
		.sort();
}

const dialog = (page: Page) => page.getByTestId('write-dialog').locator('visible=true');
const status = (page: Page, op: string) =>
	page.locator(`[data-testid="write-status"][data-op="${op}"]`);

test.describe('scripts on', () => {
	test.describe.configure({ mode: 'serial' });
	test.use({ javaScriptEnabled: true });

	test('Oppose opens the reasons; the sections show only with unrelated riders; one write stores it all', async ({
		page
	}) => {
		await signIn(page, 'Tester');
		await expect(page.getByTestId('signed-in-as')).toBeVisible();
		await api(page, 'DELETE', SIGNAL);

		await page.locator('a[data-write="bill-oppose"]').click();
		const form = dialog(page);
		await expect(form.getByTestId('checks-reasons').getByRole('checkbox')).toHaveCount(3);
		await expect(form.getByTestId('checks-riders')).toBeHidden();
		await form.getByLabel('Too complex').check();
		await expect(form.getByTestId('checks-riders')).toBeHidden();
		await form.getByLabel('Unrelated riders').check();
		await expect(form.getByTestId('checks-riders')).toBeVisible();
		// The sections are those of the latest version, though the page shows an older one.
		await expect(form.getByTestId('checks-riders').getByRole('checkbox')).toHaveCount(4);
		await form.getByLabel(/Sec\. 1 Short title/).check();
		await form.getByLabel(/Sec\. 3 /).check();
		await form.getByRole('button', { name: 'Oppose the bill' }).click();

		await expect(status(page, 'bill-oppose')).toContainText('Your signal is recorded');
		await expect(page.locator('a[data-write="bill-oppose"]')).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		await expect(page.getByTestId('my-reasons')).toContainText('Too complex, Unrelated riders');
		await expect(page.getByTestId('my-reasons')).toContainText('Sec. 1 Short title');
		expect(await mine(page)).toEqual([
			'bill_signal:=oppose',
			'oppose_reason:too-complex=support',
			'oppose_reason:unrelated-riders=support',
			'rider_tag:s1=support',
			'rider_tag:s3=support'
		]);
	});

	test('choosing Oppose again starts from the picks; unchecking the reason takes the sections; Support clears', async ({
		page
	}) => {
		await signIn(page, 'Tester');
		await expect(page.getByTestId('my-reasons')).toContainText('Too complex');
		await page.locator('a[data-write="bill-oppose"]').click();
		const form = dialog(page);
		await expect(form.getByLabel('Too complex')).toBeChecked();
		await expect(form.getByLabel('Unrelated riders')).toBeChecked();
		await expect(form.getByLabel(/Sec\. 3 /)).toBeChecked();
		await form.getByLabel('Unrelated riders').uncheck();
		await expect(form.getByTestId('checks-riders')).toBeHidden();
		await form.getByRole('button', { name: 'Oppose the bill' }).click();
		await expect(page.getByTestId('my-reasons')).toContainText('Too complex');
		await expect(page.getByTestId('my-reasons')).not.toContainText('Sec. 3');
		expect((await mine(page)).filter((x) => x.startsWith('rider_tag'))).toEqual([]);

		await page.locator('a[data-write="bill-support"]').click();
		await expect(status(page, 'bill-support')).toContainText('Your signal is recorded');
		await expect(page.getByTestId('my-reasons')).toHaveCount(0);
		expect((await mine(page)).filter((x) => !x.startsWith('bill_signal'))).toEqual([]);
	});

	test('withdrawing the signal clears the reasons and the sections too', async ({ page }) => {
		await signIn(page, 'Tester');
		await api(page, 'PUT', SIGNAL, {
			value: 'oppose',
			reasons: ['unrelated-riders'],
			rider_sections: ['s2']
		});
		await page.reload();
		await expect(page.getByTestId('my-reasons')).toContainText('Unrelated riders');
		await page.locator('a[data-write="bill-withdraw"]').click();
		await expect(page.getByTestId('my-reasons')).toHaveCount(0);
		expect(await mine(page)).toEqual([]);
	});

	test('a rider section without its reason is refused, in words, and stores nothing', async ({
		page
	}) => {
		await signIn(page, 'Tester');
		const r = await api(page, 'PUT', SIGNAL, {
			value: 'oppose',
			reasons: ['too-complex'],
			rider_sections: ['s1']
		});
		expect(r.status).toBe(400);
		expect(r.body.detail).toContain('unrelated-riders');
		expect(await mine(page)).toEqual([]);
	});
});

test.describe('scripts off', () => {
	test.describe.configure({ mode: 'serial' });
	test.use({ javaScriptEnabled: false });

	test('the form page offers the reasons and, with unrelated riders, the sections', async ({
		page
	}) => {
		await signIn(page, 'Steward');
		await page.locator('a[data-write="bill-oppose"]').click();
		await expect(page).toHaveURL(/\/forms\/bill-oppose\?/);
		await expect(page.getByTestId('checks-reasons').getByRole('checkbox')).toHaveCount(3);
		// Reshaped by CSS state alone: the sections show once the reason is checked.
		await expect(page.getByTestId('checks-riders')).toBeHidden();
		await page.getByLabel('Unrelated riders').check();
		await expect(page.getByTestId('checks-riders')).toBeVisible();
		await page.getByLabel('Too complex').check();
		await page.getByLabel(/Sec\. 2 /).check();
		await page.getByRole('button', { name: 'Oppose the bill' }).click();

		await expect(page).toHaveURL(new RegExp(`${BILL}\\?`));
		await expect(page.locator('a[data-write="bill-oppose"]')).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		await expect(status(page, 'bill-oppose')).toContainText('Your signal is recorded');

		// The person's own list holds the reasons and the section.
		await page.goto(`${write}/account/signals`);
		const list = page.getByTestId('my-signals');
		await expect(list).toContainText(`Oppose on bill ${BILL_ID}`);
		await expect(list).toContainText('too-complex');
		await expect(list).toContainText('unrelated-riders');
		await expect(list).toContainText(`${BILL_ID}:s2`);
	});

	test('choosing Oppose again starts from the picks, and a Support clears them', async ({
		page
	}) => {
		await signIn(page, 'Steward');
		await page.locator('a[data-write="bill-oppose"]').click();
		await expect(page.getByLabel('Too complex')).toBeChecked();
		await expect(page.getByLabel('Unrelated riders')).toBeChecked();
		await expect(page.getByLabel(/Sec\. 2 /)).toBeChecked();
		await page.goBack();
		await page.locator('a[data-write="bill-support"]').click();
		await page.getByRole('button', { name: 'Support the bill' }).click();
		await page.goto(`${write}/account/signals`);
		const list = page.getByTestId('my-signals');
		await expect(list).toContainText(`Support on bill ${BILL_ID}`);
		await expect(list).not.toContainText('too-complex');
		await expect(list).not.toContainText(`${BILL_ID}:s2`);
		// Withdraw leaves nothing of the bill.
		await list.getByRole('button', { name: 'Withdraw' }).first().click();
		await expect(page.getByTestId('my-signals')).not.toContainText(`on bill ${BILL_ID}`);
	});

	test('a section left under an unchecked reason is not sent', async ({ page }) => {
		await signIn(page, 'Steward');
		await page.locator('a[data-write="bill-oppose"]').click();
		await page.getByLabel('Too complex').check();
		// The sections are hidden without the reason; they are not sent, so the write goes through without them.
		await page.getByRole('button', { name: 'Oppose the bill' }).click();
		await expect(page).toHaveURL(new RegExp(`${BILL}\\?`));
		await page.goto(`${write}/account/signals`);
		const list = page.getByTestId('my-signals');
		await expect(list).toContainText('too-complex');
		await expect(list).not.toContainText(`${BILL_ID}:s`);
		await list.getByRole('button', { name: 'Withdraw' }).first().click();
	});
});
