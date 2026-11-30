// Loaders for review-item pages and cards. Official text of an anchor comes from read-api's line
// range; `user` text is passed through only to the page, in fields of its own (design/10).
import { error } from '@sveltejs/kit';
import { rangeParam } from '#lib/anchors.ts';
import { billFacts, type BillFacts, type WhereFacts } from '#lib/cards.ts';
import { readApi } from '#lib/server/api.ts';
import type { AnchorRef, Bill, Comment, Line, Suggestion, Thread } from '#lib/types.ts';

type Fetch = typeof fetch;

export interface AnchorContext {
	bill: Bill;
	facts: BillFacts;
	where: WhereFacts;
	lines: Line[];
}

/** The bill and the official words an item is anchored on, at the version it was written against. */
export async function loadAnchorContext(f: Fetch, a: AnchorRef): Promise<AnchorContext | null> {
	const [bill, range, section] = await Promise.all([
		readApi.getBill(f, a.bill),
		readApi.getLineRange(f, {
			bill: a.bill,
			version: a.code,
			section: a.section,
			range: rangeParam(a.from, a.to)
		}),
		readApi.getSection(f, { bill: a.bill, version: a.code, section: a.section })
	]);
	if (!bill.ok || !range.ok) return null;
	const v = bill.data.versions.find((x) => x.code === a.code);
	return {
		bill: bill.data,
		facts: billFacts(bill.data),
		lines: range.data.lines,
		where: {
			versionLabel: v ? `${v.type} (${v.code})` : a.code,
			sectionLabel: section.ok ? section.data.section.label : `Section ${a.section}`,
			heading: section.ok ? section.data.section.heading : '',
			range: { from: a.from, to: a.to },
			officialLines: range.data.lines.map((l) => l.text)
		}
	};
}

/** A card needs the anchored words; without them the item cannot be shown at all. */
export function requireContext(ctx: AnchorContext | null): AnchorContext {
	if (!ctx) error(503, 'The bill text this item is anchored on is not available right now.');
	return ctx;
}

export async function loadThread(
	f: Fetch,
	id: string
): Promise<{ thread: Thread; replies: Comment[]; ctx: AnchorContext | null }> {
	const t = await readApi.getThread(f, id);
	if (!t.ok) error(t.status === 404 ? 404 : 503, 'This thread is not available.');
	const [comments, ctx] = await Promise.all([
		t.data.state === 'visible' ? readApi.listComments(f, id) : Promise.resolve(null),
		loadAnchorContext(f, t.data.anchor)
	]);
	const all = comments && comments.ok ? ((comments.data.items ?? []) as Comment[]) : [];
	return { thread: t.data, replies: all.filter((c) => c.id !== t.data.root.id), ctx };
}

export async function loadSuggestion(
	f: Fetch,
	id: string
): Promise<{ suggestion: Suggestion; ctx: AnchorContext | null }> {
	const s = await readApi.getSuggestion(f, id);
	if (!s.ok) error(s.status === 404 ? 404 : 503, 'This suggested edit is not available.');
	return { suggestion: s.data, ctx: await loadAnchorContext(f, s.data.anchor) };
}

/**
 * The comments on a suggested edit (M2-19): its own thread has the id `ts-<suggestion id>`, which the first
 * comment creates. No thread yet is no comments, not an error. Comment text is `user`.
 */
export async function loadSuggestionComments(
	f: Fetch,
	suggestionId: string
): Promise<{ threadId: string; thread: Thread | null; comments: Comment[] }> {
	const threadId = `ts-${suggestionId}`;
	const t = await readApi.getThread(f, threadId);
	if (!t.ok || t.data.state !== 'visible')
		return { threadId, thread: t.ok ? t.data : null, comments: [] };
	const comments = await readApi.listComments(f, threadId);
	return {
		threadId,
		thread: t.data,
		comments: comments.ok ? ((comments.data.items ?? []) as Comment[]) : []
	};
}

/** The review items of one official version, for the side-by-side view (M2-15). Comment and suggestion text is `user`. */
export interface ReviewItems {
	/** False when read-api could not list them; the page says so rather than showing none. */
	available: boolean;
	/** The line comment threads (never a suggested edit's own thread, `ts-<id>`; M2-20). */
	threads: Thread[];
	/** The comments of each thread in `threads`, oldest first, by thread id (the whole chain; M2-21 collapses it). */
	comments: Record<string, Comment[]>;
	suggestions: Suggestion[];
}

/** A suggested edit's own comment thread is shown on the suggestion's page, never in the bill text. */
export const isSuggestionThread = (t: Thread) => !!t.suggestion_id || t.id.startsWith('ts-');

/**
 * A withdrawn comment with no responses is hidden from the bill view and its counts (M2-22): leaving a
 * placeholder would let a person clutter the page on purpose. Its own address still shows it as withdrawn, and
 * one with replies keeps its placeholder, so the replies still read in place.
 */
export const isHiddenWithdrawn = (t: Thread) =>
	t.root.state === 'withdrawn' && (t.reply_count ?? 0) === 0;

export async function loadReviewItems(
	f: Fetch,
	bill: string,
	code: string,
	withComments = true
): Promise<ReviewItems> {
	const [threads, suggestions] = await Promise.all([
		readApi.listThreads(f, bill, code),
		readApi.listSuggestions(f, bill, code)
	]);
	const visible = <T extends { state: string }>(xs: T[]) => xs.filter((x) => x.state === 'visible');
	const lineThreads = threads.ok
		? visible((threads.data.items ?? []) as Thread[]).filter(
				(t) => !isSuggestionThread(t) && !isHiddenWithdrawn(t)
			)
		: [];
	const comments: Record<string, Comment[]> = {};
	if (withComments) {
		await Promise.all(
			lineThreads.map(async (t) => {
				const r = await readApi.listComments(f, t.id);
				// Without its comments a thread still shows its first one.
				comments[t.id] = r.ok ? ((r.data.items ?? []) as Comment[]) : [t.root];
			})
		);
	}
	return {
		available: threads.ok && suggestions.ok,
		threads: lineThreads,
		comments,
		suggestions: suggestions.ok ? visible((suggestions.data.items ?? []) as Suggestion[]) : []
	};
}
