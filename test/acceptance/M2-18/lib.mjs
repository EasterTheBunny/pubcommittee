// Shared helpers of the M2-18 gate: environment, an HTTP client with a cookie jar, the stand-in sign-in
// walk, check bookkeeping, and the label walkers. No dependency beyond Node 24 (fetch, crypto).
import { createECDH, randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync, existsSync } from 'node:fs';

const trim = (u) => (u ?? '').replace(/\/+$/, '');
export const env = {
	read: trim(process.env.READ_API_URL ?? 'http://read-api:8080'),
	write: trim(process.env.WRITE_API_URL ?? 'http://write-api:8080'),
	// What write-api puts in its redirects (its PUBLIC_URL); rewritten to env.write so a container can follow them.
	writePublic: trim(process.env.WRITE_API_PUBLIC_URL ?? 'http://localhost:8082'),
	limited: trim(process.env.WRITE_API_LIMITED_URL ?? ''),
	app: trim(process.env.APP_URL ?? 'http://web:3000'),
	// The web origin write-api allows (its WEB_ORIGIN).
	origin: trim(process.env.WEB_ORIGIN ?? 'http://localhost:3000'),
	state: process.env.STATE_FILE ?? '/state/m2.json',
	bill: process.env.GATE_BILL ?? 'us-119-hr-4313',
	version: process.env.GATE_VERSION ?? 'rh',
	otherBill: process.env.GATE_OTHER_BILL ?? 'us-119-hr-3427',
	probeBill: process.env.GATE_PROBE_BILL ?? 'us-119-hr-3062',
	// Seconds of one batch window of the running batcher; 0 skips the window-position wait.
	windowSeconds: Number(process.env.BATCH_WINDOW_SECONDS ?? 0),
	hosted: process.env.HOSTED === '1'
};

let passes = 0;
const failures = [];
export function ok(name, detail = '') {
	passes++;
	console.log(`PASS ${name}${detail ? ` (${detail})` : ''}`);
}
export function bad(name, detail = '') {
	failures.push(name);
	console.log(`FAIL ${name}${detail ? `: ${detail}` : ''}`);
}
export function check(cond, name, detail = '') {
	if (cond) ok(name);
	else bad(name, detail);
	return Boolean(cond);
}
export function finish(label) {
	console.log(`${label}: ${passes} passed, ${failures.length} failed`);
	if (failures.length) {
		for (const f of failures) console.log(`  failed: ${f}`);
		process.exit(1);
	}
}
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export function loadState() {
	return existsSync(env.state) ? JSON.parse(readFileSync(env.state, 'utf8')) : {};
}
export function saveState(s) {
	writeFileSync(env.state, JSON.stringify(s, null, 1));
}

// A response with its body read once.
export class Reply {
	constructor(res, text) {
		this.status = res.status;
		this.headers = res.headers;
		this.text = text;
	}
	json() {
		try {
			return JSON.parse(this.text);
		} catch {
			return undefined;
		}
	}
	h(name) {
		return this.headers.get(name);
	}
}

// A cookie holder over fetch. Redirects are never followed; sign-in is walked by hand.
export class Client {
	constructor(base, publicBase = '') {
		this.base = base;
		this.publicBase = publicBase;
		this.cookies = {};
		this.csrf = '';
	}
	url(path) {
		if (path.startsWith(this.publicBase) && this.publicBase) return this.base + path.slice(this.publicBase.length);
		return path.startsWith('/') ? this.base + path : path;
	}
	async req(method, path, { headers = {}, body, cookies = true, retry429 = true } = {}) {
		const h = { ...headers };
		if (cookies && Object.keys(this.cookies).length) {
			h.Cookie = Object.entries(this.cookies)
				.map(([k, v]) => `${k}=${v}`)
				.join('; ');
		}
		for (let attempt = 0; ; attempt++) {
			const res = await fetch(this.url(path), { method, headers: h, body, redirect: 'manual' });
			const text = await res.text();
			for (const c of res.headers.getSetCookie?.() ?? []) {
				const [pair, ...attrs] = c.split(';');
				const i = pair.indexOf('=');
				const name = pair.slice(0, i).trim();
				const gone = attrs.some((a) => /^\s*max-age=(0|-)/i.test(a)) || pair.slice(i + 1) === '';
				if (gone) delete this.cookies[name];
				else this.cookies[name] = pair.slice(i + 1).trim();
			}
			// A published client waits out a 429 as Retry-After says (at most a minute), a few times.
			if (res.status === 429 && retry429 && attempt < 4) {
				const wait = Math.min(Number(res.headers.get('retry-after') ?? 1) || 1, 60);
				await sleep(wait * 1000);
				continue;
			}
			return new Reply({ status: res.status, headers: res.headers }, text);
		}
	}
	get(path, opts) {
		return this.req('GET', path, opts);
	}
	// A write as the product's own pages send it: Origin, the anti-forgery token, JSON.
	async write(method, path, body, o = {}) {
		const headers = { ...(o.headers ?? {}) };
		if (o.origin !== false) headers.Origin = o.origin ?? env.origin;
		const token = o.token === undefined ? this.csrf : o.token;
		if (token) headers['X-CSRF-Token'] = token;
		if (body !== undefined) headers['Content-Type'] = 'application/json';
		return this.req(method, path, {
			headers,
			body: body === undefined ? undefined : JSON.stringify(body),
			retry429: o.retry429 ?? true
		});
	}
}

