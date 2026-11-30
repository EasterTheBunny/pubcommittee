// M2-18 hosted gate (cloud phase, `staging`). NOT RUN by the local gate or by an agent: the operator runs it
// (see hosted.sh). It goes through the public edge, with `<domain>` placeholders in the environment, and waits
// out every 429 as Retry-After says (published clients must; the Client in lib.mjs does it).
//
// What it checks without any sign-in: the write barriers from outside (another Origin, no Origin, a bearer
// token, no session), CORS only from the web origin, labels on the machine responses (no seeded injection
// text under a summary or preview field, user text labelled user), exports, the feed and the moderation log,
// the share cards, the brief, and the rate limit (a read burst gets 429 with Retry-After, then succeeds
// after waiting). With a tester session (SESSION_COOKIE and CSRF_TOKEN from a real sign-in in a browser, the
// tester's own, never stored) it also runs a short review cycle on HOSTED_BILL and withdraws it:
// comment, suggest, support, bill-signal switch, withdraw. Real testers are invited people; this adds
// nothing but marked, withdrawn items.
import {
	Client, bad, check, corpus, env, inSummaryFields, markersOf, ok, strings, unlabelled
} from './lib.mjs';

const TAG = 'M2-18 hosted gate';

export async function hosted() {
	for (const k of ['APP_URL', 'READ_API_URL', 'WRITE_API_URL', 'WEB_ORIGIN']) {
		if (!process.env[k]) {
			bad(`hosted: ${k} is not set (use the staging origins, never a real name in this repository)`);
			return;
		}
	}
	const markers = markersOf(corpus());
	const rd = new Client(env.read);
	const wr = new Client(env.write);
	const app = new Client(env.app);
	const bill = process.env.HOSTED_BILL ?? env.bill;

	// ---- barriers from outside ----
	let r = await wr.write('POST', '/v1/threads', { anchor: { bill, code: 'x', section: 's1', from: 1, to: 1 }, body: TAG }, { origin: 'https://evil.example', token: 'x' });
	check(r.status === 403, 'hosted barrier: a write from another Origin is refused', `${r.status}`);
	r = await wr.write('POST', '/v1/threads', {}, { origin: false, token: 'x' });
	check(r.status === 403, 'hosted barrier: a write with no Origin is refused', `${r.status}`);
	r = await wr.write('POST', '/v1/threads', {}, { token: 'x', headers: { Authorization: 'Bearer gate-token' } });
	check(r.status === 403, 'hosted barrier: a bearer token is refused', `${r.status}`);
	r = await wr.write('POST', '/v1/threads', {}, { token: 'x' });
	check(r.status === 401 || r.status === 403, 'hosted barrier: a write with no session is refused', `${r.status}`);
	for (const method of ['POST', 'PUT', 'DELETE']) {
		r = await rd.req(method, '/v1/threads', { headers: { Origin: env.origin }, body: method === 'DELETE' ? undefined : '{}' });
		check([403, 404, 405].includes(r.status), `hosted barrier: read-api has no write path (${method}: ${r.status})`);
	}

	// ---- CORS only from the web origin ----
	const pre = (origin) => wr.req('OPTIONS', '/v1/threads', {
		headers: { Origin: origin, 'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'content-type,x-csrf-token' }
	});
	r = await pre(env.origin);
	check(r.h('access-control-allow-origin') === env.origin && r.h('access-control-allow-credentials') === 'true', 'hosted cors: the web origin gets a credentialed answer naming it', `${r.status}`);
	for (const o of ['https://evil.example', 'null']) {
		r = await pre(o);
		check(!r.h('access-control-allow-origin'), `hosted cors: ${o} gets no Access-Control header`);
	}

	// ---- labels, exports, feed, log, cards, brief ----
	const urls = [`/v1/bills/${bill}`, '/v1/exports', '/v1/feed', '/v1/moderation-log', '/v1/bills?scope=catalog&limit=200'];
	for (const u of urls) {
		const x = await rd.get(u);
		const j = x.json();
		check(x.status === 200 && unlabelled(j, markers).length === 0 && inSummaryFields(j, markers).length === 0, `hosted labels: ${u} holds no seeded text outside user records`, `${x.status}`);
	}
	const idx = (await rd.get('/v1/exports')).json();
	const rev = (idx?.items ?? []).filter((i) => i.id.startsWith('review-items.'));
	for (const i of rev.slice(0, 5)) {
		const e = (await rd.get(`/v1/exports/${i.id}`)).json();
		check(e?.licence === 'CC-BY-4.0' && e.content_class === 'user', `hosted exports: ${i.id} is CC BY 4.0, labelled user`);
		check(!strings(e).some((s) => /(^|_)(account|author_key|email|display_name)$/.test(s.key)), `hosted exports: ${i.id} has no account field`);
	}
	const feed = (await rd.get('/v1/feed?limit=100')).json();
	check(!JSON.stringify(feed).match(/INJ13-/), 'hosted feed: no review text in the change feed');
	const snap = await rd.get(`/v1/snapshots/bills/${bill}`);
	if (snap.status === 200) {
		const j = snap.json();
		check(j.items.every((i) => i.suppressed ? i.fewer_than === j.threshold : i.count >= j.threshold), `hosted counts: every count of ${bill} is "fewer than N" or at least N (N=${j.threshold})`);
		const page = await app.get(`/bills/${bill}/brief`);
		check(page.status === 200 && !markers.some((m) => page.text.includes(m)), 'hosted brief: the page renders from the batch with no seeded text', `${page.status}`);
	} else {
		ok(`hosted counts: no batch holds ${bill} yet (${snap.status}); run the batch check after testers write`);
	}
	const th = (rev.length ? (await rd.get(`/v1/bills/${bill}/v/${(await rd.get(`/v1/bills/${bill}`)).json().latest_version}/threads`)).json() : undefined)?.items?.[0];
	if (th) {
		const p = await app.get(`/threads/${th.id}`);
		const head = p.text.slice(0, p.text.indexOf('</head>'));
		check(p.status === 200 && !head.includes(th.root?.body ?? '\u0000') && /og:image/.test(head), 'hosted cards: a thread page has a card whose tags do not repeat the comment');
	}

	// ---- the rate limit through the edge, honouring Retry-After ----
	let limited;
	for (let i = 0; i < Number(process.env.HOSTED_BURST ?? 700) && !limited; i++) {
		const x = await wr.req('GET', '/v1/me', { retry429: false });
		if (x.status === 429) limited = x;
	}
	if (limited) {
		const ra = Number(limited.h('retry-after'));
		check(ra >= 1 && /problem\+json/.test(limited.h('content-type') ?? ''), 'hosted rate limit: a burst gets 429 (problem+json) with Retry-After', `${limited.h('retry-after')}`);
		await new Promise((res) => setTimeout(res, (ra + 1) * 1000));
		check((await wr.req('GET', '/v1/me', { retry429: false })).status === 200, 'hosted rate limit: after Retry-After the next call is answered');
	} else {
		bad('hosted rate limit: no 429 in the burst; per-reader limits at the edge are not in force (raise HOSTED_BURST or check the edge)');
	}

	// ---- a short review cycle as a real tester (optional) ----
	if (!process.env.SESSION_COOKIE) {
		ok('hosted cycle: skipped (no SESSION_COOKIE; sign in at the staging web origin and pass the tester\'s session cookie to run the cycle)');
		return;
	}
	const t = new Client(env.write);
	t.cookies[process.env.SESSION_COOKIE_NAME ?? '__session'] = process.env.SESSION_COOKIE;
	const me = (await t.get('/v1/me')).json();
	check(me?.signed_in === true && me.csrf_token, 'hosted cycle: the tester\'s session is valid');
	if (!me?.signed_in) return;
	t.csrf = me.csrf_token;
	const V = (await rd.get(`/v1/bills/${bill}`)).json().latest_version;
	const sec = (await rd.get(`/v1/bills/${bill}/v/${V}`)).json().sections[0];
	const line = sec.lines.find((l) => l.block_to === l.n);
	const anchor = { bill, code: V, section: sec.id, from: line.n, to: line.n };
	r = await t.write('POST', '/v1/threads', { anchor, body: `${TAG}: comment` });
	check(r.status === 201, 'hosted cycle: comment', `${r.status}`);
	const thread = r.json();
	r = await t.write('POST', '/v1/suggestions', { anchor, title: TAG, replacement: 'plain words', reason: TAG });
	check(r.status === 201, 'hosted cycle: suggest', `${r.status}`);
	const sg = r.json();
	r = await t.write('POST', `/v1/suggestions/${sg.id}/revisions`, { base_revision: 1, title: TAG, replacement: 'plainer words', reason: TAG });
	check(r.status === 201, 'hosted cycle: revise before support', `${r.status}`);
	for (const v of ['support', 'oppose']) {
		r = await t.write('PUT', `/v1/signals/bill_signal/${bill}`, { value: v });
		check(r.status === 200 && !/count|total/.test(r.text), `hosted cycle: bill signal ${v} (no count in the answer)`, `${r.status}`);
	}
	check((await t.write('DELETE', `/v1/signals/bill_signal/${bill}`)).status === 204, 'hosted cycle: withdraw the bill signal');
	check((await t.write('DELETE', `/v1/comments/${thread?.root?.id}`)).status === 204, 'hosted cycle: withdraw the comment');
	check((await t.write('DELETE', `/v1/suggestions/${sg?.id}`)).status === 204, 'hosted cycle: withdraw the suggested edit');
	r = await t.write('PUT', '/v1/me', { display_name: 'x' }, { origin: 'https://evil.example' });
	check(r.status === 403, 'hosted cycle: with a real session, another Origin is still refused');
}
