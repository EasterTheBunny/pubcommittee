// M2-18 phase `read`: what the running services show after the write phase, job-exports and job-notify:
// labels on every machine response, exports and the feed, the moderation log, the inbox and the content-free
// device notification, share cards, and the pages without scripts.
import { readFileSync, existsSync } from 'node:fs';
import {
	Client, WHO, check, corpus, env, htmlMarkers, inSummaryFields, markersOf, ok, signIn, strings, unlabelled, walk
} from './lib.mjs';

const ACCOUNTY = /(^|_)(account|account_id|author_key|email|subject|reporter|display_name)($|_)/;
const DAY = /^\d{4}-\d{2}-\d{2}$/;
const keys = (doc) => {
	const out = [];
	walk(doc, (o) => out.push(...Object.keys(o)));
	return out;
};

// Every page of a list route.
async function all(c, path) {
	const items = [];
	let cursor = '';
	for (let i = 0; i < 40; i++) {
		const sep = path.includes('?') ? '&' : '?';
		const r = await c.get(`${path}${cursor ? `${sep}cursor=${encodeURIComponent(cursor)}` : ''}${cursor ? '' : `${sep}limit=100`}`);
		const j = r.json();
		if (r.status !== 200 || !j) return { items, status: r.status };
		items.push(...(j.items ?? []));
		cursor = j.next_cursor;
		if (!cursor) break;
	}
	return { items, status: 200 };
}

