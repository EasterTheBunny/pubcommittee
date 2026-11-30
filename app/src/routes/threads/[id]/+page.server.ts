import { itemCard } from '#lib/cards.ts';
import { threadHref } from '#lib/links.ts';
import { loadThread, requireContext } from '#lib/server/review.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// A comment thread at its canonical address. The card is built from the thread's anchor (official
// text) and the platform label; the comments are `user` text and appear only in the page.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	const { thread, replies, ctx } = await loadThread(fetch, params.id);
	const c = requireContext(ctx);
	return {
		thread,
		replies,
		bill: c.bill,
		lines: c.lines,
		where: c.where,
		card: itemCard('thread', c.facts, c.where, threadHref(thread.id), thread.state, thread.stale)
	};
};
