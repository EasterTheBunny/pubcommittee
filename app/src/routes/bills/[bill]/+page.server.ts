import { redirect } from '@sveltejs/kit';
import { billHref } from '#lib/links.ts';
import { isVersionParam, loadBillPage } from '#lib/server/bill.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// The bill page without a version shows the latest official version. The version drop-down of the header is a
// GET form on this address (M2-20): without scripts `?version=<code>` goes to that version's page.
export const load: PageServerLoad = async ({ fetch, params, url, setHeaders }) => {
	const chosen = url.searchParams.get('version');
	if (chosen !== null && isVersionParam(chosen)) redirect(303, billHref(params.bill, chosen));
	setHeaders({ 'cache-control': reviewCacheControl() });
	return loadBillPage(fetch, params.bill, 'latest');
};
