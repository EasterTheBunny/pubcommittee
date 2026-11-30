// M2-23 acceptance on a running stack (write-api, read-api, the web app, and a way to run the batcher):
// an Oppose with reasons and rider sections is one write; a Support or a withdrawal clears them; refusals say why;
// after a batch the snapshot of each reason and rider section matches the published counts and shares, and any
// count or share with either side below N reads "fewer than N" in the snapshot, the brief, and the brief page.
//
//   READ_API_URL WRITE_API_URL WRITE_API_PUBLIC_URL APP_URL WEB_ORIGIN   as for test/acceptance/M2-18
//   BATCH_CMD   a command that runs the batcher once and takes BATCH_THRESHOLD and --window from its environment
//               and arguments, for example `/src/.task/bin/job-batcher`; without it the batch checks are skipped
//   GATE_BILL   the bill (default us-119-hr-4313); it needs the sections s1 and s2 in its latest version
import { execFileSync } from 'node:child_process';
import { Client, WHO, check, env, finish, signIn } from '../M2-18/lib.mjs';

const bill = env.bill;
const sig = `/v1/signals/bill_signal/${bill}`;
const tags = (list) =>
	list
		.filter((x) => x.item.kind === 'oppose_reason' || x.item.kind === 'rider_tag')
		.map((x) => `${x.item.kind}:${x.item.id.slice(bill.length + 1)}`)
		.sort();
const mineOf = async (c) => (await c.get('/v1/me/signals')).json().items;

const who = {};
for (const [name, subject] of [
	['tester', WHO.tester],
	['steward', WHO.steward],
	['moderator', WHO.moderator]
]) {
	const { c, me } = await signIn(env.write, subject);
	if (!check(me?.signed_in, `sign in as the ${name}`)) process.exit(1);
	who[name] = c;
	await c.write('DELETE', sig);
}
const { tester, steward, moderator } = who;

// ---- one write, read back, cleared ----
const body = { value: 'oppose', reasons: ['too-complex', 'unrelated-riders'], rider_sections: ['s1', 's2'] };
let r = await tester.write('PUT', sig, body);
check(r.status === 200 && r.json().value === 'oppose' && Object.keys(r.json()).length === 2, 'an Oppose with two reasons and two sections is one write that carries no count', `${r.status} ${r.text}`);
let mine = await mineOf(tester);
check(
	JSON.stringify(tags(mine)) === JSON.stringify(['oppose_reason:too-complex', 'oppose_reason:unrelated-riders', 'rider_tag:s1', 'rider_tag:s2']) &&
		mine.some((x) => x.item.kind === 'bill_signal' && x.value === 'oppose'),
	'GET /v1/me/signals shows the Oppose, both reasons, and both sections',
	JSON.stringify(mine)
);
r = await tester.write('PUT', sig, { value: 'support' });
check(r.status === 200 && tags(await mineOf(tester)).length === 0, 'switching to Support clears the reasons and rider sections in the same write');
await tester.write('PUT', sig, body);
r = await tester.write('DELETE', sig);
check(r.status === 204 && (await mineOf(tester)).filter((x) => x.item.id.startsWith(bill)).length === 0, 'withdrawing the signal clears the Oppose, the reasons, and the rider sections');

// ---- refusals ----
const refused = async (name, b) => {
	const x = await tester.write('PUT', sig, b);
	check(x.status === 400 && typeof x.json()?.detail === 'string' && x.json().detail.length > 10, `refused with a message: ${name}`, `${x.status} ${x.text}`);
};
await refused('a reason on a Support', { value: 'support', reasons: ['too-complex'] });
await refused('a rider section on a Support', { value: 'support', reasons: ['unrelated-riders'], rider_sections: ['s1'] });
await refused('a rider section without the reason unrelated-riders', { value: 'oppose', reasons: ['too-complex'], rider_sections: ['s1'] });
await refused('a section that is not in the latest version', { value: 'oppose', reasons: ['unrelated-riders'], rider_sections: ['s99'] });
check(tags(await mineOf(tester)).length === 0, 'a refused write stores nothing');
r = await tester.write('PUT', `/v1/signals/rider_tag/${bill}:s1`, { value: 'support' });
check(r.status === 400, 'a rider tag has no route of its own any more', `${r.status}`);

// ---- a batch ----
if (!process.env.BATCH_CMD) {
	console.log('skip: BATCH_CMD is not set; the batch checks did not run');
	finish('M2-23');
	process.exit(0);
}
await tester.write('PUT', sig, body); // too-complex, unrelated-riders, s1, s2
r = await steward.write('PUT', sig, { value: 'oppose', reasons: ['too-complex'] });
check(r.status === 200, 'a second person opposes with one reason');
r = await moderator.write('PUT', sig, { value: 'support' });
check(r.status === 200, 'a third person supports (no reasons)');

