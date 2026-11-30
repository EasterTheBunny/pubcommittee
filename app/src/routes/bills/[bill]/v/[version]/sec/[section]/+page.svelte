<script lang="ts">
	import { rangeLabel } from '#lib/anchors.ts';
	import SideBySide from '#lib/components/SideBySide.svelte';
	import StewardHistory from '#lib/components/StewardHistory.svelte';
	import { billHref, suggestionHref } from '#lib/links.ts';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
	const sec = $derived(data.section);
	const n = $derived(data.items.length);
	const stewardWords: Record<string, string> = {
		'not-reviewed': 'not reviewed',
		'well-formed': 'well formed',
		'wording-fix-pending': 'wording fix pending'
	};
</script>

<svelte:head>
	<title>Suggested edits on {sec.label} · {data.bill.title} · PubCommittee</title>
</svelte:head>

<div class="mx-auto flex max-w-[1100px] flex-col gap-5 px-4 py-6 sm:px-6">
	<nav aria-label="Breadcrumb" class="text-sm">
		<a href={billHref(data.bill.id, data.code) + '#' + sec.id}>
			Back to {data.bill.title}, {sec.label}
		</a>
	</nav>

	<header class="flex flex-col gap-1.5">
		<p class="m-0 text-[13px] text-muted">
			{sec.label}
			{sec.heading} · against {data.versionLabel}
		</p>
		<h1 class="m-0 font-display text-2xl font-semibold sm:text-3xl" data-testid="sec-title">
			{n} suggested edit{n === 1 ? '' : 's'} on {sec.label}
		</h1>
		<p class="m-0 text-sm text-muted">
			Each replacement sits beside the official words it would replace. Comments are on each
			suggested edit's own page.
		</p>
	</header>

	{#if !data.available}
		<p class="card p-4 text-sm text-muted">Suggested edits are not available right now.</p>
	{:else if n === 0}
		<p class="card p-4 text-sm text-muted" data-testid="sec-empty">
			No suggested edits on this section yet.
			{#if data.reviewOpen}
				Choose lines in the bill text to suggest one.
			{/if}
		</p>
	{/if}

	<ol class="m-0 flex list-none flex-col gap-4 p-0" data-testid="sec-suggestions">
		{#each data.items as item (item.suggestion.id)}
			{@const s = item.suggestion}
			<li class="overflow-hidden card" data-suggestion={s.id}>
				<div
					class="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line bg-subtle px-4 py-2.5 text-[13px] text-muted"
				>
					<strong class="text-ink">{rangeLabel(s.anchor.from, s.anchor.to)}</strong>
					<span>{s.status}{s.stale ? ' · lines changed since' : ''}</span>
					{#if s.edited}
						<span
							class="chip border border-oppose-line bg-oppose-soft text-oppose-ink"
							data-testid="edited-chip"
						>
							Edited
						</span>
						<a href={suggestionHref(s.id) + '/revisions'}>revision history</a>
					{/if}
					<a
						class="ml-auto font-semibold"
						href={suggestionHref(s.id)}
						data-testid="open-suggestion"
					>
						Open this suggested edit
					</a>
				</div>
				<div class="px-4 pt-3" data-content-class="user">
					<span class="eyebrow">Written by {s.author_pseudonym}</span>
					<h2 class="m-0 mt-1 text-base font-semibold">{s.title}</h2>
				</div>
				<div class="px-4 pt-2 text-sm" data-testid="sec-steward">
					<p class="m-0">
						Steward review: {stewardWords[s.steward_review ?? 'not-reviewed'] ?? 'not reviewed'}.
					</p>
					<StewardHistory actions={s.steward_actions ?? []} latest />
				</div>
				<SideBySide before={item.official} after={s.replacement ?? ''} clamp />
			</li>
		{/each}
	</ol>
</div>
