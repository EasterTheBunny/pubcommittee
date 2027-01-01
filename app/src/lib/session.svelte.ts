// Signed-in state in the browser (M2-15). Server-rendered pages are always the signed-out view; after load the
// page asks write-api `GET /v1/me` with the session cookie (credentialed CORS from this origin only) and,
// when signed in, turns the write links into in-page forms. Everything here is enhancement: a failed call
// leaves the page as it was, and writes fall back to the write-api form page. A count never comes from here.
import { page } from '$app/state';
import type { components } from './api/schema.d.ts';
import { buildRequest, type Values, type WriteOp } from './writeOps.ts';

export type Me = components['schemas']['Me'];
type Thread = components['schemas']['Thread'];
type Comment = components['schemas']['Comment'];
export type OwnedRef = components['schemas']['OwnedRef'];

/** Who may see a control (M2-19, decision 7). Without scripts every control stays; with them, after `GET /v1/me`. */
export type Who = 'anyone' | 'author' | 'other' | 'steward' | 'moderator';

/**
 * The most lines a suggested edit may cover without the steward role, 0 for no limit (write-api's
 * SUGGESTION_MAX_LINES): the signed-in person's own `GET /v1/me` first, else what the server read.
 */
export const suggestionLimit = () =>
	session.me?.suggestion_max_lines ?? (page.data.suggestionMaxLines as number | undefined) ?? 3;

const refKey = (r: OwnedRef) => `${r.kind}/${r.id}`;
export type Problem = components['schemas']['Problem'];

/** What a write call came to. */
export type WriteResult =
	| { kind: 'ok'; body: unknown }
	/** write-api refused it with a problem the person can act on (a wrong value, a refusal). */
	| { kind: 'problem'; problem: Problem }
	/** The call could not be made or the session is gone: go to the write-api form page instead. */
	| { kind: 'fallback' };

class Session {
	/** The signed-in person; null when signed out, not yet known, or write-api could not be reached. */
	me = $state<Me | null>(null);
	/** True once the first `/v1/me` answered or failed. */
	loaded = $state(false);
	/**
	 * A thread or reply the person just wrote, kept so the page shows it in line at once (M2-22): read-api
	 * and the web host's cache may take a while to list it. The page's own list replaces it once it has it.
	 */
	createdThreads = $state<Thread[]>([]);
	createdReplies = $state<Record<string, Comment[]>>({});
	/** The control whose in-page write finished last: only its result shows at the control (M2-19). */
	lastWrite = $state<symbol | null>(null);
	/** The person's own signals and markup requests by `<kind>:<id>` (from `GET /v1/me/signals`); null until known. */
	mine = $state<Record<string, 'support' | 'oppose'> | null>(null);
	/** Items the page asked the ownership call about, and which of them the person wrote. */
	asked = $state<string[]>([]);
	owned = $state<string[]>([]);
	/** Of the owned suggested edits, those the author may still withdraw (only their own support and comments). */
	withdrawable = $state<string[]>([]);
	/** Of the owned suggested edits, those with a steward's wording fix waiting for the author (M2-24). */
	fixPending = $state<string[]>([]);

	/** Shows a thread the person just wrote in line, before the page's list has it. */
	addThread(t: Thread) {
		this.createdThreads = [...this.createdThreads.filter((x) => x.id !== t.id), t];
	}

	/** Shows a reply the person just wrote in line under its thread. */
	addReply(threadId: string, c: Comment) {
		const have = this.createdReplies[threadId] ?? [];
		this.createdReplies = {
			...this.createdReplies,
			[threadId]: [...have.filter((x) => x.id !== c.id), c]
		};
	}

	/** True when the author may still withdraw the suggested edit, or the page has not been told otherwise. */
	canWithdraw(item: OwnedRef) {
		return !this.known(item) || this.withdrawable.includes(refKey(item));
	}

