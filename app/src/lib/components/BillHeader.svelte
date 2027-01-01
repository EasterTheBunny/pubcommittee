<script lang="ts">
	import { goto } from '$app/navigation';
	import type { Card } from '#lib/cards.ts';
	import { billHref, catalogHref } from '#lib/links.ts';
	import type { BillPageData } from '#lib/server/bill.ts';
	import BillSignal from './BillSignal.svelte';
	import ShareBox from './ShareBox.svelte';
	import StatementsPanel from './StatementsPanel.svelte';

	// The header card, as in the demo (M2-20): the facts line, the title, a short summary with "See more", the
	// reasons it is in review, the version drop-down with "What changed" and "Share" beside it, and the
	// bill-level signal. Complete without scripts: the version choice is a GET form whose "Go" button (in <noscript>) shows only without scripts, the
	// clamp and the panels are <details>.
	let { data, card }: { data: Extract<BillPageData, { kind: 'tracked' }>; card: Card } = $props();

	const bill = $derived(data.bill);
	const version = $derived(data.version);
	const date = (s: string) => s.slice(0, 10);
	// The date of the version on the page: with the status, not in the drop-down, so the choices stay short (M2-22).
	const shownDate = $derived.by(() => {
		const at = bill.versions.find((v) => v.code === version.code)?.published_at;
		return at ? date(at) : '';
	});
	const reasons = $derived(
		bill.tracked_reasons?.length ? bill.tracked_reasons : data.entry?.reasons
	);
	const reference = $derived(
		`${bill.chamber ? bill.chamber[0].toUpperCase() + bill.chamber.slice(1) + ' ' : ''}${bill.ref.type.toUpperCase()} ${bill.ref.number}`
	);
	const topics = $derived(data.entry?.subjects ?? []);
	const summary = $derived(data.summary.ok ? data.summary.data : null);
	// A summary longer than about the demo's one paragraph is clamped, with "See more".
	const summaryLong = $derived(
		summary
			? summary.headline.length + summary.statements.reduce((n, s) => n + s.text.length, 0) > 260
			: false
	);
	const changes = $derived(data.changes?.ok ? data.changes.data : null);
</script>

<section
	aria-label="Bill header"
	class="flex flex-wrap items-start gap-x-8 gap-y-5 card p-5 sm:p-6"
>
	<div class="flex min-w-0 flex-[999_1_520px] flex-col gap-2.5">
		<p class="m-0 flex flex-wrap gap-x-2 text-[13px] text-muted" data-testid="bill-facts">
			<span class="font-semibold text-ink">{reference}</span>
			<span aria-hidden="true">·</span>
			<span>Sponsor: {bill.sponsor}</span>
			<span aria-hidden="true">·</span>
			<span>Status: {bill.status}</span>
			<span aria-hidden="true">·</span>
			<span>Review {bill.review_state}</span>
			{#if shownDate}
				<span aria-hidden="true">·</span>
				<span data-testid="version-date">Version dated {shownDate}</span>
			{/if}
		</p>
		{#if topics.length}
			<ul
				class="m-0 flex list-none flex-wrap gap-2 p-0"
				aria-label="Topics"
				data-testid="bill-topics"
			>
				{#each topics as t (t)}
					<li class="chip bg-line-soft text-ink-2">{t}</li>
				{/each}
			</ul>
		{/if}
		<h1
			class="m-0 font-display text-2xl leading-tight font-semibold sm:text-[32px]"
			data-content-class="official"
		>
			{bill.title}
		</h1>

		{#if summary}
			<div class="clamp" data-long={summaryLong} data-testid="bill-summary">
				<div class={summaryLong ? 'clamp-body' : ''} style="--clamp-h: 6.5rem">
					<StatementsPanel title="Bill summary" doc={summary} emptyText="" flat />
				</div>
				{#if summaryLong}
					<details class="clamp-more" data-testid="summary-more">
						<summary><span class="more">See more</span><span class="less">See less</span></summary>
					</details>
				{/if}
			</div>
		{:else}
			<p class="m-0 text-sm text-muted" data-testid="bill-summary">
				No summary is published for this version yet.
			</p>
		{/if}

		{#if reasons?.length}
			<p
				class="m-0 text-sm text-muted"
				data-content-class="platform"
				data-testid="in-review-because"
			>
				In review because: {reasons.join(' · ')}
				{#if data.entry}
					· <a href={catalogHref() + '#' + bill.id}>catalog entry</a>
				{/if}
			</p>
		{/if}
		{#if bill.official_links.length}
			<ul class="m-0 flex list-none flex-wrap gap-x-4 p-0 text-sm">
				{#each bill.official_links as link (link.url)}
					<li><a href={link.url} rel="noopener noreferrer">{link.label}</a></li>
				{/each}
			</ul>
		{/if}

		<div class="mt-1.5 flex flex-wrap items-center gap-2.5" data-testid="version-row">
			<form method="GET" action={billHref(bill.id)} class="flex flex-wrap items-center gap-2">
				<label class="flex max-w-full min-w-0 flex-wrap items-center gap-2 text-sm text-muted">
					Version
					<select
						name="version"
						class="min-h-11 max-w-full min-w-0 field text-sm text-ink"
						onchange={(e) => goto(billHref(bill.id, e.currentTarget.value))}
					>
						{#each [...bill.versions].reverse() as v (v.code)}
							<option value={v.code} selected={v.code === version.code}>
								{v.type} ({v.code}){v.code === version.address.latest_version ? ' · current' : ''}
							</option>
						{/each}
					</select>
				</label>
				<noscript><button type="submit" class="btn-secondary">Go</button></noscript>
			</form>
			{#if changes}
				<details class="pop" data-testid="what-changed">
					<summary class="btn-secondary btn">What changed</summary>
					<div
						class="mt-3 rounded-xl border border-support-line bg-support-soft p-4"
						data-testid="what-changed-panel"
					>
						<StatementsPanel
							title="What changed from the previous version"
							doc={changes}
							emptyText=""
							flat
						/>
					</div>
				</details>
			{/if}
			<ShareBox {card} />
		</div>
		{#each bill.versions.filter((v) => v.referrals?.length) as v (v.code)}
			{#each v.referrals ?? [] as r (r.code)}
				<p class="referral-note m-0 text-xs text-muted" data-referral={r.code}>
					{r.type} ({r.code}) · {date(r.published_at)}: same text as {v.type} ({v.code}).
				</p>
			{/each}
		{/each}
	</div>
	<div class="min-w-0 flex-[1_1_340px]">
		<BillSignal
			billId={bill.id}
			open={bill.review_state === 'open'}
			sections={data.riderSections}
			counts={data.counts}
		/>
	</div>
</section>
