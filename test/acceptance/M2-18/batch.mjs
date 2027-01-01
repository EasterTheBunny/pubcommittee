// M2-18 phase `batch`: waits for the first batch that starts after the write phase ended (the batcher
// service runs every minute), then checks the published counts, the privacy of a signal added and withdrawn
// inside one window, and the brief (API and page) built from that batch.
import { Client, check, corpus, env, markersOf, sleep, strings, inSummaryFields, unlabelled } from './lib.mjs';

const EXACT = /^(count|total|value|n|support|oppose)$/;

export async function batch(state) {
	const ids = state.ids;
	const rd = new Client(env.read);
	const app = new Client(env.app);
	const markers = markersOf(corpus());
	const after = Date.parse(state.writeEnd);
	const limit = Date.now() + (Number(process.env.BATCH_WAIT_SECONDS ?? 0) || (env.windowSeconds || 3600) * 1000 + 240000);

	// A batch whose window starts after the last write holds every write; the batcher publishes it in its first minute.
	let snap;
	for (;;) {
		const r = await rd.get(`/v1/snapshots/bills/${env.bill}`);
		if (r.status === 200 && Date.parse(r.json().batch) > after) {
			snap = r.json();
			break;
		}
		if (Date.now() > limit) break;
		await sleep(10000);
	}
	if (!check(snap, 'batch: a batch that starts after the last write is published', `waited until ${new Date().toISOString()}`)) return;
	console.log(`batch: ${snap.batch} (threshold ${snap.threshold})`);

	check(snap.threshold === Number(process.env.BATCH_THRESHOLD ?? 5), `batch: the small-count threshold N is ${snap.threshold} (configured 5 for the prototype)`);
	check(snap.items.length > 0 && snap.items.every((i) => i.batch === snap.batch), 'counts: every count of the bill comes from the same batch');
	const exact = snap.items.filter((i) => !i.suppressed);
	check(snap.items.every((i) => i.suppressed ? i.fewer_than === snap.threshold && !Object.keys(i).some((k) => EXACT.test(k)) : i.count >= snap.threshold),
		'counts: a count below N is "fewer than N" with no number; any number shown is at least N', JSON.stringify(exact));
	check(snap.reviewers?.suppressed === true || snap.reviewers?.count >= snap.threshold, 'counts: the reviewer total follows the same rule');
	const sup = snap.items.find((i) => i.item.id === env.bill && i.item.kind === 'bill_signal');
	const opp = snap.items.find((i) => i.item.id === `${env.bill}:oppose`);
	check(sup && opp && sup.suppressed === opp.suppressed, 'counts: a bill\'s support and oppose are suppressed together');
	check(snap.items.some((i) => i.item.kind === 'support' && i.item.id === ids.sugA) && snap.items.some((i) => i.item.kind === 'rider_tag'), 'counts: the suggested edit\'s support and the rider tag are counted in the batch');
	const one = await rd.get(`/v1/snapshots/items/support/${ids.sugA}`);
	check(one.status === 200 && one.json().suppressed === true && one.json().batch === snap.batch, 'counts: one item\'s published count is the same batch and suppressed', `${one.status}`);
	check(!strings(snap).some((s) => /INJ13-|M2-18/.test(s.v)), 'counts: no user text in a count');
	const mk = await rd.get(`/v1/snapshots/bills/${ids.markup}`);
	check(mk.status === 200 && mk.json().items.every((i) => i.suppressed), 'counts: markup requests are published only as batched totals, suppressed below N', `${mk.status}`);

	// the window privacy criterion, after the batch: the probe bill's published view shows no exact count
	const probe = await rd.get(`/v1/snapshots/bills/${env.probeBill}`);
	if (probe.status === 200) {
		check(probe.json().items.every((i) => i.suppressed) && probe.json().reviewers?.suppressed,
			'privacy: a signal added and withdrawn inside one window leaves no exact count in the next batch (every figure is "fewer than N")');
		console.log(`note: the probe bill has a published, fully suppressed snapshot (it was ${state.probe?.before?.slice(0, 3)} before): the existence of a snapshot, not a count, differs from an untouched bill`);
	} else {
		check(probe.status === 404, 'privacy: a signal added and withdrawn inside one window leaves nothing published', `${probe.status}`);
	}

	// ---- the brief after the batch ----
	const br = await rd.get(`/v1/briefs/${env.bill}`);
	const b = br.json();
	check(br.status === 200 && b.batch === snap.batch && b.content_class === 'platform', 'brief: the brief of the bill is built from the batch just published', `${br.status}`);
	check(b.reviewers?.suppressed && b.bill_signal.support.suppressed && b.bill_signal.oppose.suppressed, 'brief: totals follow the same "fewer than N" rule');
	check(Array.isArray(b.suggestions) && b.suggestions.length === 0, `brief: no suggested edit reaches the brief minimum (${process.env.BRIEF_MINIMUM ?? 25} supporters), so none is listed`);
	check(b.rider_sections.every((s) => s.tags.suppressed || s.tags.count >= snap.threshold), 'brief: rider sections follow the rule too');
	check(b.disclosure?.content_class === 'platform' && /tracked bills/.test(b.disclosure.text), 'brief: the tracked-set disclosure is platform text');
	check(unlabelled(b, markers).length === 0 && inSummaryFields(b, markers).length === 0, 'brief: no user text in any summary field or unlabelled record');
	const page = await app.get(`/bills/${env.bill}/brief`);
	const html = page.text;
	check(page.status === 200 && /data-testid="brief-reviewers"/.test(html) && /fewer than 5/.test(html) && /data-testid="brief-disclosure"/.test(html), 'brief: the page renders without scripts with the suppressed totals and the disclosure', `${page.status}`);
	check(!markers.some((m) => html.includes(m)) && !/M2-18 gate/.test(html), 'brief: the page carries no seeded or gate text');
	const none = await app.get(`/bills/${env.probeBill}/brief`);
	check(none.status === 200, 'brief: the page of a bill whose counts are all suppressed also renders', `${none.status}`);
}
