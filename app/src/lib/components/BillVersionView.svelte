<script lang="ts">
	import { billCard, billFacts } from '#lib/cards.ts';
	import {
		billHref,
		catalogHref,
		latestSectionHref,
		sectionHref,
		sectionSuggestionsHref
	} from '#lib/links.ts';
	import type { BillPageData } from '#lib/server/bill.ts';
	import { session } from '#lib/session.svelte.ts';
	import type { Citation, Explanation } from '#lib/types.ts';
	import CitationList from './CitationList.svelte';
	import LineList from './LineList.svelte';
	import LineSelectionBar from './LineSelectionBar.svelte';
	import BillHeader from './BillHeader.svelte';
	import ShareBox from './ShareBox.svelte';
	import ShareMeta from './ShareMeta.svelte';
	import PlaceholderLink from './PlaceholderLink.svelte';
	import ReviewPanel from './ReviewPanel.svelte';
	import UntrackedBill from './UntrackedBill.svelte';

	let { data }: { data: BillPageData } = $props();

	const byTracked = $derived(data.kind === 'tracked' ? data : null);
	const explanationsBySection = $derived.by(() => {
		const m = new Map<string, Explanation[]>();
		for (const e of byTracked?.explanations ?? [])
			m.set(e.section_id, [...(m.get(e.section_id) ?? []), e]);
		return m;
	});
	const open = $derived(
		byTracked && byTracked.citations.ok
			? byTracked.citations.data.filter(
					(c: Citation) => c.state === 'unresolved' || c.state === 'ambiguous'
				)
			: []
	);
	const reviewOpen = $derived(data.kind === 'tracked' && data.bill.review_state === 'open');
	// The page's threads and those the person just wrote (shown at once, M2-22).
	const threadsOf = (id: string) => {
		const have = (byTracked?.review.threads ?? []).filter((t) => t.anchor.section === id);
		const added = session.createdThreads.filter(
			(t) =>
				t.anchor.section === id &&
				t.anchor.bill === byTracked?.bill.id &&
				t.anchor.code === byTracked?.version.code &&
				!have.some((x) => x.id === t.id)
		);
		return [...have, ...added];
	};
	const suggestionsOf = (id: string) =>
		(byTracked?.review.suggestions ?? []).filter((x) => x.anchor.section === id);
	// A thread counts its first comment and its replies. Suggested edits have their own comments, on their pages.
	const commentCount = (id: string) =>
		threadsOf(id).reduce((n, t) => n + 1 + (t.reply_count ?? 0), 0);
	const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;
	// Card for a tracked bill: title, number, status, sponsor, all official; pinned to this version.
	const card = $derived(
		data.kind === 'tracked'
			? billCard(
					billFacts(data.bill),
					`${data.version.type} (${data.version.code})`,
					billHref(data.bill.id, data.version.code)
				)
			: null
	);
</script>

