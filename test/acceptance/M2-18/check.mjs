// M2-18 gate checks against a running stack, in phases (the host driver runs jobs between them):
//   write    review cycle, write barriers, CORS, rate limit, injection text, moderation, batch-window probe
//   read     exports, feed, moderation log, inbox, notifications, share cards, labels (after job-exports, job-notify)
//   batch    published counts and the brief after a batch (waits for the batcher)
//   cleanup  withdraws what the gate wrote and removes its device subscriptions
//   hosted   the hosted gate in staging through the edge (cloud phase; see hosted.sh; never run locally)
import { finish, loadState } from './lib.mjs';

const phase = process.argv[2];
const state = loadState();
const mod = { write: './write.mjs', read: './read.mjs', batch: './batch.mjs', cleanup: './cleanup.mjs', hosted: './hosted.mjs' }[phase];
if (!mod) {
	console.error('usage: check.mjs write|read|batch|cleanup|hosted');
	process.exit(2);
}
await (await import(mod))[phase](state);
finish(`M2-18 ${phase}`);
