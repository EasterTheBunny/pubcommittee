import { error } from '@sveltejs/kit';
import { parseRange } from '#lib/anchors.ts';
import { addressCard, billFacts, cardSvg, svgHeaders } from '#lib/cards.ts';
import { linesHref } from '#lib/links.ts';
import { loadAddressPage } from '#lib/server/bill.ts';
import type { RequestHandler } from './$types';

// The quote-card image of a line or range: the quoted official words, the section, the bill title.
export const GET: RequestHandler = async ({ fetch, params }) => {
	const range = parseRange(params.range);
	if (!range) error(400, 'A line range looks like 12 or 12-13.');
	const d = await loadAddressPage(fetch, {
		bill: params.bill,
		version: params.version,
		section: params.section,
		range
	});
	const card = addressCard(
		billFacts(d.bill),
		{
			versionLabel: d.versionLabel,
			sectionLabel: `Section ${d.sectionId}`,
			heading: '',
			range,
			officialLines: d.lines.map((l) => l.text)
		},
		linesHref({
			billId: d.bill.id,
			version: d.code,
			sectionId: d.sectionId,
			from: range.from,
			to: range.to
		})
	);
	return new Response(cardSvg(card), { headers: svgHeaders });
};