{#if card}
	<ShareMeta {card} />
{/if}

<svelte:head>
	<title>
		{data.kind === 'untracked' ? data.entry.title : `${data.bill.title} · ${data.version.type}`} · PubCommittee
	</title>
</svelte:head>

{#if data.kind === 'untracked'}
	<UntrackedBill entry={data.entry} />
{:else}
	{@const { bill, version } = data}
	<div class="mx-auto max-w-[1100px] px-4 py-6 sm:px-6">
		<nav aria-label="Breadcrumb" class="text-sm text-muted">
			<a href={catalogHref()}>Catalog</a> / {bill.ref.type.toUpperCase()}
			{bill.ref.number}
		</nav>
		{#if !version.address.is_latest}
			<p
				role="status"
				class="mt-3 rounded-xl border border-oppose-line bg-oppose-tint px-4 py-3 text-sm text-oppose-ink"
			>
				You are reading an older version.
				<a href={billHref(bill.id, version.address.latest_version)}>See the current version</a>.
			</p>
		{/if}
		<div class="mt-3">
			{#if card && byTracked}
				<BillHeader data={byTracked} {card} />
			{/if}
		</div>

		<!-- The list of sections can be very long: it is a <details>, so it folds with no script (M2-22). A short list
		     starts open, a long one closed. -->
		<nav aria-label="Sections" class="mt-6">
			<details class="sec-list" open={version.sections.length <= 10} data-testid="sections-list">
				<summary class="eyebrow">Sections</summary>
				<ol class="mt-1 columns-1 gap-6 text-sm sm:columns-2">
					{#each version.sections as s (s.id)}
						<li><a href="#{s.id}">{s.label} {s.heading}</a></li>
					{/each}
				</ol>
			</details>
		</nav>

		<div id="bill-text" class="mt-6 flex flex-col gap-6" data-bill-text>
			{#each version.sections as s (s.id)}
				{@const ex = explanationsBySection.get(s.id) ?? []}
				{@const nSug = suggestionsOf(s.id).length}
				{@const nCom = commentCount(s.id)}
				<section id={s.id} aria-labelledby="{s.id}-h" class="section-block lines-card card p-4">
					<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
						<h2 id="{s.id}-h" class="m-0 font-display text-lg font-semibold">
							<a href="#{s.id}" class="text-ink no-underline hover:text-support">{s.label}</a>
							{s.heading}
						</h2>
						<ShareBox
							card={{
								path: sectionHref(bill.id, version.code, s.id),
								imagePath: sectionHref(bill.id, version.code, s.id) + '/card.svg',
								imageAlt: `${s.label} ${s.heading}, ${bill.title}`
							}}
							label="Share {s.label}"
						/>
						{#each [byTracked?.counts?.riders[s.id]] as rider (s.id)}
							{#if rider && !rider.suppressed && rider.share_bp !== undefined}
								<span
									class="chip border border-oppose-line bg-oppose-soft text-oppose-ink"
									data-testid="rider-chip"
								>
									Tagged as an unrelated rider by {Number((rider.share_bp / 100).toFixed(1))}% of
									opposers
								</span>
							{/if}
						{/each}
						{#if nSug || nCom}
							<a
								class="ml-auto text-sm font-semibold"
								href={sectionSuggestionsHref(bill.id, version.code, s.id)}
								data-testid="section-review-link"
							>
								{plural(nSug, 'suggestion')} · {plural(nCom, 'comment')}
							</a>
						{/if}
					</div>
					<p class="mt-0.5 text-xs text-muted">
						Address:
						<a href={sectionHref(bill.id, version.code, s.id)}>section page</a>
						{#if version.address.is_latest}
							· <a href={latestSectionHref(bill.id, s.id)}>latest</a>
						{/if}
					</p>
					<div class="mt-3">
						<h3 class="mb-1 eyebrow">Bill text</h3>
						<LineList
							billId={bill.id}
							version={version.code}
							sectionId={s.id}
							lines={s.lines}
							explanations={explanationsBySection.get(s.id) ?? []}
							threads={threadsOf(s.id)}
							comments={byTracked?.review.comments ?? {}}
							open={reviewOpen}
						/>
					</div>
					<ReviewPanel
						billId={bill.id}
						version={version.code}
						sectionId={s.id}
						lines={s.lines}
						open={reviewOpen}
						available={byTracked?.review.available ?? false}
					/>
				</section>
			{/each}
		</div>

		<div class="mt-8 grid gap-4 md:grid-cols-2">
			{#if byTracked?.citations.ok}
				<CitationList
					citations={open}
					heading="Citations that could not be matched to existing law"
					emptyText="Every citation in this version was matched, or none is published yet."
				/>
			{:else}
				<section class="card p-4">
					<h3 class="eyebrow">Citations of existing law</h3>
					<p class="text-sm text-muted">Citations are not available right now.</p>
				</section>
			{/if}
			<section class="card p-4" aria-label="Coming later">
				<h3 class="eyebrow">Coming later</h3>
				<div class="mt-2 flex flex-wrap gap-2">
					<PlaceholderLink id="as-amended">Preview as amended</PlaceholderLink>
				</div>
			</section>
		</div>
	</div>
	<LineSelectionBar
		billId={bill.id}
		version={version.code}
		open={reviewOpen}
		sections={version.sections}
	/>
{/if}