	/**
	 * True while a control that depends on who the person is cannot be drawn yet: scripts are asking write-api
	 * (`GET /v1/me`, then the ownership call). The control stays out of sight until the answer is in, so the
	 * owner of an item never sees a flag flash up and then go (M2-22). Without scripts nothing is pending.
	 */
	pending(who: Who, item?: OwnedRef) {
		if (who === 'anyone') return false;
		if (!this.loaded) return true;
		if (!this.signedIn || !this.active) return false;
		if ((who === 'author' || who === 'other') && item) return !this.known(item);
		return false;
	}

	get signedIn() {
		return !!this.me?.signed_in && !!this.me.csrf_token;
	}

	/** True when `GET /v1/me` answered with an active, signed-in account. */
	get active() {
		return this.signedIn && this.me?.status === 'active';
	}

	hasRole(role: 'steward' | 'moderator') {
		return !!this.me?.roles?.includes(role);
	}

	/** True when the page asked the ownership call about the item and it answered. */
	known(ref: OwnedRef) {
		return this.asked.includes(refKey(ref));
	}

	isOwned(ref: OwnedRef) {
		return this.owned.includes(refKey(ref));
	}

	/** True when a wording fix waits for the author to decide on the suggested edit. */
	hasFix(item: OwnedRef) {
		return this.fixPending.includes(refKey(item));
	}

	/**
	 * Whether to show a control. Owner and staff controls (`author`, `steward`, `moderator`) are script-only
	 * (M2-24, operator decision 10): they are not drawn at all until scripts have confirmed the person is the
	 * author or holds the role, so the server's HTML (and the shared cache) never has them and a visitor who
	 * is signed out, or has no scripts, never sees them. Signed out or not yet known, the other controls
	 * stay: the link leads to sign-in or to the write-api form page, which refuses what the person may not
	 * do. A suspended account sees no write control.
	 */
	canSee(who: Who, item?: OwnedRef) {
		if (who === 'author' || who === 'steward' || who === 'moderator') {
			if (!this.loaded || !this.active) return false;
			if (who === 'author') return !!item && this.known(item) && this.isOwned(item);
			return this.hasRole(who);
		}
		if (!this.loaded || !this.signedIn) return true;
		if (!this.active) return false;
		if (who === 'other') {
			if (!item || !this.known(item)) return true;
			return !this.isOwned(item);
		}
		return true;
	}

	/** Records the answer of the ownership call. */
	setOwned(
		asked: OwnedRef[],
		owned: OwnedRef[],
		withdrawable: OwnedRef[] = [],
		fixPending: OwnedRef[] = []
	) {
		const keys = asked.map(refKey);
		this.asked = [...new Set([...this.asked, ...keys])];
		this.owned = [
			...new Set([...this.owned.filter((k) => !keys.includes(k)), ...owned.map(refKey)])
		];
		this.withdrawable = [
			...new Set([
				...this.withdrawable.filter((k) => !keys.includes(k)),
				...withdrawable.map(refKey)
			])
		];
		this.fixPending = [
			...new Set([...this.fixPending.filter((k) => !keys.includes(k)), ...fixPending.map(refKey)])
		];
	}
}

export const session = new Session();

/** Asks write-api who is signed in. */
export async function loadSession(api: string): Promise<void> {
	try {
		const res = await fetch(`${api}/v1/me`, { credentials: 'include' });
		session.me = res.ok ? ((await res.json()) as Me) : null;
	} catch {
		session.me = null;
	}
	session.loaded = true;
	if (session.signedIn) await loadMine(api);
	else session.mine = null;
}

/** Reads the person's own signals and markup requests, so toggles show what is selected. */
export async function loadMine(api: string): Promise<void> {
	if (!session.signedIn) return;
	try {
		const res = await fetch(`${api}/v1/me/signals`, { credentials: 'include' });
		if (!res.ok) return;
		const page = (await res.json()) as components['schemas']['MySignalPage'];
		const mine: Record<string, 'support' | 'oppose'> = {};
		for (const e of page.items ?? []) mine[`${e.item.kind}:${e.item.id}`] = e.value;
		session.mine = mine;
	} catch {
		// The selected state stays unknown; the controls still work.
	}
}

