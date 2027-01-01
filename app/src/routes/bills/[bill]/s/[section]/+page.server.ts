import { loadAddressPage } from '#lib/server/bill.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// Version-less address: resolves to the latest official version and says so.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	return loadAddressPage(fetch, { bill: params.bill, section: params.section });
};
