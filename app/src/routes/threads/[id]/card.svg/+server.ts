import { cardSvg, itemCard, svgHeaders } from '#lib/cards.ts';
import { threadHref } from '#lib/links.ts';
import { loadAnchorContext, requireContext } from '#lib/server/review.ts';
import { readApi } from '#lib/server/api.ts';
import { error } from '@sveltejs/kit';
import type { RequestHandler } from './$types';

// The quote-card image of a thread: official words of its anchor and the platform label, never a comment.
export const GET: RequestHandler = async ({ fetch, params }) => {
	const t = await readApi.getThread(fetch, params.id);
	if (!t.ok) error(t.status === 404 ? 404 : 503, 'This thread is not available.');
	const c = requireContext(await loadAnchorContext(fetch, t.data.anchor));
	const card = itemCard(
		'thread',
		c.facts,
		c.where,
		threadHref(t.data.id),
		t.data.state,
		t.data.stale
	);
	return new Response(cardSvg(card), { headers: svgHeaders });
};
