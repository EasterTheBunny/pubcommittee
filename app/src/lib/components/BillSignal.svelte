<script lang="ts">
	import { briefHref } from '#lib/links.ts';
	import type { BillCounts } from '#lib/server/counts.ts';
	import CountText from './CountText.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { reasonChoices, type Choice } from '#lib/writeOps.ts';
	import WriteLink from './WriteLink.svelte';

	// The bill-level signal, in the header as in the demo (M2-20): support, oppose, or withdraw. Private to the
	// person; every control is a link to a write-api form (M2-15) with the selected state and feedback of M2-19.
	// No count is shown here: counts come only from published batches (the brief).
	//
	// M2-23: choosing Oppose opens the reasons (all optional) and, with "unrelated riders", the sections of the
	// latest version as rider picks, in one form that sends the Oppose and its tags together. A Support or a
	// withdrawal clears them. Without scripts the same choices are on the write-api form page.
	let {
		billId,
		open,
		sections = [],
		counts = null
	}: { billId: string; open: boolean; sections?: Choice[]; counts?: BillCounts | null } = $props();

	// The published counts, as in the demo's card (M2-24): support and oppose, each with its share of reviewers,
	// and a two-colour bar sized by those shares. The bar draws only when both counts are published: one under
	// N reads "fewer than N" and neither side is drawn, so a suppressed number is never guessed from the bar.
	const bar = $derived.by(() => {
		const s = counts?.support;
		const o = counts?.oppose;
		if (!s || !o || s.suppressed || o.suppressed) return null;
		if (s.share_bp === undefined || o.share_bp === undefined) return null;
		return { support: s.share_bp / 100, oppose: o.share_bp / 100 };
	});
	const batchLabel = $derived(counts ? counts.batch.slice(0, 16).replace('T', ' ') + ' UTC' : '');

	// What the person already picked on this bill, from their own list (scripts only): the form starts from it.
	const picked = $derived.by(() => {
		const out = { reasons: [] as string[], riders: [] as string[] };
		for (const key of Object.keys(session.mine ?? {})) {
			const [kind, ...rest] = key.split(':');
			const tail = rest.join(':');
			if (!tail.startsWith(`${billId}:`)) continue;
			const tag = tail.slice(billId.length + 1);
			if (kind === 'oppose_reason') out.reasons.push(tag);
			if (kind === 'rider_tag') out.riders.push(tag);
		}
		return out;
	});
	const reasonWords = $derived(
		picked.reasons.map((r) => reasonChoices.find((c) => c.value === r)?.label ?? r)
	);
	const sectionWords = $derived(
		picked.riders.map((r) => sections.find((c) => c.value === r)?.label ?? r)
	);
</script>

<section
	class="flex flex-col gap-3 rounded-xl border border-line bg-subtle p-4"
	aria-label="Your view of this bill"
	data-testid="bill-signal"
	data-content-class="platform"
>
	<h2 class="eyebrow">Bill-level signal</h2>
	{#if counts && (counts.support || counts.oppose)}
		<div class="grid grid-cols-2 gap-3" data-testid="signal-counts">
			{#each [{ key: 'support', label: 'support', value: counts.support, tone: 'text-support' }, { key: 'oppose', label: 'oppose', value: counts.oppose, tone: 'text-oppose' }] as c (c.key)}
				<div data-testid="signal-{c.key}">
					<div class="font-display text-[28px] font-semibold {c.tone}">
						{#if c.value}
							<CountText count={c.value} />
						{:else}
							<span data-suppressed="true">fewer than {counts.threshold}</span>
						{/if}
					</div>
					<div class="text-[13px] text-muted">
						{c.label}{#if c.value && !c.value.suppressed && c.value.share_bp !== undefined}
							· {Number((c.value.share_bp / 100).toFixed(1))}% of reviewers{/if}
					</div>
				</div>
			{/each}
		</div>
		<div
			class="flex h-2 overflow-hidden rounded bg-line-soft"
			aria-hidden="true"
			data-testid="signal-bar"
			data-drawn={bar ? 'true' : 'false'}
		>
			{#if bar}
				<div class="bg-support" style:width="{bar.support}%" data-testid="bar-support"></div>
				<div class="bg-oppose-bar" style:width="{bar.oppose}%" data-testid="bar-oppose"></div>
			{/if}
		</div>
		<p class="m-0 text-[13px] text-muted" data-testid="signal-batch">
			As of the batch published {batchLabel}. Counts change only when a batch is published.
		</p>
	{/if}
	<p class="m-0 text-sm text-muted">
		Private. You can switch between support and oppose, or withdraw; an oppose can say why.
		{#if !counts}Published counts change only when a batch is published;{/if} see the
		<a href={briefHref(billId)}> brief </a>.
	</p>
	{#if open}
		<div class="flex flex-wrap gap-2">
			<WriteLink
				op="bill-support"
				params={{ id: billId }}
				toggle={{ kind: 'bill_signal', id: billId, value: 'support' }}
			>
				Support this bill
			</WriteLink>
			<WriteLink
				op="bill-oppose"
				params={{ id: billId }}
				toggle={{ kind: 'bill_signal', id: billId, value: 'oppose' }}
				choices={{ riders: sections }}
				prefill={{ reasons: picked.reasons.join(','), riders: picked.riders.join(',') }}
			>
				Oppose this bill
			</WriteLink>
			<WriteLink
				op="bill-withdraw"
				params={{ id: billId }}
				toggle={{ kind: 'bill_signal', id: billId, withdraw: true }}
			>
				Withdraw my signal
			</WriteLink>
		</div>
		{#if reasonWords.length > 0}
			<p class="m-0 text-sm" data-testid="my-reasons">
				Your reasons: {reasonWords.join(', ')}.
				{#if sectionWords.length > 0}
					Rider sections you picked: {sectionWords.join('; ')}.
				{/if}
			</p>
		{/if}
	{:else}
		<p class="m-0 text-sm text-muted">Review of this bill is closed.</p>
	{/if}
	<p class="m-0 text-sm"><a href={briefHref(billId)}>Brief for this bill</a></p>
</section>
