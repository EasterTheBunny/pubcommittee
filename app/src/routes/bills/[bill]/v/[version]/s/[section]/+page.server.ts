import { loadAddressPage } from '#lib/server/bill.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	return loadAddressPage(fetch, {
		bill: params.bill,
		version: params.version,
		section: params.section
	});
};
