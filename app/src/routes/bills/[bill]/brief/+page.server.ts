import { error } from '@sveltejs/kit';
import { readApi } from '#lib/server/api.ts';
import type { PageServerLoad } from './$types';

// The brief page: what an office would receive for this bill, built by read-api from the latest
// batch of published counts. Nothing is delivered (M2-11). A bill with no batch yet has no brief.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	const result = await readApi.getBrief(fetch, params.bill);
	if (!result.ok) {
		if (result.status === 404) {
			setHeaders({ 'cache-control': 'public, max-age=60' });
			return { billId: params.bill, brief: null };
		}
		error(result.status, 'The brief is not available right now.');
	}
	setHeaders({ 'cache-control': result.cacheControl ?? 'public, max-age=60' });
	return { billId: params.bill, brief: result.data };
};