const batch = (threshold, window) =>
	execFileSync(process.env.BATCH_CMD, window ? ['--window', window] : [], {
		env: { ...process.env, BATCH_THRESHOLD: String(threshold), BATCH_INTERVAL: '1h' },
		encoding: 'utf8'
	});
const rd = new Client(env.read);
const app = new Client(env.app);
const hour = 3600 * 1000;
// A batch is never written behind one already published, so a rerun on the same data starts after the latest.
const before = await rd.get(`/v1/snapshots/bills/${bill}`);
const latest = before.status === 200 ? Date.parse(before.json().batch) + hour : 0;
const first = new Date(Math.max(Math.ceil((Date.now() + 1000) / hour) * hour, latest));

// N = 1: everything is published, with the share of the published oppose count (two opposers).
batch(1, first.toISOString());
let snap = (await rd.get(`/v1/snapshots/bills/${bill}`)).json();
const item = (s, kind, id) => s.items.find((i) => i.item.kind === kind && i.item.id === `${bill}${id}`);
const oppose = item(snap, 'bill_signal', ':oppose');
check(oppose?.published === 2 && snap.threshold === 1, 'batch (N=1): the oppose count is 2', JSON.stringify(oppose));
const expectRows = [
	['oppose_reason', ':too-complex', 2, 10000],
	['oppose_reason', ':unrelated-riders', 1, 5000],
	['rider_tag', ':s1', 1, 5000],
	['rider_tag', ':s2', 1, 5000]
];
for (const [kind, id, n, bp] of expectRows) {
	const row = item(snap, kind, id);
	check(row && !row.suppressed && row.published === n && row.share_bp === bp, `snapshot: ${kind}${id} is ${n} at ${bp} basis points of the opposers`, JSON.stringify(row));
}
check(!item(snap, 'oppose_reason', ':disagree-with-policy'), 'snapshot: a reason nobody gave has no row');
let brief = (await rd.get(`/v1/briefs/${bill}`)).json();
const reasonOf = (b, tag) => b.oppose_reasons.find((x) => x.reason === tag)?.count;
check(
	brief.batch === snap.batch &&
		reasonOf(brief, 'too-complex')?.published === 2 &&
		reasonOf(brief, 'too-complex')?.share_bp === 10000 &&
		reasonOf(brief, 'unrelated-riders')?.share_bp === 5000 &&
		reasonOf(brief, 'disagree-with-policy')?.suppressed === true &&
		brief.rider_sections.find((s) => s.section_id === 's1')?.tags.share_bp === 5000,
	'brief: reason shares and rider sections equal the published snapshot rows (and the unused reason is "fewer than N")',
	JSON.stringify(brief.oppose_reasons)
);
let html = (await app.get(`/bills/${bill}/brief`)).text;
check(/Too complex:[\s\S]{0,200}\(100% of opposers\)/.test(html) && /Unrelated riders:[\s\S]{0,200}\(50% of opposers\)/.test(html), 'brief page: the reasons show their shares of the opposers without scripts');

// N = 2 in the next batch: one supporter is below N, so the whole bill signal group, and with it every share, reads "fewer than N".
batch(2, new Date(first.getTime() + hour).toISOString());
snap = (await rd.get(`/v1/snapshots/bills/${bill}`)).json();
const rows = snap.items.filter((i) => i.item.kind === 'oppose_reason' || i.item.kind === 'rider_tag');
check(
	snap.threshold === 2 && rows.length >= 4 && rows.every((i) => i.suppressed && i.fewer_than === 2 && i.published === undefined && i.share_bp === undefined),
	'batch (N=2): with the oppose side below N every reason and rider row is "fewer than 2", with no number and no share',
	JSON.stringify(rows)
);
brief = (await rd.get(`/v1/briefs/${bill}`)).json();
check(
	brief.oppose_reasons.every((x) => x.count.suppressed && x.count.fewer_than === 2 && x.count.published === undefined && x.count.share_bp === undefined) &&
		brief.rider_sections.every((s) => s.tags.suppressed && s.tags.share_bp === undefined),
	'brief: every reason and rider section reads "fewer than 2"'
);
html = (await app.get(`/bills/${bill}/brief`)).text;
check(!/of opposers/.test(html) && /fewer than 2/.test(html), 'brief page: no share is shown and the page says "fewer than 2"');

// ---- clean up: the three accounts leave no signal on the bill ----
for (const c of [tester, steward, moderator]) await c.write('DELETE', sig);
check(tags(await mineOf(tester)).length === 0 && tags(await mineOf(steward)).length === 0, 'clean up: withdrawn signals leave no tags');
finish('M2-23');
