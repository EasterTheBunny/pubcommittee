// read-api client. Server-side GET only, with the generated types (architecture § Web tier).
// No credentials, no cookies: the web host holds none and sends none.
import type { components, operations } from '../api/schema';

/** Where this server reads from (the `local` target in development). */
export const readApiUrl = () =>
	(process.env.READ_API_URL ?? 'http://localhost:8080').replace(/\/$/, '');

/** Where browsers and machines find the same resources (rel="alternate", 303); defaults to the read URL. */
export const publicApiUrl = () => (process.env.PUBLIC_API_URL ?? readApiUrl()).replace(/\/$/, '');

/** Where browsers reach write-api: sign-in, the forms, and the signed-in pages (M2-15). Links only; the web host never calls it. */
export const writeApiUrl = () =>
	(process.env.PUBLIC_WRITE_API_URL ?? 'http://localhost:8082').replace(/\/$/, '');

/** Where this server reads write-api's public push key (one GET, no cookie); defaults to the public address. */
export const writeApiInternalUrl = () =>
	(process.env.WRITE_API_URL ?? writeApiUrl()).replace(/\/$/, '');

/** The provisional default of write-api's SUGGESTION_MAX_LINES, used until write-api answers. */
const DEFAULT_SUGGESTION_LINES = 3;
let suggestionLines: { until: number; value: number } | null = null;

/**
 * The most lines a suggested edit may cover without the steward role (0 is no limit), as write-api says in
 * its public `GET /v1/me` (M2-19; tuned from tester sessions, so never hard-coded). One request a minute at
 * most, no cookie; when write-api cannot be reached the page uses the provisional default and the person's
 * own `GET /v1/me` corrects it with scripts.
 */
export async function suggestionMaxLines(f: typeof fetch = fetch): Promise<number> {
	if (suggestionLines && suggestionLines.until > Date.now()) return suggestionLines.value;
	let value = suggestionLines?.value ?? DEFAULT_SUGGESTION_LINES;
	try {
		const res = await f(`${writeApiInternalUrl()}/v1/me`, { signal: AbortSignal.timeout(2000) });
		if (res.ok) {
			const n = ((await res.json()) as { suggestion_max_lines?: number }).suggestion_max_lines;
			if (typeof n === 'number' && Number.isInteger(n) && n >= 0) value = n;
		}
	} catch {
		// Keep the last value, or the default.
	}
	suggestionLines = { until: Date.now() + 60_000, value };
	return value;
}

export type Problem = components['schemas']['Problem'];

export type ApiResult<T> =
	| { ok: true; data: T; cacheControl: string | null }
	| { ok: false; status: number; problem: Problem | null };

type Query = Record<string, string | number | boolean | undefined>;
type Fetch = typeof fetch;

// The web host reads from one address, so every reader shares one rate-limit allowance. Answers
// are cached in memory for the time the API allows (Cache-Control max-age, capped), which keeps
// the web host well inside the limits in api/MACHINE-API.md. Only successful GETs are kept.
const CACHE_MAX_ENTRIES = 500;
const CACHE_CAP_SECONDS = 300;
const cache = new Map<string, { until: number; data: unknown; cacheControl: string | null }>();

function ttlSeconds(cacheControl: string | null): number {
	if (!cacheControl) return 0;
	if (/\bimmutable\b/.test(cacheControl)) return CACHE_CAP_SECONDS;
	const m = /max-age=(\d+)/.exec(cacheControl);
	return m ? Math.min(Number(m[1]), CACHE_CAP_SECONDS) : 0;
}

/** GET one resource. Never throws on an HTTP error; a network failure is status 503. */
export async function apiGet<T>(f: Fetch, path: string, query: Query = {}): Promise<ApiResult<T>> {
	const url = new URL(readApiUrl() + path);
	for (const [k, v] of Object.entries(query)) {
		if (v !== undefined && v !== '') url.searchParams.set(k, String(v));
	}
	const key = url.toString();
	const hit = cache.get(key);
	if (hit && hit.until > Date.now()) {
		return { ok: true, data: hit.data as T, cacheControl: hit.cacheControl };
	}
	let res: Response;
	try {
		res = await f(url, {
			method: 'GET',
			headers: { accept: 'application/json', 'user-agent': 'pubcommittee-web' }
		});
	} catch {
		return { ok: false, status: 503, problem: null };
	}
	if (!res.ok) {
		let problem: Problem | null = null;
		try {
			problem = (await res.json()) as Problem;
		} catch {
			// not a problem document
		}
		return { ok: false, status: res.status, problem };
	}
	return {
		ok: true,
		data: (await res.json()) as T,
		cacheControl: res.headers.get('cache-control')
	};
}

