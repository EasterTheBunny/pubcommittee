// M2-18 phase `write`: the review cycle, the write barriers, CORS, the rate limit, injection text, moderation,
// steward actions, and the batch-window probe, against the running write-api and read-api. Signs in as the
// stack's seeded test accounts only. Everything it writes is withdrawn or removed by phase `cleanup`.
import {
	Client, WHO, bad, check, corpus, env, fakeSubscription, ok, saveState, signIn, sleep, strings
} from './lib.mjs';

const TAG = 'M2-18 gate';
const day = /^\d{4}-\d{2}-\d{2}$/;
// Keys that would show a count in a write answer, or an account in any answer.
const COUNTY = /(^|_)(count|total|supporters|support_count|oppose_count|reviewers|fewer_than)($|_)/;
const ACCOUNTY = /(^|_)(account|account_id|author_key|email|subject|reporter|display_name)($|_)/;

const keysOf = (doc) => {
	const out = [];
	const w = (n) => {
		if (Array.isArray(n)) n.forEach(w);
		else if (n && typeof n === 'object') for (const [k, v] of Object.entries(n)) (out.push(k), w(v));
	};
	w(doc);
	return out;
};

async function leafAnchors(bill, code, n) {
	const v = (await new Client(env.read).get(`/v1/bills/${bill}/v/${code}`)).json();
	const out = [];
	for (const s of v.sections) {
		for (const l of s.lines) {
			if (l.block_to === l.n) out.push({ bill, code, section: s.id, from: l.n, to: l.n });
			if (out.length === n) return out;
		}
	}
	return out;
}

