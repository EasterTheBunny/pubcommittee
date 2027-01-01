// The writes a page can make in place (M2-15), by the same names as the forms write-api serves
// (internal/writeapi/formtable.go). Each entry says which contract request it sends: the method, the path
// with {id} filled from the link's params, and the JSON body built from the fields. Scripts only: without
// them, or when a call fails, the link goes to the write-api form page instead.
import { charterRules } from './rules.ts';
import type { FormOp } from './write.ts';

export type FieldKind = 'hidden' | 'text' | 'textarea' | 'number' | 'select' | 'checks';

/** The values of a form, by field name: a string, or the checked choices of a `checks` field. */
export type Values = Record<string, string | number | string[]>;

/** One check box of a `checks` field. */
export interface Choice {
	value: string;
	label: string;
}

export interface Field {
	name: string;
	label?: string;
	kind: FieldKind;
	/** Dotted key in the request body. */
	key?: string;
	/** Filled into the {id} placeholder of the path instead of the body. */
	path?: boolean;
	required?: boolean;
	/** Sent even when empty (clears a markup reason). */
	keep?: boolean;
	int?: boolean;
	limit?: number;
	options?: string[];
	/** A `checks` field: the choices, unless the page gives them (the sections of the latest version). */
	choices?: Choice[];
	/** The body holds a list: the checked choices of a `checks` field. */
	multi?: boolean;
}

export interface WriteOp {
	method: 'POST' | 'PUT' | 'DELETE';
	path: string;
	title: string;
	button: string;
	fixed?: Record<string, unknown>;
	fields: Field[];
	/** The public-content warning shows above the form. */
	content?: boolean;
	/** A line of guidance above the fields. */
	hint?: string;
	/** The answer's id names the page to land on. */
	created?: 'thread' | 'suggestion';
	/** A moderator action: the words of the confirmation popup, which names the action, the item, and the rule (M2-26). */
	confirm?: (v: Values) => string;
}

// Every moderator action asks first and says it is logged publicly (M2-26).
const loggedPublicly =
	' It is recorded in the public moderation log with the rule and your role id, never the words.';
const said = (v: Values, name: string, alt: string) => String(v[name] ?? '') || alt;

const id: Field = { name: 'id', kind: 'hidden', path: true, required: true };
const hid = (name: string, key = name): Field => ({ name, kind: 'hidden', key, required: true });
const text = (name: string, label: string, limit: number, required = false): Field => ({
	name,
	label,
	kind: 'text',
	key: name,
	limit,
	required
});
const area = (name: string, label: string, limit: number, required = false): Field => ({
	name,
	label,
	kind: 'textarea',
	key: name,
	limit,
	required
});
const lines: Field[] = [
	hid('bill', 'anchor.bill'),
	hid('code', 'anchor.code'),
	hid('section', 'anchor.section'),
	{
		name: 'from',
		label: 'First line',
		kind: 'number',
		key: 'anchor.from',
		int: true,
		required: true
	},
	{ name: 'to', label: 'Last line', kind: 'number', key: 'anchor.to', int: true, required: true }
];
const suggestFields: Field[] = [
	text('title', 'Short title', 200, true),
	area('replacement', 'Replacement words', 8000),
	area('reason', 'Why', 1000, true)
];
// A choice of the charter's rule ids, blank first so none is picked by default (M2-19).
const rule: Field = {
	name: 'rule',
	label: 'Rule',
	kind: 'select',
	key: 'rule',
	required: true,
	options: ['', ...charterRules]
};
const item = (): Field =>
	text('target', 'Item (comment/<id>, thread/<id>, suggestion/<id>, steward-note/<id>)', 80, true);
const private_ = (value: string) => ({ value });
/** The reason tags of an Oppose (design/03 § Bill-level signal): all optional; a Support carries none. */
export const reasonChoices: Choice[] = [
	{ value: 'too-complex', label: 'Too complex' },
	{ value: 'unrelated-riders', label: 'Unrelated riders' },
	{ value: 'disagree-with-policy', label: 'I disagree with the policy' }
];
const signal = '/v1/signals/bill_signal/{id}';

