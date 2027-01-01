// Links to the write-api forms (M2-15). The web host never sees the session cookie, so every write is a
// link to a page write-api serves (it holds the person's anti-forgery token) and returns here afterwards.
// Nothing here runs a write; each address is plain, so it works without scripts.

/** The forms write-api serves (internal/writeapi/formtable.go). */
export type FormOp =
	| 'comment'
	| 'reply'
	| 'suggest'
	| 'suggestion-comment'
	| 'revise'
	| 'withdraw-suggestion'
	| 'withdraw-comment'
	| 'wording-fix'
	| 'flag'
	| 'support'
	| 'unsupport'
	| 'bill-support'
	| 'bill-oppose'
	| 'bill-withdraw'
	| 'markup-request'
	| 'markup-withdraw'
	| 'steward'
	| 'dismiss-flag'
	| 'remove'
	| 'suspend'
	| 'name'
	| 'signout';

/** Address of a form, with its inputs prefilled and the page to return to. */
export function formHref(
	api: string,
	op: FormOp,
	params: Record<string, string | number>,
	next: string
): string {
	const u = new URL(`${api}/forms/${op}`);
	for (const [k, v] of Object.entries(params)) u.searchParams.set(k, String(v));
	u.searchParams.set('next', next);
	return u.toString();
}

/** Where a person manages their account: write-api shows the sign-in choice when there is no session. */
export const accountHref = (api: string, next?: string) =>
	next ? `${api}/account?next=${encodeURIComponent(next)}` : `${api}/account`;
export const inboxHref = (api: string) => `${api}/account/inbox`;

/** What the page says after write-api returns with `?written=<op>`. Holds no count (a count changes only at a batch). */
export const writtenNotices: Record<string, string> = {
	comment: 'Your comment is published.',
	reply: 'Your reply is published.',
	suggest: 'Your suggested edit is published.',
	'suggestion-comment': 'Your comment is published.',
	revise: 'Your revision is published.',
	'withdraw-suggestion': 'Your suggested edit is withdrawn.',
	'withdraw-comment': 'Your comment is withdrawn.',
	'wording-fix': 'Your decision on the wording fix is recorded.',
	flag: 'Your flag was sent to the moderators.',
	support: 'Your support is recorded. Published counts change only when a batch is published.',
	unsupport: 'Your support is withdrawn. Published counts change only when a batch is published.',
	'bill-support':
		'Your signal is recorded. Published counts change only when a batch is published.',
	'bill-oppose': 'Your signal is recorded. Published counts change only when a batch is published.',
	'bill-withdraw':
		'Your signal is withdrawn. Published counts change only when a batch is published.',
	'markup-request': 'Your markup request is recorded.',
	'markup-withdraw': 'Your markup request is withdrawn.',
	steward: 'The steward action is recorded in the public log.',
	'dismiss-flag': 'The flag is dismissed.',
	remove: 'The item is removed and the action is in the public log.',
	suspend: 'The author is suspended and the action is in the public log.',
	name: 'Your display name is saved.'
};

/** Which control a selected state belongs to: the item it is about and, for a bill signal, the value. */
export interface Toggle {
	kind: 'support' | 'bill_signal' | 'markup_request';
	id: string;
	/** The value this control sets; absent on a control that sets the only value (support, markup request). */
	value?: 'support' | 'oppose';
	/** A control that withdraws: it shows only while there is something to withdraw. */
	withdraw?: boolean;
}

/**
 * What a return address says about a toggle (without scripts): `?written=<op>&item=<id>` from write-api.
 * Returns whether the control is selected, or undefined when the address says nothing about it.
 */
export function selectedByMarker(
	t: Toggle,
	written: string | null,
	item: string | null
): boolean | undefined {
	if (!written || item !== t.id) return undefined;
	switch (t.kind) {
		case 'support':
			return written === 'support' ? true : written === 'unsupport' ? false : undefined;
		case 'markup_request':
			return written === 'markup-request'
				? true
				: written === 'markup-withdraw'
					? false
					: undefined;
		case 'bill_signal':
			if (written === 'bill-withdraw') return false;
			if (written === 'bill-support') return t.value === 'support';
			if (written === 'bill-oppose') return t.value === 'oppose';
			return undefined;
	}
}

/** What the person's own list says about a toggle (with scripts): undefined until the list is known. */
export function selectedByList(
	t: Toggle,
	mine: Record<string, 'support' | 'oppose'> | null
): boolean | undefined {
	if (!mine) return undefined;
	const v = mine[`${t.kind}:${t.id}`];
	return t.value ? v === t.value : v !== undefined;
}
