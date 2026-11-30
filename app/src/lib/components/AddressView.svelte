<script lang="ts">
	import { lineCount, officialWords, rangeLabel } from '#lib/anchors.ts';
	import { session, suggestionLimit } from '#lib/session.svelte.ts';
	import { addressCard, billFacts } from '#lib/cards.ts';
	import { billHref, linesHref, sectionHref } from '#lib/links.ts';
	import type { AddressPageData } from '#lib/server/bill.ts';
	import ShareBox from './ShareBox.svelte';
	import ShareMeta from './ShareMeta.svelte';
	import ChangedNotice from './ChangedNotice.svelte';
	import LineList from './LineList.svelte';
	import LineSelectionBar from './LineSelectionBar.svelte';
	import WriteLink from './WriteLink.svelte';

	// One section or line range of one official version, at its canonical address (design/10).
	let { data }: { data: AddressPageData } = $props();

	const lines = $derived(data.section ? data.section.lines : data.lines);
	const heading = $derived(
		data.section ? `${data.section.label} ${data.section.heading}` : `Section ${data.sectionId}`
	);
	const pinned = $derived(
		data.range
			? linesHref({
					billId: data.bill.id,
					version: data.code,
					sectionId: data.sectionId,
					...data.range
				})
			: sectionHref(data.bill.id, data.code, data.sectionId)
	);
	// Comment on these lines, or suggest an edit to them (M2-19). This is the path without scripts: a line's
	// address opens here. A suggested edit covers at most 3 lines, exactly the lines chosen; a steward may cover
	// more and is warned that it reads poorly on a phone.
	const reviewOpen = $derived(data.bill.review_state === 'open');
	const count = $derived(data.range ? lineCount(lines, data.range.from, data.range.to) : 0);
	const limit = $derived(suggestionLimit());
	const steward = $derived(session.signedIn && session.hasRole('steward'));
	// Card: official words of this address only; always the pinned (canonical) address.
	const card = $derived(
		addressCard(
			billFacts(data.bill),
			{
				versionLabel: data.versionLabel,
				sectionLabel: data.section?.label ?? `Section ${data.sectionId}`,
				heading: data.section?.heading ?? '',
				range: data.range,
				officialLines: lines.map((l) => l.text)
			},
			pinned
		)
	);
</script>

<ShareMeta {card} />

<svelte:head>
	<title>
		{data.bill.title}, {data.range ? rangeLabel(data.range.from, data.range.to) : heading} · PubCommittee
	</title>
	<link rel="canonical" href={pinned} />
</svelte:head>

<div class="mx-auto max-w-[900px] px-4 py-6 sm:px-6">
	<nav aria-label="Breadcrumb" class="text-sm text-muted">
		<a href={billHref(data.bill.id)}>{data.bill.title}</a> /
		<a href={billHref(data.bill.id, data.code)}>{data.versionLabel}</a>
	</nav>
	<!-- The details on the left, the share control on the right, above the bill text (M2-22). -->
	<div class="mt-2 flex flex-wrap items-start gap-x-4 gap-y-2" data-testid="address-head">
		<div class="min-w-0 flex-[1_1_20rem]">
			<h1 class="font-display text-xl font-bold sm:text-2xl">
				{heading}{#if data.range}, {rangeLabel(data.range.from, data.range.to)}{/if}
			</h1>
			<p class="mt-1 text-sm text-muted">
				{data.versionLabel}; the latest version is {data.address.latest_version}.
				{#if data.address.resolved_from_latest}
					This address follows the latest version; to cite it, use the
					<a href={pinned}>pinned address</a>.
				{/if}
			</p>
		</div>
		<ShareBox {card} />
	</div>

	<div class="mt-4">
		<ChangedNotice
			notice={data.notice}
			billId={data.bill.id}
			sectionId={data.sectionId}
			range={data.range}
		/>
	</div>

	<section class="lines-card mt-4 card p-4" aria-label="Bill text">
		<h2 class="mb-1 eyebrow">Bill text</h2>
		<LineList
			billId={data.bill.id}
			version={data.code}
			sectionId={data.sectionId}
			{lines}
			highlight={data.range}
			explanations={data.explanations}
			threads={data.review.threads.filter((t) => t.anchor.section === data.sectionId)}
			comments={data.review.comments}
			open={reviewOpen}
		/>
		{#if data.range}
			<p class="mt-3 text-sm">
				<a href={sectionHref(data.bill.id, data.code, data.sectionId)}>The whole section</a>
			</p>
		{/if}
	</section>
	{#if data.range && reviewOpen}
		{@const where = {
			bill: data.bill.id,
			code: data.code,
			section: data.sectionId,
			from: data.range.from,
			to: data.range.to
		}}
		<section class="mt-4 card p-4" aria-label="Review these lines" data-testid="range-actions">
			<h2 class="eyebrow">Review these lines</h2>
			<p class="mt-2 flex flex-wrap items-center gap-2">
				<WriteLink op="comment" params={where}>Comment on these lines</WriteLink>
				{#if !(limit > 0 && count > limit) || steward}
					<WriteLink
						op="suggest"
						params={where}
						prefill={{ replacement: officialWords(data.sectionLines, where.from, where.to) }}
					>
						Suggest an edit
					</WriteLink>
				{/if}
			</p>
			{#if limit > 0 && count > limit}
				<p class="mt-2 text-sm" data-testid="selection-limit">
					{#if steward}
						This covers {count} lines. More than {limit} lines reads poorly on a phone.
					{:else}
						A suggested edit covers at most {limit} lines; this covers {count}. Choose fewer lines,
						or comment on these lines.
					{/if}
				</p>
			{/if}
		</section>
	{/if}
</div>
<LineSelectionBar billId={data.bill.id} version={data.code} />