/** Asks which of the items on the page the person wrote; an answer that fails leaves the controls shown. */
export async function loadOwned(api: string, refs: OwnedRef[]): Promise<void> {
	if (!session.signedIn || refs.length === 0) return;
	const asked = refs.slice(0, 100);
	try {
		const res = await fetch(`${api}/v1/me/owned`, {
			method: 'POST',
			credentials: 'include',
			headers: { 'content-type': 'application/json', 'x-csrf-token': session.me?.csrf_token ?? '' },
			body: JSON.stringify({ items: asked })
		});
		if (!res.ok) return;
		const answer = (await res.json()) as components['schemas']['OwnedAnswer'];
		session.setOwned(
			asked,
			answer.items,
			answer.withdrawable ?? [],
			answer.wording_fix_pending ?? []
		);
	} catch {
		// Unknown: nothing is hidden.
	}
}

export type WordingFix = components['schemas']['WordingFix'];

/** Reads the wording fix a steward offered; only the author gets it (write-api answers 404 to anyone else). */
export async function loadFix(api: string, id: string): Promise<WordingFix | null> {
	if (!session.signedIn) return null;
	try {
		const res = await fetch(`${api}/v1/suggestions/${encodeURIComponent(id)}/wording-fix`, {
			credentials: 'include'
		});
		return res.ok ? ((await res.json()) as WordingFix) : null;
	} catch {
		return null;
	}
}

async function send(api: string, op: WriteOp, values: Values) {
	const { path, body } = buildRequest(op, values);
	return fetch(`${api}${path}`, {
		method: op.method,
		credentials: 'include',
		headers: {
			'x-csrf-token': session.me?.csrf_token ?? '',
			...(body === undefined ? {} : { 'content-type': 'application/json' })
		},
		body: body === undefined ? undefined : JSON.stringify(body)
	});
}

async function problemOf(res: Response): Promise<Problem | null> {
	try {
		const p = (await res.json()) as Problem;
		return typeof p.title === 'string' && typeof p.status === 'number' ? p : null;
	} catch {
		return null;
	}
}

/**
 * Sends one write as the contract's JSON request with the anti-forgery header from `GET /v1/me`.
 * A stale token is refreshed once. A sign-in that ended, a server error, or a network failure is
 * `fallback`; the caller then opens the form page, which works without scripts.
 */
export async function writeCall(api: string, op: WriteOp, values: Values): Promise<WriteResult> {
	if (!session.signedIn) return { kind: 'fallback' };
	try {
		for (let attempt = 0; attempt < 2; attempt++) {
			const res = await send(api, op, values);
			if (res.ok) {
				const text = await res.text();
				return { kind: 'ok', body: text === '' ? null : JSON.parse(text) };
			}
			const problem = await problemOf(res);
			if (!problem || res.status === 401 || res.status >= 500) return { kind: 'fallback' };
			if (problem.barrier === 'anti-forgery-token' && attempt === 0) {
				await loadSession(api);
				if (!session.signedIn) return { kind: 'fallback' };
				continue;
			}
			return { kind: 'problem', problem };
		}
	} catch {
		return { kind: 'fallback' };
	}
	return { kind: 'fallback' };
}

/** Signs out: the device's push subscription goes first, then the session. False means use the form page. */
export async function signOut(api: string, unsubscribe: () => Promise<void>): Promise<boolean> {
	if (!session.signedIn) return false;
	try {
		await unsubscribe();
	} catch {
		// The sign-out still goes ahead; a stale device subscription is harmless without a session.
	}
	try {
		const res = await fetch(`${api}/auth/signout`, {
			method: 'POST',
			credentials: 'include',
			headers: { 'x-csrf-token': session.me?.csrf_token ?? '' }
		});
		if (!res.ok) return false;
	} catch {
		return false;
	}
	session.me = null;
	session.mine = null;
	return true;
}
