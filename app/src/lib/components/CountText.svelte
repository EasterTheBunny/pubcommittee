<script lang="ts">
	import type { CountValue } from '#lib/types.ts';

	// showShare adds the share of the bill's reviewers when the count has one; `of` names what it is a share of
	// ("reviewers", or "opposers" for a reason or a rider section, M2-23). A share is absent whenever the count
	// or the total it is a share of is suppressed, so nothing is shown then.
	let {
		count,
		showShare = false,
		of = 'reviewers'
	}: { count: CountValue; showShare?: boolean; of?: string } = $props();
	const percent = $derived(
		count.share_bp === undefined ? '' : `${Number((count.share_bp / 100).toFixed(1))}%`
	);
</script>

<!-- A published count shows its number; a suppressed one says only "fewer than N" (design/03 Count display). -->
{#if count.suppressed}
	<span data-suppressed="true">fewer than {count.fewer_than ?? 'the minimum'}</span>
{:else}
	<span data-suppressed="false">{count.published}</span>
	{#if showShare && percent !== ''}
		<span data-share="true">({percent} of {of})</span>
	{/if}
{/if}
