import { error } from '@sveltejs/kit';
import { readApi } from '#lib/server/api.ts';
import { loadSuggestion } from '#lib/server/review.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// Every revision of a suggested edit, oldest first. Revision text is `user` text and appears only in the page.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	const { suggestion } = await loadSuggestion(fetch, params.id);
	const result = await readApi.listSuggestionRevisions(fetch, params.id);
	if (!result.ok) {
		error(result.status === 404 ? 404 : 503, 'The revision history is not available right now.');
	}
	return {
		suggestion,
		revisions: result.data.items ?? []
	};
};
