<script lang="ts">
	import { suggestionHref } from '#lib/links.ts';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>Revision history · PubCommittee</title>
</svelte:head>

<div class="mx-auto max-w-[900px] px-4 py-6 sm:px-6">
	<nav aria-label="Breadcrumb" class="text-sm text-muted">
		<a href={suggestionHref(data.suggestion.id)}>Back to the suggested edit</a>
	</nav>
	<h1 class="mt-2 font-display text-xl font-bold sm:text-2xl">Revision history</h1>

	{#if data.suggestion.state !== 'visible'}
		<p class="mt-4 card p-4" data-testid="item-gone">
			This suggested edit was {data.suggestion.state}. Its text is not shown.
		</p>
	{:else}
		<ol class="mt-4 flex flex-col gap-3" data-testid="revisions">
			{#each data.revisions as r (r.revision)}
				<li
					class="card p-4"
					data-testid="revision"
					data-revision={r.revision}
					data-content-class="user"
				>
					<p class="eyebrow">Revision {r.revision} · {r.day}</p>
					<h2 class="mt-2 font-semibold">{r.title}</h2>
					<blockquote
						class="mt-1 border-l-2 border-line-strong pl-3 text-[15px] whitespace-pre-line"
					>
						{r.replacement}
					</blockquote>
					<p class="mt-2 text-sm">
						<strong>Why:</strong>
						{r.reason}
					</p>
				</li>
			{/each}
		</ol>
	{/if}
</div>
