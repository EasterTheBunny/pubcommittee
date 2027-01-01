import { itemCard } from '#lib/cards.ts';
import { suggestionHref } from '#lib/links.ts';
import { readApi } from '#lib/server/api.ts';
import { loadSuggestion, loadSuggestionComments, requireContext } from '#lib/server/review.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// A suggested edit at its canonical address. The card is built from the anchor (official text) and
// the platform label; title, replacement, and reason are `user` text and appear only in the page.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	const { suggestion, ctx } = await loadSuggestion(fetch, params.id);
	const c = requireContext(ctx);
	// The published count of support, as of the latest batch; absent before any batch (design/03 Count display).
	const snap = await readApi.getItemSnapshot(fetch, 'support', suggestion.id);
	const talk = await loadSuggestionComments(fetch, suggestion.id);
	return {
		suggestion,
		thread: talk.thread,
		comments: talk.comments,
		count: snap.ok ? snap.data : null,
		bill: c.bill,
		lines: c.lines,
		where: c.where,
		card: itemCard(
			'suggestion',
			c.facts,
			c.where,
			suggestionHref(suggestion.id),
			suggestion.state,
			suggestion.stale,
			suggestion.edited === true
		)
	};
};