export const writeOps: Partial<Record<FormOp, WriteOp>> = {
	comment: {
		method: 'POST',
		path: '/v1/threads',
		title: 'Comment on these lines',
		button: 'Publish comment',
		content: true,
		created: 'thread',
		fields: [...lines, area('body', 'Your comment', 4000, true)]
	},
	reply: {
		method: 'POST',
		path: '/v1/threads/{id}/comments',
		title: 'Reply to a thread',
		button: 'Publish reply',
		content: true,
		fields: [id, area('body', 'Your reply', 4000, true)]
	},
	'suggestion-comment': {
		method: 'POST',
		path: '/v1/suggestions/{id}/comments',
		title: 'Comment on this suggested edit',
		button: 'Publish comment',
		content: true,
		fields: [id, area('body', 'Your comment', 4000, true)]
	},
	suggest: {
		method: 'POST',
		path: '/v1/suggestions',
		title: 'Suggest an edit',
		button: 'Publish suggested edit',
		content: true,
		hint: '{limit}',
		created: 'suggestion',
		fields: [...lines, ...suggestFields]
	},
	revise: {
		method: 'POST',
		path: '/v1/suggestions/{id}/revisions',
		title: 'Revise your suggested edit',
		button: 'Publish revision',
		content: true,
		fields: [id, { ...hid('base_revision'), int: true }, ...suggestFields]
	},
	'withdraw-suggestion': {
		method: 'DELETE',
		path: '/v1/suggestions/{id}',
		title: 'Withdraw your suggested edit',
		button: 'Withdraw suggested edit',
		fields: [id]
	},
	'withdraw-comment': {
		method: 'DELETE',
		path: '/v1/comments/{id}',
		title: 'Withdraw your comment',
		button: 'Withdraw comment',
		fields: [id]
	},
	'wording-fix': {
		method: 'POST',
		path: '/v1/suggestions/{id}/wording-fix',
		title: 'Decide on the offered wording fix',
		button: 'Decide',
		fields: [
			id,
			{
				name: 'decision',
				label: 'Decision',
				kind: 'select',
				key: 'decision',
				required: true,
				options: ['accept', 'reject']
			}
		]
	},
	flag: {
		method: 'POST',
		path: '/v1/flags',
		title: 'Flag this for moderators',
		button: 'Send flag',
		fields: [hid('target'), rule]
	},
	support: {
		method: 'PUT',
		path: '/v1/signals/support/{id}',
		title: 'Support this suggested edit',
		button: 'Support',
		fixed: private_('support'),
		fields: [id]
	},
	unsupport: {
		method: 'DELETE',
		path: '/v1/signals/support/{id}',
		title: 'Withdraw your support',
		button: 'Withdraw support',
		fields: [id]
	},
	'bill-support': {
		method: 'PUT',
		path: signal,
		title: 'Support this bill',
		button: 'Support the bill',
		fixed: private_('support'),
		fields: [id]
	},
	'bill-oppose': {
		method: 'PUT',
		path: signal,
		title: 'Oppose this bill',
		button: 'Oppose the bill',
		fixed: private_('oppose'),
		fields: [
			id,
			{
				name: 'reasons',
				label: 'Why you oppose it (optional)',
				kind: 'checks',
				key: 'reasons',
				multi: true,
				choices: reasonChoices
			},
			{
				name: 'riders',
				label: 'Sections that are riders (from the latest version)',
				kind: 'checks',
				key: 'rider_sections',
				multi: true
			}
		],
		hint: 'Your signal is private. Rider sections can be chosen only with the reason unrelated riders.'
	},
	'bill-withdraw': {
		method: 'DELETE',
		path: signal,
		title: 'Withdraw your signal on this bill',
		button: 'Withdraw signal',
		fields: [id]
	},
	'markup-request': {
		method: 'PUT',
		path: '/v1/markup-requests/{id}',
		title: 'Ask for this bill to be marked up',
		button: 'Request markup',
		fields: [id, { ...area('reason', 'Reason (optional)', 1000), keep: true }]
	},
	'markup-withdraw': {
		method: 'DELETE',
		path: '/v1/markup-requests/{id}',
		title: 'Withdraw your markup request',
		button: 'Withdraw request',
		fields: [id]
	},
	steward: {
		method: 'POST',
		path: '/v1/steward/suggestions/{id}/actions',
		title: 'Steward action',
		button: 'Apply action',
		fields: [
			id,
			{
				name: 'action',
				label: 'Action',
				kind: 'select',
				key: 'action',
				required: true,
				options: ['mark-well-formed', 'offer-wording-fix', 're-anchor', 'flag-changed']
			},
			{
				...area('note', 'Public note (optional, shown with the action under your role id)', 500),
				key: 'note'
			},
			{
				...text('fix_title', 'Wording fix: title (offer-wording-fix)', 200),
				key: 'wording_fix.title'
			},
			{
				...area('fix_replacement', 'Wording fix: replacement', 8000),
				key: 'wording_fix.replacement'
			},
			{ ...area('fix_reason', 'Wording fix: reason', 1000), key: 'wording_fix.reason' },
			{ ...text('bill', 'Re-anchor: bill id', 80), key: 'anchor.bill' },
			{ ...text('code', 'Re-anchor: version code', 80), key: 'anchor.code' },
			{ ...text('section', 'Re-anchor: section', 80), key: 'anchor.section' },
			{
				name: 'from',
				label: 'Re-anchor: first line',
				kind: 'number',
				key: 'anchor.from',
				int: true
			},
			{ name: 'to', label: 'Re-anchor: last line', kind: 'number', key: 'anchor.to', int: true }
		],
		hint: 'A long re-anchor reads poorly on a phone.'
	},
	'dismiss-flag': {
		method: 'POST',
		path: '/v1/moderator/flags/{id}/dismissal',
		title: 'Dismiss a flag',
		button: 'Dismiss flag',
		fields: [id, text('reason', 'Reason', 500)],
		confirm: (v) => `You are about to dismiss flag ${said(v, 'id', 'you chose')}.` + loggedPublicly
	},
	remove: {
		method: 'POST',
		path: '/v1/moderator/removals',
		title: 'Remove an item',
		button: 'Remove item',
		fields: [item(), rule, text('reason', 'Reason', 500)],
		confirm: (v) =>
			`You are about to remove ${said(v, 'target', 'the item you chose')} under rule ` +
			`${said(v, 'rule', 'the rule you chose')}.` +
			loggedPublicly
	},
	suspend: {
		method: 'POST',
		path: '/v1/moderator/suspensions',
		title: 'Suspend an author',
		button: 'Suspend author',
		fields: [item(), rule, text('reason', 'Reason', 500, true)],
		confirm: (v) =>
			`You are about to suspend the writer of ${said(v, 'target', 'the item you chose')} under rule ` +
			`${said(v, 'rule', 'the rule you chose')}.` +
			loggedPublicly
	}
};

