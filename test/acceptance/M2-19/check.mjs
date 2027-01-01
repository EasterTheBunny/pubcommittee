// M2-19 acceptance, HTTP part: the operator's walkthrough fixes, against the running stack.
//   - the steward and the moderator sign in with either stand-in option (Google or Facebook);
//   - a suggested edit covers at most 3 lines (exactly the lines chosen, M2-24) unless the writer is a steward;
//   - a suggested edit has its own comment thread (id ts-<suggestion id>), open to another invited account,
//     served by read-api and left out of the version's line comments;
//   - the ownership call answers only for the caller, never caches, and says nothing about other people's items;
//   - the stand-in accounts see the charter rule ids as the only rules the moderation forms offer.
// Writes only as the seeded accounts and withdraws everything it wrote. Uses the helpers of the M2-18 gate.
import { Client, WHO, check, env, finish } from '../M2-18/lib.mjs';
import { readFileSync } from 'node:fs';

const TAG = 'M2-19 check';

// The stand-in sign-in on one provider option: start, pick the principal, follow the callback.
async function signInOn(provider, subject) {
	const c = new Client(env.write, env.writePublic);
	const start = await c.get(`/auth/${provider}/start`);
	if (start.status !== 302) return { c, me: undefined, status: start.status };
	const authz = new URL(start.h('location'));
	authz.pathname = authz.pathname.replace(/\/authorize$/, '/pick');
	authz.searchParams.set('principal', subject);
	const pick = await c.get(authz.toString());
	if (pick.status !== 302) return { c, me: undefined, status: pick.status };
	const cb = await c.get(pick.h('location'));
	if (cb.status !== 302) return { c, me: undefined, status: cb.status };
	const me = (await c.get('/v1/me')).json();
	c.csrf = me?.csrf_token ?? '';
	return { c, me, status: cb.status };
}

async function sections() {
	const v = (await new Client(env.read).get(`/v1/bills/${env.bill}/v/${env.version}`)).json();
	return v.sections;
}

// A line with nothing nested under it, and a line whose block is longer than three lines.
function pick(secs) {
	let leaf, block;
	for (const s of secs) {
		for (const l of s.lines) {
			if (!leaf && l.block_to === l.n) leaf = { section: s.id, n: l.n };
			if (!block && l.block_to - l.n + 1 > (Number(process.env.GATE_SUGGESTION_MAX_LINES ?? 3) || 3)) block = { section: s.id, n: l.n, to: l.block_to };
		}
	}
	return { leaf, block };
}

const anchor = (where, from, to) => ({ bill: env.bill, code: env.version, section: where.section, from, to });