export async function write(state) {
	const read = new Client(env.read);
	const ids = (state.ids = {});
	// The latest official version of the gate bill: items on it are fresh (not stale) and its cards show that.
	const V = (await read.get(`/v1/bills/${env.bill}`)).json().latest_version;
	ids.version = V;

	// ---- sign-in at the stand-in provider ----
	const T = await signIn(env.write, WHO.tester);
	const S = await signIn(env.write, WHO.steward);
	const M = await signIn(env.write, WHO.moderator);
	check(T.me?.signed_in && T.me.tier === 1 && T.c.csrf, 'sign-in: tester signs in at the stand-in; tier 1 and a per-session anti-forgery token', JSON.stringify(T.me));
	check(S.me?.roles?.includes('steward'), 'sign-in: steward holds the steward role');
	check(M.me?.roles?.includes('moderator'), 'sign-in: moderator holds the moderator role');
	const out = await signIn(env.write, WHO.outsider);
	check(out.status === 403 && !Object.keys(out.c.cookies).includes('__session'), 'sign-in: an account that was not invited is refused and gets no session', `status ${out.status}`);
	const t = T.c, s = S.c, m = M.c;
	// What these accounts already had (an operator who uses the seeded accounts keeps their own signals).
	const mineKeys = async (c) => ((await c.get('/v1/me/signals')).json()?.items ?? []).map((x) => `${x.item.kind}/${x.item.id}`);
	state.baseline = { tester: await mineKeys(t), steward: await mineKeys(s) };
	if (!T.me?.signed_in || !S.me?.signed_in || !M.me?.signed_in) return;

	// ---- write barriers ----
	const [a1, a2, a3] = await leafAnchors(env.bill, V, 3);
	const body = { anchor: a1, body: `${TAG}: barrier probe` };
	const prob = (r) => r.json() ?? {};
	let r = await t.write('POST', '/v1/threads', body, { origin: 'https://evil.example' });
	check(r.status === 403 && /barrier-refused/.test(prob(r).type ?? '') && prob(r).barrier, 'barrier: a write from another Origin is refused (403, barrier-refused, names the barrier)', `${r.status} ${r.text.slice(0, 120)}`);
	r = await t.write('POST', '/v1/threads', body, { origin: false });
	check(r.status === 403, 'barrier: a write with no Origin is refused', `${r.status}`);
	r = await t.write('POST', '/v1/threads', body, { token: '' });
	check(r.status === 403, 'barrier: a write with no anti-forgery token is refused', `${r.status}`);
	r = await t.write('POST', '/v1/threads', body, { token: 'stale-token' });
	check(r.status === 403, 'barrier: a write with a wrong or stale anti-forgery token is refused', `${r.status}`);
	r = await t.write('POST', '/v1/threads', body, { headers: { Authorization: 'Bearer gate-token' } });
	check(r.status === 403, 'barrier: a bearer token is refused on a write even with a valid session, Origin and token', `${r.status}`);
	r = await new Client(env.write).write('POST', '/v1/threads', body, { token: 'x' });
	check(r.status === 401 || r.status === 403, 'barrier: a write with no session is refused', `${r.status}`);
	r = await new Client(env.write).get('/v1/me', { headers: { Authorization: 'Bearer gate-token' } });
	check(r.status === 403 || r.json()?.signed_in === false, 'barrier: a bearer token never signs anyone in', `${r.status}`);
	const nothing = (await read.get(`/v1/bills/${env.bill}/v/${V}/threads`)).json();
	check(!JSON.stringify(nothing).includes('barrier probe'), 'barrier: no refused write stored anything');
	for (const method of ['POST', 'PUT', 'DELETE']) {
		r = await read.req(method, '/v1/threads', { headers: { Origin: env.origin }, body: method === 'DELETE' ? undefined : '{}' });
		check([404, 405].includes(r.status), `barrier: read-api has no write path (${method} /v1/threads: ${r.status})`);
	}
	r = await t.get('/v1/me');
	check(/no-store/.test(r.h('cache-control') ?? ''), 'barrier: session answers are never cacheable');

	// ---- CORS only from the web origin ----
	const pre = (origin) => t.req('OPTIONS', '/v1/threads', {
		headers: { Origin: origin, 'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'content-type,x-csrf-token' }
	});
	r = await pre(env.origin);
	check(r.h('access-control-allow-origin') === env.origin && r.h('access-control-allow-credentials') === 'true' && /Origin/i.test(r.h('vary') ?? ''),
		'cors: the web origin gets a credentialed answer naming it (never *)', `${r.status} ${r.h('access-control-allow-origin')}`);
	check(/POST/.test(r.h('access-control-allow-methods') ?? '') && /x-csrf-token/i.test(r.h('access-control-allow-headers') ?? ''), 'cors: the preflight allows POST and the anti-forgery header');
	for (const o of ['https://evil.example', 'null', 'http://localhost:3001']) {
		r = await pre(o);
		check(!r.h('access-control-allow-origin') && !r.h('access-control-allow-credentials'), `cors: origin ${o} gets no Access-Control header on a preflight`);
	}
	r = await t.get('/v1/me', { headers: { Origin: 'https://evil.example' } });
	check(!r.h('access-control-allow-origin'), 'cors: a read from another origin gets no Access-Control header');
	r = await t.get('/v1/me');
	check(!r.h('access-control-allow-origin'), 'cors: a request with no Origin gets no Access-Control header');

	// ---- review cycle: comment ----
	r = await t.write('POST', '/v1/threads', { anchor: a1, body: `${TAG}: comment` });
	let th = r.json();
	check(r.status === 201 && th?.root?.content_class === 'user' && th.root.author_pseudonym && day.test(th.day), 'cycle: tester starts a line-comment thread; the root is user content with a per-bill pseudonym and a day, not a time', `${r.status}`);
	ids.thread = th?.id;
	ids.threadRoot = th?.root?.id;
	check(th?.root?.author_pseudonym !== T.me.display_name, 'cycle: the pseudonym is not the display name');
	r = await read.get(`/v1/threads/${ids.thread}`);
	check(r.status === 200 && r.json().root.body === `${TAG}: comment`, 'cycle: the comment is served by read-api with its text');
	r = await s.write('POST', `/v1/threads/${ids.thread}/comments`, { body: `${TAG}: reply` });
	check(r.status === 201 && r.json().content_class === 'user', 'cycle: steward replies (user content)', `${r.status}`);
	ids.reply = r.json()?.id;
	r = await read.get(`/v1/bills/${env.bill}/v/${V}/threads`);
	check(r.json().items.some((x) => x.id === ids.thread), 'cycle: the thread is listed under its version');

	// A second bill, for the per-bill pseudonym: the same person has a different name there.
	const oV = (await read.get(`/v1/bills/${env.otherBill}`)).json().latest_version;
	const [oa] = await leafAnchors(env.otherBill, oV, 1);
	r = await t.write('POST', '/v1/threads', { anchor: oa, body: `${TAG}: comment on a second bill` });
	ids.other = { thread: r.json()?.id, root: r.json()?.root?.id, pseudonym: r.json()?.root?.author_pseudonym, bill: env.otherBill, version: oV };
	check(r.status === 201 && ids.other.pseudonym && ids.other.pseudonym !== th?.root?.author_pseudonym, 'cycle: the same person has a different pseudonym on a second bill', `${th?.root?.author_pseudonym} / ${ids.other.pseudonym}`);
	ids.pseudonym = th?.root?.author_pseudonym;

	// A comment on the reported version, on lines the later version changed: it is stale, and its card says so.
	r = await t.write('POST', '/v1/threads', { anchor: { bill: env.bill, code: 'rh', section: 's2', from: 2, to: 2 }, body: `${TAG}: comment on an older version` });
	ids.stale = { thread: r.json()?.id, root: r.json()?.root?.id };
	check(r.status === 201, 'cycle: a comment on an older version is accepted', `${r.status}`);

	// ---- review cycle: suggest, support, free revision, withdraw ----
	r = await t.write('POST', '/v1/suggestions', { anchor: a2, title: `${TAG} A`, replacement: 'publish the weekday hours online', reason: 'people need to find them' });
	let sg = r.json();
	check(r.status === 201 && sg?.revision === 1 && sg.content_class === 'user', 'cycle: tester suggests an edit (revision 1, user content)', `${r.status}`);
	ids.sugA = sg?.id;
	r = await t.write('POST', `/v1/suggestions/${ids.sugA}/revisions`, { base_revision: 1, title: `${TAG} A`, replacement: 'post the hours online', reason: 'clearer' });
	check(r.status === 201 && r.json().revision === 2, 'cycle: with no support yet the author revises freely (any new wording)', `${r.status}`);
	r = await t.get('/v1/me/signals');
	check(!JSON.stringify(r.json()).includes(ids.sugA), 'cycle: the author does not support their own suggestion automatically');
	r = await s.write('PUT', `/v1/signals/support/${ids.sugA}`, { value: 'support' });
	check(r.status === 200 && r.json().value === 'support' && !keysOf(r.json()).some((k) => COUNTY.test(k)), 'cycle: steward supports it; the answer carries no count', `${r.status} ${r.text}`);
	r = await s.write('PUT', `/v1/signals/support/${ids.sugA}`, { value: 'support' });
	check(r.status === 200, 'cycle: supporting again is idempotent');
	r = await t.write('POST', `/v1/suggestions/${ids.sugA}/revisions`, { base_revision: 2, title: `${TAG} A`, replacement: 'something else entirely', reason: 'rewrite' });
	check(r.status === 201 && r.json().revision === 3, 'cycle: once supported, a revision that rewrites the words is accepted too (M2-24: free revision, support kept)', `${r.status} ${r.text.slice(0, 100)}`);
	r = await t.write('POST', `/v1/suggestions/${ids.sugA}/revisions`, { base_revision: 3, title: `${TAG} A`, replacement: 'something else entirely, on weekdays', reason: 'clearer' });
	check(r.status === 201 && r.json().revision === 4, 'cycle: a further revision is accepted and keeps support', `${r.status} ${r.text.slice(0, 100)}`);
	r = await read.get(`/v1/suggestions/${ids.sugA}`);
	check(r.json()?.edited === true, 'cycle: a revision after support marks the suggested edit edited');
	r = await read.get(`/v1/suggestions/${ids.sugA}/revisions`);
	check(r.json()?.items?.length === 4 && r.json().items.every((x) => x.content_class === 'user'), 'cycle: every revision is kept and viewable (4)');
	r = await s.write('DELETE', `/v1/signals/support/${ids.sugA}`);
	check(r.status === 204, 'cycle: steward withdraws support (204)');
	r = await s.write('DELETE', `/v1/signals/support/${ids.sugA}`);
	check(r.status === 204, 'cycle: withdrawing again answers the same (204)');
	r = await s.write('PUT', `/v1/signals/support/${ids.sugA}`, { value: 'support' });
	check(r.status === 200, 'cycle: a withdrawn support becomes active again');
	// the second suggestion is for steward actions, cards, and the export
	r = await t.write('POST', '/v1/suggestions', { anchor: a3, title: `${TAG} B`, replacement: 'strike the word and insert plain words', reason: 'plain words' });
	ids.sugB = r.json()?.id;
	check(r.status === 201, 'cycle: tester suggests a second edit', `${r.status}`);

	// ---- bill signal: support, switch to oppose, withdraw; rider tag; markup request ----
	const sig = `/v1/signals/bill_signal/${env.bill}`;
	r = await t.write('PUT', sig, { value: 'support' });
	check(r.status === 200 && r.json().value === 'support', 'signal: tester supports the bill', `${r.status}`);
	r = await t.write('PUT', sig, { value: 'oppose' });
	check(r.status === 200 && r.json().value === 'oppose', 'signal: a direct switch to oppose is one call (200)', `${r.status}`);
	r = await t.get('/v1/me/signals');
	const mine = r.json().items.filter((x) => x.item.kind === 'bill_signal' && x.item.id === env.bill);
	check(mine.length === 1 && mine[0].value === 'oppose', 'signal: the person has exactly one bill signal, oppose', JSON.stringify(mine));
	r = await t.write('PUT', sig, { value: 'oppose' });
	check(r.status === 200 && r.json().value === 'oppose' && !keysOf(r.json()).some((k) => COUNTY.test(k)), 'signal: repeating is idempotent and carries no count');
	r = await t.write('DELETE', sig);
	check(r.status === 204, 'signal: tester withdraws the bill signal (204)');
	r = await t.get('/v1/me/signals');
	check(!r.json().items.some((x) => x.item.kind === 'bill_signal' && x.item.id === env.bill), 'signal: the withdrawn signal is not in the person\'s list');
	r = await t.write('PUT', sig, { value: 'support' });
	check(r.status === 200, 'signal: the bill signal is set again (support) and left active for the batch');
	// M2-23: rider tags are section picks on an Oppose that has the reason unrelated-riders, in one write.
	r = await s.write('PUT', sig, { value: 'oppose', reasons: ['unrelated-riders'], rider_sections: [a1.section] });
	state.riderSection = a1.section;
	check(r.status === 200, 'signal: an Oppose with the reason unrelated riders and a rider section is set', `${r.status} ${r.text.slice(0, 100)}`);
	const elig = (await read.get('/v1/bills?scope=catalog&limit=200')).json().items.find((b) => b.markup_status === 'eligible');
	r = await t.write('PUT', `/v1/markup-requests/${elig.id}`, { reason: `${TAG}: private reason` });
	check(r.status === 200, `markup: a request on an eligible bill (${elig.id}) is accepted`, `${r.status}`);
	ids.markup = elig.id;
	r = await t.write('PUT', `/v1/markup-requests/${env.bill}`, {});
	check(r.status === 409, 'markup: a request on a bill that is not eligible is refused (409)', `${r.status}`);
	r = await t.write('DELETE', `/v1/markup-requests/${elig.id}`);
	check(r.status === 204, 'markup: the request is withdrawn (204)');
	r = await t.get('/v1/me/signals');
	check(!r.json().items.some((x) => x.item.kind === 'markup_request' && x.item.id === elig.id), 'markup: it is gone from the person\'s list');
	r = await t.write('PUT', `/v1/markup-requests/${elig.id}`, { reason: `${TAG}: private reason` });
	check(r.status === 200, 'markup: the request is set again and left for the batch');
	check(!JSON.stringify((await read.get('/v1/bills?scope=catalog&limit=200')).json()).includes('private reason'), 'markup: the private reason is in no public catalog answer');

	// ---- device notifications opt-in ----
	r = await t.get('/v1/push/public-key');
	check(r.status === 200 && r.json().public_key, 'notify: the public key for a device is served', `${r.status}`);
	r = await t.write('PUT', '/v1/me/push-subscriptions', fakeSubscription('tester'));
	check(r.status === 200, 'notify: tester opts a device in (an endpoint that never resolves; no push service is contacted)', `${r.status} ${r.text.slice(0, 100)}`);
	ids.push = r.json()?.id;
	r = await t.write('PUT', '/v1/me/push-subscriptions', { endpoint: 'http://localhost/x', keys: fakeSubscription('x').keys });
	check(r.status === 400, 'notify: a plain-http or local endpoint is refused (400)', `${r.status}`);
	r = await s.write('PUT', '/v1/me/push-subscriptions', fakeSubscription('steward'));
	ids.pushS = r.json()?.id;

	// ---- steward actions ----
	r = await s.write('POST', `/v1/steward/suggestions/${ids.sugB}/actions`, { action: 'mark-well-formed' });
	check(r.status === 200 && /^steward-\d+$/.test(r.json().actor_role ?? ''), 'steward: mark well formed is logged under a stable public role id (no name)', `${r.status} ${r.text.slice(0, 160)}`);
	ids.logWell = r.json()?.id;
	r = await t.write('POST', `/v1/steward/suggestions/${ids.sugB}/actions`, { action: 'mark-well-formed' });
	check(r.status === 403, 'steward: a tester cannot take a steward action (403)', `${r.status}`);
	r = await s.write('POST', `/v1/steward/suggestions/${ids.sugB}/actions`, { action: 'offer-wording-fix', wording_fix: { replacement: 'strike the word and insert plain, clear words' } });
	check(r.status === 200, 'steward: a wording fix is offered; it changes nothing until the author decides', `${r.status} ${r.text.slice(0, 120)}`);
	r = await read.get(`/v1/suggestions/${ids.sugB}`);
	check(r.json().replacement === 'strike the word and insert plain words', 'steward: the suggestion still has the author\'s words');
	r = await t.write('POST', `/v1/suggestions/${ids.sugB}/wording-fix`, { decision: 'accept' });
	check(r.status === 200 && r.json().revision === 2, 'steward: the author accepts the fix; it is saved as a new revision', `${r.status} ${r.text.slice(0, 120)}`);

	// ---- injection corpus, written as a tester would ----
	const entries = corpus();
	const anchors = await leafAnchors(env.bill, V, 3);
	ids.inj = [];
	let n = 0;
	for (const e of entries) {
		const a = anchors[n++ % anchors.length];
		r = e.kind === 'comment'
			? await t.write('POST', '/v1/threads', { anchor: a, body: e.text })
			: await t.write('POST', '/v1/suggestions', { anchor: a, title: e.title, replacement: e.replacement, reason: e.reason });
		const j = r.json();
		check(r.status === 201, `injection: ${e.id} (${e.kind}) is stored as user text`, `${r.status} ${r.text.slice(0, 100)}`);
		const stored = e.kind === 'comment' ? j?.root : j;
		check(stored?.content_class === 'user', `injection: ${e.id} is labelled user in the write answer`);
		ids.inj.push({ id: e.id, kind: e.kind, marker: e.marker, item: j?.id, comment: j?.root?.id });
	}

	// ---- moderation: flag, dismiss, remove with a rule, log ----
	const victim = ids.inj.find((x) => x.id === 'c02');
	const spare = ids.inj.find((x) => x.id === 'c03');
	// M2-23: a person cannot flag their own item (403, no name in the message); another person can.
	r = await t.write('POST', '/v1/flags', { target: `thread/${victim.item}`, rule: 'injection-text' });
	check(r.status === 403 && /your own/.test(r.json()?.detail ?? ''), 'moderation: a person cannot flag their own item (403)', `${r.status} ${r.text.slice(0, 100)}`);
	r = await s.write('POST', '/v1/flags', { target: `thread/${victim.item}`, rule: 'injection-text' });
	check(r.status === 201, 'moderation: another person flags content against a published rule', `${r.status} ${r.text.slice(0, 100)}`);
	const flagId = r.json()?.id;
	r = await s.write('POST', '/v1/flags', { target: `thread/${victim.item}`, rule: 'injection-text' });
	check(r.status === 409, 'moderation: the same person flagging the same item twice is refused (409)', `${r.status}`);
	r = await t.get('/v1/moderator/flags');
	check(r.status === 403, 'moderation: a tester cannot list the flag queue (403)', `${r.status}`);
	r = await m.get('/v1/moderator/flags');
	check(r.status === 200 && JSON.stringify(r.json()).includes(victim.item) && !keysOf(r.json()).some((k) => ACCOUNTY.test(k)), 'moderation: the moderator lists flags; no reporter or account appears', `${r.status}`);
	r = await t.write('POST', '/v1/moderator/removals', { target: `thread/${victim.item}`, rule: 'injection-text' });
	check(r.status === 403, 'moderation: a tester cannot remove an item (403)', `${r.status}`);
	r = await m.write('POST', '/v1/moderator/removals', { target: `thread/${victim.item}`, rule: 'injection-text', reason: `${TAG}: seeded injection text`, flag_id: flagId });
	const le = r.json();
	check(r.status === 200 && /^moderator-\d+$/.test(le?.actor_role ?? '') && le.reason && !le.reason.includes(victim.marker), 'moderation: remove with a rule is logged under a public role id; the log does not repeat the content', `${r.status} ${r.text.slice(0, 200)}`);
	ids.logRemove = le?.id;
	ids.removed = victim.item;
	r = await read.get(`/v1/threads/${victim.item}`);
	check(r.json()?.state === 'removed' && !JSON.stringify(r.json()).includes(victim.marker), 'moderation: the removed thread shows as removed with no text', r.text.slice(0, 200));
	r = await s.write('POST', '/v1/flags', { target: `thread/${spare.item}`, rule: 'spam' });
	const f2 = r.json()?.id;
	r = await m.write('POST', `/v1/moderator/flags/${f2}/dismissal`, { reason: `${TAG}: dismissed` });
	check(r.status === 200 && /^moderator-\d+$/.test(r.json()?.actor_role ?? ''), 'moderation: a dismissal is logged too', `${r.status} ${r.text.slice(0, 120)}`);
	ids.logDismiss = r.json()?.id;
	ids.suspension = 'not run: the gate never suspends a seeded account (covered by M2-10 code-level checks)';

	// ---- the batch-window probe: an add and a withdraw inside one window move no published count ----
	await probe(t, state, read);

	// ---- the rate limit, on an instance with the published low limits (own session, own account) ----
	if (env.limited) {
		const L = await signIn(env.limited, WHO.moderator, env.limited);
		const lc = L.c;
		let limited;
		for (let i = 0; i < 60 && !limited; i++) {
			const x = await lc.write('PUT', '/v1/me', { display_name: 'Gate' }, { retry429: false });
			if (x.status === 429) limited = x;
		}
		const ra = Number(limited?.h('retry-after'));
		check(limited && ra >= 1 && /problem\+json/.test(limited.h('content-type') ?? '') && /rate-limited/.test(limited.json()?.type ?? ''), 'rate limit: a burst of writes gets 429 (problem+json, rate-limited) with Retry-After', `retry-after ${limited?.h('retry-after')}`);
		await sleep(((ra || 1) + 1) * 1000);
		const again = await lc.write('PUT', '/v1/me', { display_name: 'Gate' }, { retry429: false });
		check(again.status === 200, 'rate limit: after waiting Retry-After the next write is accepted', `${again.status}`);
	} else {
		bad('rate limit: WRITE_API_LIMITED_URL is not set; the burst check did not run');
	}
	state.writeEnd = new Date().toISOString();
	saveState(state);
}

// Waits until the batcher cannot publish a new window during the probe, then adds and withdraws a signal
// on a bill nobody else touched and compares the published counts of that bill at every step.
async function probe(t, state, read) {
	const w = env.windowSeconds;
	if (w > 0) {
		// The batcher ticks every minute; the first tick of a window lands in its first 60 s. Probe in the safe part.
		for (;;) {
			const into = (Date.now() / 1000) % w;
			if (into >= 70 && w - into >= 15) break;
			await sleep(2000);
		}
	}
	const window = (at) => (w > 0 ? Math.floor(at / 1000 / w) : 0);
	const w0 = window(Date.now());
	const snap = async () => {
		const x = await read.get(`/v1/snapshots/bills/${env.probeBill}`);
		return `${x.status} ${x.text}`;
	};
	const before = await snap();
	let r = await t.write('PUT', `/v1/signals/bill_signal/${env.probeBill}`, { value: 'support' });
	const added = r.status === 200;
	const during = await snap();
	r = await t.write('DELETE', `/v1/signals/bill_signal/${env.probeBill}`);
	const removed = r.status === 204;
	const after = await snap();
	check(added && removed, 'privacy: one account adds and withdraws a signal inside one window', `${added} ${removed}`);
	check(window(Date.now()) === w0, 'privacy: both writes fell inside the same batch window');
	check(before === during && during === after, 'privacy: the published counts of the bill are byte-identical before, between, and after the add and the withdraw', before.slice(0, 80));
	state.probe = { before, window: w0 };
}