/** The fields a person sees (the rest come from the link). */
export const visibleFields = (op: WriteOp) => op.fields.filter((f) => f.kind !== 'hidden');

/** Sets a dotted key in a nested object. */
function put(out: Record<string, unknown>, key: string, value: unknown) {
	const parts = key.split('.');
	let at = out;
	for (const p of parts.slice(0, -1)) {
		at = (at[p] ??= {}) as Record<string, unknown>;
	}
	at[parts[parts.length - 1]] = value;
}

/** The request path and JSON body for the values of a form (every value a string, as an input gives it). */
export function buildRequest(
	op: WriteOp,
	values: Values
): { path: string; body: Record<string, unknown> | undefined } {
	let path = op.path;
	const body: Record<string, unknown> = { ...op.fixed };
	// Rider sections hide until the reason unrelated riders is checked; a pick left under it is not sent.
	const reasons = values.reasons;
	const withRiders = Array.isArray(reasons) && reasons.includes('unrelated-riders');
	for (const f of op.fields) {
		if (f.multi) {
			const picked = values[f.name];
			if (Array.isArray(picked) && picked.length > 0 && (f.name !== 'riders' || withRiders)) {
				put(body, f.key ?? f.name, picked);
			}
			continue;
		}
		const v = String(values[f.name] ?? '').trim();
		if (f.path) {
			path = path.replace(`{${f.name}}`, encodeURIComponent(v));
		} else if (f.key && (v !== '' || f.keep)) {
			put(body, f.key, f.int && v !== '' ? Number(v) : v);
		}
	}
	return { path, body: Object.keys(body).length > 0 || op.method !== 'DELETE' ? body : undefined };
}
