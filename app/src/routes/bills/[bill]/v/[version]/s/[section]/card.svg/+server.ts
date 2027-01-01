import { addressCard, cardSvg, svgHeaders } from '#lib/cards.ts';
import { billFacts } from '#lib/cards.ts';
import { sectionHref } from '#lib/links.ts';
import { loadAddressPage } from '#lib/server/bill.ts';
import type { RequestHandler } from './$types';

// The quote-card image of a section: official heading and first lines.
export const GET: RequestHandler = async ({ fetch, params }) => {
	const d = await loadAddressPage(fetch, {
		bill: params.bill,
		version: params.version,
		section: params.section
	});
	const card = addressCard(
		billFacts(d.bill),
		{
			versionLabel: d.versionLabel,
			sectionLabel: d.section?.label ?? `Section ${d.sectionId}`,
			heading: d.section?.heading ?? '',
			range: null,
			officialLines: (d.section?.lines ?? []).map((l) => l.text)
		},
		sectionHref(d.bill.id, d.code, d.sectionId)
	);
	return new Response(cardSvg(card), { headers: svgHeaders });
};
