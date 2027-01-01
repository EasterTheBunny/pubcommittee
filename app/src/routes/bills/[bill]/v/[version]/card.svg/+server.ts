import { error } from '@sveltejs/kit';
import { billCard, billFacts, cardSvg, svgHeaders } from '#lib/cards.ts';
import { billHref } from '#lib/links.ts';
import { readApi } from '#lib/server/api.ts';
import { isVersionParam } from '#lib/server/bill.ts';
import type { RequestHandler } from './$types';

// The quote-card image of a bill version: official title, number, status, and sponsor.
export const GET: RequestHandler = async ({ fetch, params }) => {
	if (!isVersionParam(params.version)) error(404, 'No such version.');
	const [bill, version] = await Promise.all([
		readApi.getBill(fetch, params.bill),
		readApi.getVersion(fetch, params.bill, params.version)
	]);
	if (!bill.ok || !version.ok) error(404, 'No such bill version.');
	const card = billCard(
		billFacts(bill.data),
		`${version.data.type} (${version.data.code})`,
		billHref(bill.data.id, version.data.code)
	);
	return new Response(cardSvg(card), { headers: svgHeaders });
};
