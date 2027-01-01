// M2-18 phase `cleanup`: withdraws what the gate wrote (comments, suggested edits, signals, markup request)
// and removes its device subscriptions, so a stack that keeps its data is left with no active gate signal
// and no gate text. Items stay as `withdrawn` records with no words; moderation log entries stay (the log is
// append-only by design).
import { Client, WHO, check, env, signIn } from './lib.mjs';

export async function cleanup(state) {
	const ids = state.ids;
	if (!ids) {
		console.log('nothing to clean up: no gate state');
		return;
	}
	const read = new Client(env.read);
	const T = await signIn(env.write, WHO.tester);
	const S = await signIn(env.write, WHO.steward);
	const t = T.c, s = S.c;
	check(T.me?.signed_in && S.me?.signed_in, 'cleanup: tester and steward sign in');
	const gone = [];
	const del = async (c, path, what) => {
		const r = await c.write('DELETE', path);
		if (r.status !== 204 && r.status !== 404) check(false, `cleanup: ${what} withdrawn`, `${r.status}`);
		gone.push(what);
	};
	// The steward's support goes first: an author may withdraw a suggested edit only while every support on it is their own (M2-22).
	if (ids.sugA) await del(s, `/v1/signals/support/${ids.sugA}`, 'steward support');
	for (const x of ids.inj ?? []) {
		if (x.item === ids.removed) continue;
		if (x.kind === 'comment') await del(t, `/v1/comments/${x.comment}`, `comment ${x.id}`);
		else await del(t, `/v1/suggestions/${x.item}`, `suggestion ${x.id}`);
	}
	if (ids.threadRoot) await del(t, `/v1/comments/${ids.threadRoot}`, 'gate thread');
	if (ids.reply) await del(s, `/v1/comments/${ids.reply}`, 'steward reply');
	if (ids.stale?.root) await del(t, `/v1/comments/${ids.stale.root}`, 'comment on an older version');
	if (ids.other?.root) await del(t, `/v1/comments/${ids.other.root}`, 'comment on the second bill');
	for (const k of ['sugA', 'sugB']) if (ids[k]) await del(t, `/v1/suggestions/${ids[k]}`, k);
	await del(t, `/v1/signals/bill_signal/${env.bill}`, 'bill signal');
	await del(s, `/v1/signals/bill_signal/${env.bill}`, 'steward oppose with its reasons and rider section');
	if (ids.markup) await del(t, `/v1/markup-requests/${ids.markup}`, 'markup request');
	if (ids.push) await del(t, `/v1/me/push-subscriptions/${ids.push}`, 'tester device');
	if (ids.pushS) await del(s, `/v1/me/push-subscriptions/${ids.pushS}`, 'steward device');
	console.log(`cleanup: ${gone.length} things withdrawn`);

	// Anything else either account still holds (the browser specs support and then withdraw their own items,
	// which leaves the support in the person's list) is withdrawn; what they held before the gate stays.
	for (const [who, c] of [['tester', t], ['steward', s]]) {
		const base = new Set(state.baseline?.[who] ?? []);
		for (const x of (await c.get('/v1/me/signals')).json()?.items ?? []) {
			const key = `${x.item.kind}/${x.item.id}`;
			if (base.has(key)) continue;
			await c.write('DELETE', x.item.kind === 'markup_request' ? `/v1/markup-requests/${x.item.id}` : `/v1/signals/${x.item.kind}/${x.item.id}`);
		}
		const now = ((await c.get('/v1/me/signals')).json()?.items ?? []).map((x) => `${x.item.kind}/${x.item.id}`);
		check(now.length === base.size && now.every((k) => base.has(k)), `cleanup: the ${who} holds the signals it held before the gate and no others`, now.join(','));
	}
	if (ids.thread) {
		const th = (await read.get(`/v1/threads/${ids.thread}`)).json();
		check(th?.root?.state === 'withdrawn' && !th.root.body, 'cleanup: a withdrawn comment keeps its address, shows state withdrawn and no text');
	}
	if (ids.sugA) {
		const sg = (await read.get(`/v1/suggestions/${ids.sugA}`)).json();
		check(sg?.state === 'withdrawn' && !sg.replacement && !sg.title, 'cleanup: a withdrawn suggested edit keeps its address, shows state withdrawn and no text');
	}
	const left = [];
	for (const x of ids.inj ?? []) {
		if (x.item === ids.removed) continue;
		const doc = (await read.get(x.kind === 'comment' ? `/v1/threads/${x.item}` : `/v1/suggestions/${x.item}`)).json();
		if (JSON.stringify(doc).includes(x.marker)) left.push(x.id);
	}
	check(left.length === 0, 'cleanup: no seeded injection text is served any more', left.join(','));
}