async function run() {
	const read = new Client(env.read);
	const ids = [];
	const cleanup = [];

	// ---- both stand-in options sign in every seeded role ----
	const roles = { [WHO.steward]: 'steward', [WHO.moderator]: 'moderator' };
	for (const provider of ['google', 'facebook']) {
		for (const [subject, role] of Object.entries(roles)) {
			const s = await signInOn(provider, subject);
			check(s.status === 302 && s.me?.roles?.includes(role), `sign-in: the ${role} signs in with ${provider}`, `status ${s.status} ${JSON.stringify(s.me?.roles)}`);
		}
		const t = await signInOn(provider, WHO.tester);
		check(t.status === 302 && t.me?.signed_in, `sign-in: the tester signs in with ${provider}`, `status ${t.status}`);
		const o = await signInOn(provider, WHO.outsider);
		check(o.status === 403, `sign-in: an account that is not invited is refused on ${provider}`, `status ${o.status}`);
	}

	const T = (await signInOn('facebook', WHO.tester)).c;
	const S = (await signInOn('facebook', WHO.steward)).c;
	const { leaf, block } = pick(await sections());
	if (!leaf || !block) {
		check(false, 'the bill has a one-line leaf and a block longer than 3 lines to test with', JSON.stringify({ leaf, block }));
		return;
	}
	const text = { title: `${TAG}`, replacement: 'publish the weekday hours online', reason: TAG };

	// ---- the line limit (SUGGESTION_MAX_LINES, provisional default 3; GATE_SUGGESTION_MAX_LINES says what the stack runs) ----
	const limit = Number(process.env.GATE_SUGGESTION_MAX_LINES ?? 3);
	const meT = (await T.get('/v1/me')).json();
	const meOut = (await new Client(env.write).get('/v1/me')).json();
	check(meT?.suggestion_max_lines === limit && meOut?.suggestion_max_lines === limit, `limit: GET /v1/me publishes the setting (${limit}), signed in and out, for the app to use`, `${meT?.suggestion_max_lines} ${meOut?.suggestion_max_lines}`);
	const over = block.n + limit; // limit + 1 lines, counted exactly
	let r = await T.write('POST', '/v1/suggestions', { anchor: anchor(block, block.n, over), ...text });
	check(r.status === 400 && new RegExp(`at most ${limit} lines`).test(r.json()?.detail ?? ''), `limit: a tester cannot suggest an edit over ${limit} lines; the message says why`, `${r.status} ${r.text.slice(0, 120)}`);
	r = await T.write('POST', '/v1/suggestions', { anchor: anchor(block, block.n, block.to), ...text });
	check(r.status === 400, 'limit: nor by naming the whole range', `${r.status}`);
	r = await S.write('POST', '/v1/suggestions', { anchor: anchor(block, block.n, over), ...text });
	const long = r.json();
	check(r.status === 201 && long?.anchor?.to === over, 'limit: a steward has no limit, and the lines are those chosen', `${r.status}`);
	if (long?.id) cleanup.push(() => S.write('DELETE', `/v1/suggestions/${long.id}`));
	r = await T.write('POST', '/v1/suggestions', { anchor: anchor(leaf, leaf.n, leaf.n), ...text });
	const sug = r.json();
	check(r.status === 201 && sug?.id, 'limit: a one-line suggested edit is accepted', `${r.status}`);
	if (!sug?.id) return;
	ids.push(sug.id);
	cleanup.push(() => T.write('DELETE', `/v1/suggestions/${sug.id}`));

	// ---- the suggested edit's own comment thread ----
	r = await S.write('POST', `/v1/suggestions/${sug.id}/comments`, { body: `${TAG}: a comment on the suggestion` });
	const c1 = r.json();
	check(r.status === 201 && c1?.thread_id === `ts-${sug.id}`, 'thread: another invited account comments on the suggested edit; it is in the thread ts-<id>', `${r.status} ${r.text.slice(0, 100)}`);
	if (c1?.id) cleanup.push(() => S.write('DELETE', `/v1/comments/${c1.id}`));
	r = await T.write('POST', `/v1/suggestions/${sug.id}/comments`, { body: `${TAG}: the author replies` });
	const c2 = r.json();
	check(r.status === 201 && c2?.thread_id === `ts-${sug.id}`, 'thread: the author comments in the same thread', `${r.status}`);
	if (c2?.id) cleanup.push(() => T.write('DELETE', `/v1/comments/${c2.id}`));
	const th = (await read.get(`/v1/threads/ts-${sug.id}`)).json();
	check(th?.suggestion_id === sug.id, 'thread: read-api serves it with the suggestion id', JSON.stringify(th?.suggestion_id));
	const cs = (await read.get(`/v1/threads/ts-${sug.id}/comments`)).json();
	check((cs?.items ?? []).length === 2, 'thread: both comments are listed', `${cs?.items?.length}`);
	const lines = (await read.get(`/v1/bills/${env.bill}/v/${env.version}/threads`)).json();
	check(!(lines?.items ?? []).some((x) => x.id === `ts-${sug.id}` || x.suggestion_id), 'thread: it is not among the line comments of the version');
	r = await S.write('POST', '/v1/suggestions/nosuch/comments', { body: 'x' });
	check(r.status === 404, 'thread: a suggested edit that does not exist takes no comment', `${r.status}`);

	// ---- the ownership call ----
	const asked = { items: [{ kind: 'suggestion', id: sug.id }, { kind: 'comment', id: c1?.id ?? 'nosuch' }, { kind: 'comment', id: c2?.id ?? 'nosuch' }, { kind: 'thread', id: `ts-${sug.id}` }] };
	r = await T.write('POST', '/v1/me/owned', asked);
	const mine = (r.json()?.items ?? []).map((x) => `${x.kind}/${x.id}`).sort();
	check(r.status === 200 && JSON.stringify(mine) === JSON.stringify([`comment/${c2?.id}`, `suggestion/${sug.id}`].sort()), 'owned: the author is told which of the asked items are theirs (the suggestion and their comment, not the thread the other account began)', `${r.status} ${mine}`);
	check(/no-store/.test(r.h('cache-control') ?? ''), 'owned: the answer is never cached', r.h('cache-control') ?? '');
	r = await S.write('POST', '/v1/me/owned', { items: [{ kind: 'suggestion', id: sug.id }, { kind: 'comment', id: c2?.id ?? 'nosuch' }, { kind: 'comment', id: 'nosuch' }] });
	check(r.status === 200 && (r.json()?.items ?? []).length === 0, 'owned: another person is told nothing about items they did not write', `${r.status} ${r.text}`);
	r = await S.write('POST', '/v1/me/owned', asked);
	const theirs = (r.json()?.items ?? []).map((x) => `${x.kind}/${x.id}`).sort();
	check(r.status === 200 && JSON.stringify(theirs) === JSON.stringify([`comment/${c1?.id}`, `thread/ts-${sug.id}`].sort()), 'owned: the account that began the thread owns the thread and its comment, and nothing else asked', `${r.status} ${theirs}`);
	r = await T.write('POST', '/v1/me/owned', asked, { token: '' });
	check(r.status === 403, 'owned: it needs the anti-forgery token, like a write', `${r.status}`);
	r = await T.write('POST', '/v1/me/owned', asked, { origin: 'https://evil.example' });
	check(r.status === 403, 'owned: it needs the web origin', `${r.status}`);
	r = await new Client(env.write).req('POST', '/v1/me/owned', { headers: { Origin: env.origin, 'Content-Type': 'application/json' }, body: JSON.stringify(asked) });
	check(r.status === 401, 'owned: signed out, it answers 401', `${r.status}`);

	// ---- the charter's rule ids, as the form pages offer them ----
	const charter = readFileSync(new URL('../../../charter/CHARTER.md', import.meta.url), 'utf8');
	const rules = [...charter.matchAll(/^### `([a-z0-9-]+)` — /gm)].map((m) => m[1]);
	for (const op of ['flag', 'remove', 'suspend']) {
		const page = await T.get(`/forms/${op}?target=suggestion/${sug.id}`);
		const offered = [...page.text.matchAll(/<option value="([^"]*)"/g)].map((m) => m[1]);
		check(JSON.stringify(offered) === JSON.stringify(['', ...rules]), `rules: the ${op} form offers the charter rule ids, blank first`, offered.join(','));
	}

	for (const undo of cleanup.reverse()) await undo();
}

await run();
finish('M2-19 check');
