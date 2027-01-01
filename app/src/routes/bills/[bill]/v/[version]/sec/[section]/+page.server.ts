import { error } from '@sveltejs/kit';
import { isVersionParam } from '#lib/server/bill.ts';
import { readApi } from '#lib/server/api.ts';
import { loadReviewItems } from '#lib/server/review.ts';
import { reviewCacheControl } from '#lib/server/reviewCache.ts';
import type { PageServerLoad } from './$types';

// The suggested edits of one section of one version, each beside the official words it replaces (M2-20).
// Comments are not loaded: this page hides them. Suggestion text is `user`; the official words are `official`.
export const load: PageServerLoad = async ({ fetch, params, setHeaders }) => {
	setHeaders({ 'cache-control': reviewCacheControl() });
	if (!isVersionParam(params.version)) error(404, 'No such version.');
	const [bill, section, review] = await Promise.all([
		readApi.getBill(fetch, params.bill),
		readApi.getSection(fetch, {
			bill: params.bill,
			version: params.version,
			section: params.section
		}),
		loadReviewItems(fetch, params.bill, params.version, false)
	]);
	if (!bill.ok) error(bill.status === 404 ? 404 : 503, 'This bill is not available right now.');
	if (!section.ok)
		error(
			section.status === 404 || section.status === 400 ? section.status : 503,
			'No such section.'
		);
	const code = section.data.code;
	const sec = section.data.section;
	const v = bill.data.versions.find((x) => x.code === code);
	const mine = review.suggestions.filter((x) => x.anchor.section === sec.id);
	return {
		bill: bill.data,
		code,
		versionLabel: v ? `${v.type} (${v.code})` : `version ${code}`,
		section: sec,
		available: review.available,
		reviewOpen: bill.data.review_state === 'open',
		// Each suggestion with the official words of the lines it targets, from this section's lines.
		items: mine.map((s) => ({
			suggestion: s,
			official: sec.lines
				.filter((l) => l.n >= s.anchor.from && l.n <= s.anchor.to)
				.map((l) => l.text)
				.join('\n')
		}))
	};
};
