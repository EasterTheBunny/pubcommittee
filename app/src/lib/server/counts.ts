// The published counts of a bill's header card, from the latest batch (`/v1/snapshots/bills/{bill}`, M2-24).
// Counts come only from published batches: nothing here moves on a person's own click, and a count below the
// small-count threshold N stays "fewer than N" (design/03 Count display).
import { readApi } from '#lib/server/api.ts';
import type { CountValue } from '#lib/types.ts';

type Fetch = typeof fetch;

export interface BillCounts {
	/** Id of the batch every count here comes from: the start of its interval, UTC. */
	batch: string;
	threshold: number;
	reviewers: CountValue | null;
	support: CountValue | null;
	oppose: CountValue | null;
	/** The count of unrelated-rider tags of each section (by section id), from the Opposers' picks. */
	riders: Record<string, CountValue>;
}

interface Item extends CountValue {
	item: { kind: string; id: string };
}

const OPPOSE = ':oppose';

/** Splits the items of a batch into the bill's support, oppose, and rider counts; null when none were published. */
export function billCountsOf(
	billId: string,
	snap: { batch: string; threshold: number; reviewers?: CountValue; items?: Item[] }
): BillCounts {
	const out: BillCounts = {
		batch: snap.batch,
		threshold: snap.threshold,
		reviewers: snap.reviewers ?? null,
		support: null,
		oppose: null,
		riders: {}
	};
	for (const it of snap.items ?? []) {
		if (it.item.kind === 'bill_signal' && it.item.id === billId) out.support = it;
		else if (it.item.kind === 'bill_signal' && it.item.id === billId + OPPOSE) out.oppose = it;
		else if (it.item.kind === 'rider_tag' && it.item.id.startsWith(billId + ':')) {
			out.riders[it.item.id.slice(billId.length + 1)] = it;
		}
	}
	return out;
}

/** The latest batch's counts for a bill; null before any batch or when read-api cannot be reached. */
export async function loadBillCounts(f: Fetch, billId: string): Promise<BillCounts | null> {
	const r = await readApi.getBillSnapshot(f, billId);
	if (!r.ok) return null;
	return billCountsOf(billId, r.data as unknown as Parameters<typeof billCountsOf>[1]);
}