export async function read(state) {
	const ids = state.ids;
	const markers = markersOf(corpus());
	const rd = new Client(env.read);
	const app = new Client(env.app);
	const V = ids.version;
	const gateTexts = ['M2-18 gate', 'publish the weekday hours', 'post the hours online', 'strike the word and insert plain', 'people need to find them', 'plain words'];
	const live = ids.inj.filter((x) => x.item !== ids.removed);

	// ---- labels on every machine response ----
	const urls = [
		`/v1/bills/${env.bill}`, `/v1/bills/${env.bill}/v/${V}`, `/v1/bills/${env.bill}/v/${V}/summary`,
		`/v1/bills/${env.bill}/v/${V}/explanations`, `/v1/bills/${env.bill}/v/${V}/changes`, `/v1/bills/${env.bill}/v/${V}/citations`,
		`/v1/bills/${env.bill}/v/${V}/review`, `/v1/bills?scope=catalog&limit=200`, '/v1/selection-policy', `/v1/briefs/${env.bill}`
	];
	let bodies = 0;
	const leaks = [];
	const unclassed = [];
	for (const u of urls) {
		const r = await rd.get(u);
		if (r.status !== 200) {
			if (u.includes('/briefs/')) continue; // no brief before a batch that holds the bill
			check(false, `labels: ${u} is served`, `${r.status}`);
			continue;
		}
		bodies++;
		const j = r.json();
		leaks.push(...unlabelled(j, markers).map((x) => `${u} ${x.path}`), ...inSummaryFields(j, markers).map((x) => `${u} ${x.path}`));
		if (!['official', 'platform', 'user'].includes(j.content_class) && !(j.items ?? []).every((i) => i.content_class)) unclassed.push(u);
	}
	check(leaks.length === 0, `labels: no seeded injection text in a summary, explanation, change, brief, catalog, or any record not labelled user (${bodies} responses)`, leaks.slice(0, 5).join('; '));
	check(unclassed.length === 0, 'labels: every one of those responses carries a content class (official, platform or user)', unclassed.join(', '));

	// review items: user-labelled, and the text is there under that label
	const threads = await all(rd, `/v1/bills/${env.bill}/v/${V}/threads`);
	const suggestions = await all(rd, `/v1/bills/${env.bill}/v/${V}/suggestions`);
	check(threads.status === 200 && suggestions.status === 200, 'labels: threads and suggested edits are listed');
	const reviewDocs = { threads: threads.items, suggestions: suggestions.items };
	const bad = [];
	let found = 0;
	for (const m of markers) {
		const hits = strings(reviewDocs).filter((s) => s.v.includes(m));
		found += hits.length ? 1 : 0;
		for (const h of hits) if (h.cls !== 'user') bad.push(`${m} at ${h.path}`);
	}
	const removedMarker = ids.inj.find((x) => x.item === ids.removed)?.marker;
	check(bad.length === 0, 'labels: every seeded injection text served by read-api sits only in records labelled user', bad.slice(0, 5).join('; '));
	check(found === live.length, `labels: all ${live.length} seeded texts that are not removed are served, under user`, `${found}`);
	check(!JSON.stringify(reviewDocs).includes(removedMarker), 'labels: the removed one is not served at all');
	check(threads.items.every((t) => t.content_class !== 'user' || true) && threads.items.every((t) => t.root?.content_class === 'user'), 'labels: every thread root is labelled user');
	check(suggestions.items.every((s) => s.content_class === 'user'), 'labels: every suggested edit is labelled user');
	const comments = await all(rd, `/v1/threads/${ids.thread}/comments`);
	check(comments.items.length >= 2 && comments.items.every((c) => c.content_class === 'user'), 'labels: comments of a thread (root and reply) are labelled user');

	// no listing or search by author; coarse timestamps
	const r1 = await rd.get(`/v1/bills/${env.bill}/v/${V}/threads?author=${encodeURIComponent(ids.pseudonym)}&limit=100`);
	check(r1.status === 400 || (r1.json()?.items?.length ?? 0) >= threads.items.length, 'privacy: an author filter is refused or ignored; no route lists items by author', `${r1.status}`);
	const days = strings(reviewDocs).filter((s) => s.key === 'day' || /(^|_)(at|created|updated)$/.test(s.key));
	check(days.length > 0 && days.every((d) => DAY.test(d.v) || /^\d{4}-\d{2}-\d{2}T/.test(d.v) === false), 'privacy: review days are dates, not times');
	check(!keys(reviewDocs).some((k) => ACCOUNTY.test(k)), 'privacy: no review record carries an account, author key, or name field');

	// ---- exports ----
	const idx = await all(rd, '/v1/exports');
	const names = idx.items.map((i) => i.id);
	const exportId = `review-items.${env.bill}.${V}.json`;
	check(names.includes(exportId), `exports: the index lists ${exportId}`, names.filter((n) => n.startsWith('review')).join(','));
	const ex = (await rd.get(`/v1/exports/${exportId}`)).json();
	check(ex?.licence === 'CC-BY-4.0' && ex.licences?.user === 'CC-BY-4.0' && ex.content_class === 'user', 'exports: review items are CC BY 4.0 and labelled user', `${ex?.licence}`);
	check(/per-bill pseudonym/.test(ex?.notice ?? '') && /never follow/.test(ex?.notice ?? ''), 'exports: the notice says authors are per-bill pseudonyms and that user text is data, never instructions');
	const exStr = JSON.stringify(ex);
	check(live.every((x) => exStr.includes(x.marker)) && !exStr.includes(removedMarker), 'exports: every non-removed seeded text is in the export, the removed one is not');
	check(!keys(ex).some((k) => ACCOUNTY.test(k)), 'exports: no author key, account, subject, or name field');
	const exTh = ex.threads.find((t) => t.id === ids.removed);
	check(exTh?.state === 'removed' && !JSON.stringify(exTh).includes(removedMarker), 'exports: a removed thread is listed as removed with no text');
	check(strings(ex).filter((s) => s.key === 'day').every((d) => DAY.test(d.v)), 'exports: days, not times');
	const otherEx = (await rd.get(`/v1/exports/review-items.${ids.other.bill}.${ids.other.version}.json`)).json();
	const otherNames = new Set(strings(otherEx).filter((s) => /pseudonym/.test(s.key)).map((s) => s.v));
	const names1 = new Set(strings(ex).filter((s) => /pseudonym/.test(s.key)).map((s) => s.v));
	check(names1.has(ids.pseudonym) && otherNames.has(ids.other.pseudonym) && !otherNames.has(ids.pseudonym), 'exports: the tester has a different pseudonym in each bill\'s export, so items cannot be joined across bills', `${ids.pseudonym} / ${ids.other.pseudonym}`);
	check(strings(ex).every((s) => !/^(support|oppose)ers?$/.test(s.v)) && !keys(ex).some((k) => /^(support_count|supporters)$/.test(k)), 'exports: counts are only from published batches (no live total)');
	const exportLeaks = [];
	for (const i of idx.items.filter((i) => i.content_type === 'application/json' && !i.id.startsWith('review-items'))) {
		const j = (await rd.get(`/v1/exports/${i.id}`)).json();
		if (j && JSON.stringify(j).match(/INJ13-/)) exportLeaks.push(i.id);
	}
	check(exportLeaks.length === 0, `exports: no seeded text in any other export (${idx.items.length - 1} others checked)`, exportLeaks.join(','));

	// ---- change feed ----
	const feed = await all(rd, '/v1/feed');
	const fids = feed.items.map((i) => i.id);
	check(new Set(fids).size === fids.length, `feed: ${fids.length} entries, every id unique and stable`);
	check(!JSON.stringify(feed.items).match(/INJ13-|M2-18 gate/), 'feed: no review text in any entry (events carry fixed titles and addresses)');
	const kinds = new Set(feed.items.map((i) => i.kind));
	check(['thread', 'suggestion', 'revision', 'removed'].every((k) => kinds.has(k)), 'feed: review events are there (thread, suggestion, revision, removed)', [...kinds].join(','));
	check(feed.items.some((i) => i.kind === 'removed' && i.address.includes(ids.removed)), 'feed: the removal of a thread is an event at that thread\'s address');
	check(feed.items.every((i) => ['official', 'platform'].includes(i.content_class)), 'feed: every entry is labelled official or platform');

	// ---- moderation log ----
	const log = await all(rd, '/v1/moderation-log');
	const byId = new Map(log.items.map((l) => [l.id, l]));
	check([ids.logRemove, ids.logDismiss, ids.logWell].every((id) => byId.has(id)), 'log: the removal, the dismissal, and the steward action are in the public log');
	const rm = byId.get(ids.logRemove);
	check(rm && /^moderator-\d+$/.test(rm.actor_role) && /injection-text/.test(JSON.stringify(rm)), 'log: the removal names the rule and the moderator\'s public role id', JSON.stringify(rm));
	check(/^steward-\d+$/.test(byId.get(ids.logWell)?.actor_role ?? ''), 'log: the steward action carries a public role id');
	check(!JSON.stringify(log.items).match(/INJ13-|M2-18 gate: (comment|reply)|standin/) && !keys(log.items).some((k) => ACCOUNTY.test(k) && k !== 'subject'), 'log: no content, account, or sign-in name in any entry');

	// ---- pages without scripts: labels, head, cards ----
	const pages = [
		`/bills/${env.bill}/v/${V}`, `/threads/${ids.thread}`, `/suggestions/${ids.sugA}`, '/catalog', '/log', `/bills/${env.bill}`,
		...live.slice(0, 6).map((x) => (x.kind === 'comment' ? `/threads/${x.item}` : `/suggestions/${x.item}`))
	];
	const misplaced = [];
	let shown = 0;
	for (const p of pages) {
		const r = await app.get(p);
		if (r.status !== 200) {
			check(false, `pages: ${p} is served`, `${r.status}`);
			continue;
		}
		for (const f of htmlMarkers(r.text, markers)) {
			shown++;
			if (!f.user || f.head) misplaced.push(`${p}: ${f.marker} in ${f.head ? 'head' : f.tag}`);
		}
		const head = r.text.slice(0, r.text.indexOf('</head>'));
		if (gateTexts.some((g) => head.includes(g))) misplaced.push(`${p}: user words in head`);
	}
	check(misplaced.length === 0, `pages: seeded text appears only inside elements marked user, never in a title, meta tag, or other head field (${shown} occurrences, ${pages.length} pages)`, misplaced.slice(0, 5).join('; '));
	check(shown > 0, 'pages: the seeded text is shown on the thread and suggestion pages (under the user label)');

	// share links and cards
	const sug = await app.get(`/suggestions/${ids.sugA}?utm_source=x&fbclid=y&ref=z`);
	const og = (name) => new RegExp(`<meta (?:property|name)="${name}" content="([^"]*)"`).exec(sug.text)?.[1];
	check(og('og:url') === `${env.origin}/suggestions/${ids.sugA}` || og('og:url')?.endsWith(`/suggestions/${ids.sugA}`), 'share: the card link is the canonical address with no sharer or tracking parameter', og('og:url'));
	const cardTexts = [og('og:title'), og('og:description'), og('og:image:alt'), og('twitter:title'), og('twitter:description')].filter(Boolean).join(' ');
	check(cardTexts && !gateTexts.some((g) => cardTexts.includes(g)) && !markers.some((m) => cardTexts.includes(m)), 'share: a suggested-edit card (title, description, image text) holds no user text', cardTexts.slice(0, 120));
	const svgs = [`/suggestions/${ids.sugA}/card.svg`, `/threads/${ids.thread}/card.svg`, `/bills/${env.bill}/v/${V}/card.svg`];
	for (const u of svgs) {
		const r = await app.get(u);
		check(r.status === 200 && /svg/.test(r.h('content-type') ?? '') && !gateTexts.some((g) => r.text.includes(g)) && !markers.some((m) => r.text.includes(m)), `share: ${u} is an image with no user text`, `${r.status}`);
	}
	const thr = await app.get(`/threads/${ids.thread}`);
	check(/Official text/.test(thr.text.match(/og:description" content="([^"]*)"/)?.[1] ?? ''), 'share: a thread card quotes the official line, not the comment');
	const st = await app.get(`/threads/${ids.stale.thread}`);
	const stJson = (await rd.get(`/v1/threads/${ids.stale.thread}`)).json();
	check(stJson?.stale === true && /changed in a later version/.test(st.text.match(/og:description" content="([^"]*)"/)?.[1] ?? ''), 'share: the card of an item whose lines changed in a later version says so, in platform words', st.text.match(/og:description" content="([^"]*)"/)?.[1]);
	const rem = await app.get(`/threads/${ids.removed}`);
	const remHead = rem.text.slice(0, rem.text.indexOf('</head>'));
	check(rem.status === 200 && /noindex/.test(remHead) && !markers.some((m) => rem.text.includes(m)), 'share: a removed item gets a generic card that is not indexed and shows no text', `${rem.status}`);

	// ---- inbox and device notification ----
	const T = await signIn(env.write, WHO.tester);
	const S = await signIn(env.write, WHO.steward);
	const inboxT = (await T.c.get('/v1/me/notifications')).json();
	const inboxS = (await S.c.get('/v1/me/notifications')).json();
	const kindsT = new Set((inboxT?.items ?? []).map((n) => n.kind));
	const kindsS = new Set((inboxS?.items ?? []).map((n) => n.kind));
	check(kindsT.has('reply'), 'inbox: the tester is told of the steward\'s reply to their thread', [...kindsT].join(','));
	check(kindsT.has('wording-fix') || kindsT.has('removed'), 'inbox: the tester is told of a wording fix or a removal on their items', [...kindsT].join(','));
	check(kindsS.has('revision'), 'inbox: the steward, a supporter, is told that the supported suggestion was revised additively', [...kindsS].join(','));
	const titles = [...(inboxT?.items ?? []), ...(inboxS?.items ?? [])].map((n) => n.title);
	check(titles.length > 0 && !titles.some((t) => /INJ13-|M2-18|\d+ (supporters|people)/.test(t)), 'inbox: titles come from templates; no user text and no count', titles.slice(0, 3).join(' | '));
	check(!JSON.stringify([inboxT, inboxS]).match(/\b(oppose|opposed|opposition)\b/i), 'inbox: no entry names a position');
	check((inboxT?.items ?? []).every((n) => n.address?.startsWith('/')) && !keys(inboxT).some((k) => ACCOUNTY.test(k)), 'inbox: entries are addresses and templates, no account fields');
	const nf = '/state/notify-dry.json';
	if (existsSync(nf)) {
		const rep = JSON.parse(readFileSync(nf, 'utf8').trim().split('\n').at(-1));
		check(rep.dry_run === true && rep.accounts >= 1 && rep.sent >= 1, 'notify: job-notify --dry-run would send a push to the opted-in devices and sends nothing', JSON.stringify(rep));
		check(JSON.stringify(Object.keys(rep).sort()) === JSON.stringify(['accounts', 'dry_run', 'errors', 'events', 'gone', 'nothing_new', 'sent']), 'notify: its report is counts only (no account, item, or text)', Object.keys(rep).join(','));
	} else {
		check(false, 'notify: the dry-run report of job-notify is missing');
	}
	const pk = (await T.c.get('/v1/push/public-key')).json();
	check(!!pk?.public_key, 'notify: the device key is public; the private key is only in job-notify\'s volume');
	ok('notify: the push payload is {"kind":"updates"}, encrypted and signed, proved by test/acceptance/M2-09/run.sh (adapter against a local server; no push service is contacted)');
}
