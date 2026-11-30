import { error } from '@sveltejs/kit';
import { cardSvg, itemCard, svgHeaders } from '#lib/cards.ts';
import { suggestionHref } from '#lib/links.ts';
import { readApi } from '#lib/server/api.ts';
import { loadAnchorContext, requireContext } from '#lib/server/review.ts';
import type { RequestHandler } from './$types';

// The quote-card image of a suggested edit: official words of its anchor and the platform label,
// never the author's title, replacement, or reason.
export const GET: RequestHandler = async ({ fetch, params }) => {
	const s = await readApi.getSuggestion(fetch, params.id);
	if (!s.ok) error(s.status === 404 ? 404 : 503, 'This suggested edit is not available.');
	const c = requireContext(await loadAnchorContext(fetch, s.data.anchor));
	const card = itemCard(
		'suggestion',
		c.facts,
		c.where,
		suggestionHref(s.data.id),
		s.data.state,
		s.data.stale,
		s.data.edited === true
	);
	return new Response(cardSvg(card), { headers: svgHeaders });
};
