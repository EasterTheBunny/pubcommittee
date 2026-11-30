import { loadBillPage } from '#lib/server/bill.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	return loadBillPage(fetch, params.bill, params.version);
};
