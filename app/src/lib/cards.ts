// Preview cards (design/06 Shareable targets, Privacy rules). Pure: every card is built from
// official text and platform-written labels only. The inputs are typed so that no `user` record
// (comment body, suggestion title, replacement, reason, pseudonym) can be passed in; user text
// appears only inside the page, labelled `user` (design/10 Instruction injection). A card carries
// no sharer identity, no support or opposition, no count, and its address has no query string.
import { rangeLabel } from '#lib/anchors.ts';

export interface Card {
	title: string;
	description: string;
	/** Path of the page itself: the human-readable canonical address, never a short code. */
	path: string;
	/** Path of the generated image (SVG). */
	imagePath: string;
	imageAlt: string;
	/** Items removed or withdrawn get a generic card that crawlers are asked not to index. */
	noindex: boolean;
}

export interface BillFacts {
	title: string;
	ref: { type: string; number: number };
	status: string;
	sponsor: string;
}

export const billFacts = (bill: BillFacts): BillFacts => ({
	title: bill.title,
	ref: { type: bill.ref.type, number: bill.ref.number },
	status: bill.status,
	sponsor: bill.sponsor
});

export const SITE = 'PubCommittee';

/** Collapse white space and cut at a word boundary, adding an ellipsis when text was cut. */
export function clip(text: string, max: number): string {
	const t = text.replace(/\s+/g, ' ').trim();
	if (t.length <= max) return t;
	const cut = t.slice(0, max - 1);
	const at = cut.lastIndexOf(' ');
	return (at > max * 0.6 ? cut.slice(0, at) : cut).trimEnd() + '…';
}

const refLabel = (b: BillFacts) => `${b.ref.type.toUpperCase()} ${b.ref.number}`;

export function billCard(b: BillFacts, versionLabel: string, path: string): Card {
	return {
		title: `${b.title} (${refLabel(b)})`,
		description: clip(
			`${refLabel(b)}, ${b.status}, sponsor ${b.sponsor}. Read the official text, version ${versionLabel}, line by line.`,
			200
		),
		path,
		imagePath: `${path}/card.svg`,
		imageAlt: `${b.title}, ${refLabel(b)}`,
		noindex: false
	};
}

export interface WhereFacts {
	versionLabel: string;
	sectionLabel: string;
	heading: string;
	range: { from: number; to: number } | null;
	/** Official text of the lines, in order. */
	officialLines: string[];
}

const whereLabel = (w: WhereFacts) =>
	[
		[w.sectionLabel, w.heading].filter(Boolean).join(' '),
		w.range && rangeLabel(w.range.from, w.range.to)
	]
		.filter(Boolean)
		.join(', ');

export function addressCard(b: BillFacts, w: WhereFacts, path: string): Card {
	const quote = clip(w.officialLines.join(' '), 180);
	return {
		title: clip(`${b.title}, ${whereLabel(w)}`, 110),
		description: quote
			? `Official text, version ${w.versionLabel}: “${quote}”`
			: `Official text of ${whereLabel(w)}, version ${w.versionLabel}.`,
		path,
		imagePath: `${path}/card.svg`,
		imageAlt: `${whereLabel(w)} of ${b.title}`,
		noindex: false
	};
}

export type ItemKind = 'thread' | 'suggestion';

/** The platform-written label of an item kind; the only wording about an item that a card may use. */
export const itemLabel = (k: ItemKind) => (k === 'thread' ? 'Comment thread' : 'Suggested edit');

export function itemCard(
	kind: ItemKind,
	b: BillFacts,
	w: WhereFacts,
	path: string,
	state: 'visible' | 'removed' | 'withdrawn',
	stale = false,
	edited = false
): Card {
	if (state !== 'visible') {
		// Open question (design/06): cards for moderated items. Conservative until decided: say nothing
		// about the item, keep it out of search.
		return {
			title: `${SITE}: this item is not available`,
			description: 'This review item has been removed or withdrawn. The bill text is still public.',
			path,
			imagePath: `${path}/card.svg`,
			imageAlt: SITE,
			noindex: true
		};
	}
	const label = itemLabel(kind);
	const quote = clip(w.officialLines.join(' '), 120);
	// A stale item (its lines changed in a later version) says so in platform text, first.
	const staleNote = stale ? 'The lines this item is about changed in a later version. ' : '';
	const staleAlt = stale ? ', lines changed in a later version' : '';
	// An edited suggested edit says so in platform text too (M2-24); the card still holds no user words.
	const editedNote = edited ? 'It was edited after other people took part. ' : '';
	const editedAlt = edited ? ', edited' : '';
	return {
		title: clip(`${label} on ${b.title}`, 110),
		description:
			staleNote +
			editedNote +
			`${label} on ${whereLabel(w)}, version ${w.versionLabel}.` +
			(quote ? ` Official text: “${quote}”` : ''),
		path,
		imagePath: `${path}/card.svg`,
		imageAlt: `${label} on ${whereLabel(w)} of ${b.title}${staleAlt}${editedAlt}`,
		noindex: false
	};
}

// ---- Card image (SVG) -------------------------------------------------------------------------

const esc = (s: string) =>
	s
		.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
		// eslint-disable-next-line no-control-regex
		.replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, '');

/** Greedy word wrap on character count; a word longer than the width is split. */
export function wrap(text: string, width: number, maxLines: number): string[] {
	const out: string[] = [];
	let line = '';
	for (let word of text.replace(/\s+/g, ' ').trim().split(' ')) {
		if (!word) continue;
		while (word.length > width) {
			if (line) {
				out.push(line);
				line = '';
			}
			out.push(word.slice(0, width));
			word = word.slice(width);
		}
		if (line && line.length + 1 + word.length > width) {
			out.push(line);
			line = word;
		} else {
			line = line ? `${line} ${word}` : word;
		}
	}
	if (line) out.push(line);
	if (out.length > maxLines) {
		const kept = out.slice(0, maxLines);
		kept[maxLines - 1] = clip(kept[maxLines - 1] + ' …', width);
		return kept;
	}
	return out;
}

/** 1200x630 quote card: the card's title and its description (official text and labels only). */
export function cardSvg(card: Card): string {
	const title = wrap(card.title, 38, 3);
	const body = wrap(card.description, 70, 6);
	const t = title
		.map(
			(l, i) => `<text x="64" y="${120 + i * 60}" font-size="48" font-weight="700">${esc(l)}</text>`
		)
		.join('');
	const q = body
		.map((l, i) => `<text x="64" y="${340 + i * 40}" font-size="30">${esc(l)}</text>`)
		.join('');
	return (
		`<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630" role="img" aria-label="${esc(card.imageAlt)}">` +
		`<title>${esc(card.imageAlt)}</title>` +
		`<rect width="1200" height="630" fill="#fbfaf7"/><rect x="0" y="0" width="16" height="630" fill="#1f3a5f"/>` +
		`<g font-family="Georgia, 'Times New Roman', serif" fill="#1a1a1a">${t}</g>` +
		`<g font-family="Georgia, 'Times New Roman', serif" fill="#333333">${q}</g>` +
		`<text x="64" y="590" font-family="Arial, sans-serif" font-size="24" fill="#555555">${esc(SITE)} · official text, public domain</text>` +
		`</svg>`
	);
}

export const svgHeaders = {
	'content-type': 'image/svg+xml; charset=utf-8',
	// Cards follow the latest data when a platform fetches them (M2-00); keep the cache short.
	'cache-control': 'public, max-age=300',
	'x-content-type-options': 'nosniff'
};