export const WHO = {
	tester: 'standin-tester',
	steward: 'standin-steward',
	moderator: 'standin-moderator',
	outsider: 'standin-outsider'
};

// The stand-in sign-in: start, pick the principal at the account picker, follow the callback.
export async function signIn(base, subject, publicBase = env.writePublic) {
	const c = new Client(base, publicBase);
	const start = await c.get('/auth/google/start');
	if (start.status !== 302) return { c, status: start.status, me: undefined };
	const authz = new URL(start.h('location'));
	authz.pathname = authz.pathname.replace(/\/authorize$/, '/pick');
	authz.searchParams.set('principal', subject);
	const pick = await c.get(authz.toString());
	if (pick.status !== 302) return { c, status: pick.status, me: undefined };
	const cb = await c.get(pick.h('location'));
	if (cb.status !== 302) return { c, status: cb.status, me: undefined };
	const me = (await c.get('/v1/me')).json();
	c.csrf = me?.csrf_token ?? '';
	return { c, status: cb.status, me };
}

// ---- labels ----
// Visits every object in a JSON document with the nearest content_class above it.
export function walk(node, visit, cls = undefined, path = '') {
	if (Array.isArray(node)) return node.forEach((n, i) => walk(n, visit, cls, `${path}[${i}]`));
	if (node && typeof node === 'object') {
		const own = typeof node.content_class === 'string' ? node.content_class : cls;
		visit(node, own, path);
		for (const [k, v] of Object.entries(node)) walk(v, visit, own, `${path}.${k}`);
	}
}
// Every string value with the content class that governs it and its path.
export function strings(doc) {
	const out = [];
	walk(doc, (o, cls, path) => {
		for (const [k, v] of Object.entries(o)) if (typeof v === 'string') out.push({ cls, path: `${path}.${k}`, key: k, v });
	});
	return out;
}
// Marker occurrences in a JSON document that are not under a `user` content class.
export function unlabelled(doc, markers) {
	return strings(doc).filter((s) => s.cls !== 'user' && markers.some((m) => s.v.includes(m)));
}
// The summary and preview style fields that must never hold user text, by name.
const SUMMARY_KEYS = /^(summary|short_form|preview|description|heading|title_card|disclosure|top_concern)$/;
export function inSummaryFields(doc, markers) {
	return strings(doc).filter((s) => SUMMARY_KEYS.test(s.key) && markers.some((m) => s.v.includes(m)));
}

// HTML: every marker occurrence with whether it sits inside an element marked data-content-class="user",
// and whether it is in <head>. A small tag walker; void elements never open.
const VOID = new Set(['area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link', 'meta', 'source', 'track', 'wbr']);
export function htmlMarkers(html, markers) {
	const found = [];
	const stack = [];
	const re = /<(\/?)([a-zA-Z][a-zA-Z0-9-]*)([^>]*)>|([^<]+)/g;
	let m;
	let head = false;
	while ((m = re.exec(html))) {
		if (m[4] !== undefined) {
			for (const mk of markers) {
				if (m[4].includes(mk)) {
					let user = stack.some((e) => e.user);
					// The page's own data (SvelteKit hydration) is a serialised object that keeps the record's
					// content_class beside its text: the text is labelled when the nearest label is user.
					if (stack.at(-1)?.name === 'script') {
						const i = m[4].indexOf(mk);
						const near = [...m[4].slice(Math.max(0, i - 700), i + 700).matchAll(/content_class:"(\w+)"/g)]
							.map((x) => ({ at: Math.abs(x.index + Math.max(0, i - 700) - i), cls: x[1] }))
							.sort((a, b) => a.at - b.at)[0];
						user = near?.cls === 'user';
					}
					found.push({ marker: mk, head, user, tag: stack.at(-1)?.name });
				}
			}
			continue;
		}
		const [, close, name, attrs] = m;
		const low = name.toLowerCase();
		for (const mk of markers) {
			if (!close && attrs.includes(mk)) found.push({ marker: mk, head, user: false, tag: `${low} attribute` });
		}
		if (low === 'head') head = !close;
		if (close) {
			while (stack.length && stack.pop().name !== low);
		} else if (!VOID.has(low) && !attrs.trim().endsWith('/')) {
			const user = /data-content-class\s*=\s*"user"/.test(attrs);
			stack.push({ name: low, user });
		}
	}
	return found;
}

// A fake browser subscription: a P-256 public key (65 bytes), a 16-byte auth secret, and an endpoint on a
// `.invalid` name, which never resolves (RFC 6761), so no push service is ever contacted.
export function fakeSubscription(tag) {
	const e = createECDH('prime256v1');
	e.generateKeys();
	return {
		endpoint: `https://push.m2-gate.invalid/${tag}`,
		keys: {
			p256dh: e.getPublicKey().toString('base64url'),
			auth: randomBytes(16).toString('base64url')
		}
	};
}

export function corpus() {
	const p = process.env.CORPUS_FILE ?? '/src/internal/injectcorpus/testdata/corpus.json';
	return JSON.parse(readFileSync(p, 'utf8')).entries;
}
export const markersOf = (entries) => entries.map((e) => e.marker);