type Body<Op extends keyof operations> = operations[Op]['responses'] extends { 200: infer R }
	? R extends { content: { 'application/json': infer J } }
		? J
		: never
	: never;

type Path<Op extends keyof operations> = operations[Op] extends { parameters: { path: infer P } }
	? P
	: never;

const enc = encodeURIComponent;

export const readApi = {
	listBills: (f: Fetch, q: operations['listBills']['parameters']['query'] = {}) =>
		apiGet<Body<'listBills'>>(f, '/v1/bills', q as Query),
	getBill: (f: Fetch, bill: string) => apiGet<Body<'getBill'>>(f, `/v1/bills/${enc(bill)}`),
	getVersion: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'getVersion'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}`),
	getSection: (f: Fetch, p: Path<'getSection'>) =>
		apiGet<Body<'getSection'>>(
			f,
			`/v1/bills/${enc(p.bill)}/v/${enc(p.version)}/s/${enc(p.section)}`
		),
	getLineRange: (f: Fetch, p: Path<'getLineRange'>) =>
		apiGet<Body<'getLineRange'>>(
			f,
			`/v1/bills/${enc(p.bill)}/v/${enc(p.version)}/s/${enc(p.section)}/l/${enc(p.range)}`
		),
	getSectionLatest: (f: Fetch, p: Path<'getSectionLatest'>) =>
		apiGet<Body<'getSectionLatest'>>(f, `/v1/bills/${enc(p.bill)}/s/${enc(p.section)}`),
	getLineRangeLatest: (f: Fetch, p: Path<'getLineRangeLatest'>) =>
		apiGet<Body<'getLineRangeLatest'>>(
			f,
			`/v1/bills/${enc(p.bill)}/s/${enc(p.section)}/l/${enc(p.range)}`
		),
	listExplanations: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'listExplanations'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/explanations`, {
			limit: 200
		}),
	getBillSummary: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'getBillSummary'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/summary`),
	getVersionChangeSummary: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'getVersionChangeSummary'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/changes`),
	listCitations: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'listCitations'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/citations`, {
			limit: 200
		}),
	compareVersions: (f: Fetch, bill: string, version: string, other: string) =>
		apiGet<Body<'compareVersions'>>(
			f,
			`/v1/bills/${enc(bill)}/v/${enc(version)}/compare/${enc(other)}`
		),
	getThread: (f: Fetch, id: string) => apiGet<Body<'getThread'>>(f, `/v1/threads/${enc(id)}`),
	listComments: (f: Fetch, id: string) =>
		apiGet<Body<'listComments'>>(f, `/v1/threads/${enc(id)}/comments`, { limit: 100 }),
	getSuggestion: (f: Fetch, id: string) =>
		apiGet<Body<'getSuggestion'>>(f, `/v1/suggestions/${enc(id)}`),
	listSuggestionRevisions: (f: Fetch, id: string) =>
		apiGet<Body<'listSuggestionRevisions'>>(f, `/v1/suggestions/${enc(id)}/revisions`),
	listThreads: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'listThreads'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/threads`, {
			limit: 200
		}),
	listSuggestions: (f: Fetch, bill: string, version: string) =>
		apiGet<Body<'listSuggestions'>>(f, `/v1/bills/${enc(bill)}/v/${enc(version)}/suggestions`, {
			limit: 200
		}),
	getBillSnapshot: (f: Fetch, bill: string) =>
		apiGet<Body<'getBillSnapshot'>>(f, `/v1/snapshots/bills/${enc(bill)}`, { limit: 200 }),
	getItemSnapshot: (f: Fetch, kind: string, id: string) =>
		apiGet<Body<'getItemSnapshot'>>(f, `/v1/snapshots/items/${enc(kind)}/${enc(id)}`),
	getBrief: (f: Fetch, bill: string) => apiGet<Body<'getBrief'>>(f, `/v1/briefs/${enc(bill)}`),
	getSelectionPolicy: (f: Fetch) => apiGet<Body<'getSelectionPolicy'>>(f, '/v1/selection-policy'),
	listModerationLog: (f: Fetch, cursor?: string) =>
		apiGet<Body<'listModerationLog'>>(f, '/v1/moderation-log', { cursor, limit: 50 })
};
