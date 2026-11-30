<script lang="ts">
	import type { Line } from '#lib/types.ts';
	import { suggestionLimit } from '#lib/session.svelte.ts';
	import WriteLink from './WriteLink.svelte';

	// What a person can do on one section (M2-15, M2-20). The comments show in line in the bill text and the
	// suggested edits on the section's suggestions page (the link in the section header); this panel holds only
	// the controls. Every write is a link to a write-api form, so it is complete without scripts. No count is
	// shown here: counts come only from published batches (the brief and the suggested edit's own page).
	let {
		billId,
		version,
		sectionId,
		lines,
		open,
		available
	}: {
		billId: string;
		version: string;
		sectionId: string;
		lines: Line[];
		open: boolean;
		available: boolean;
	} = $props();

	const limit = $derived(suggestionLimit());
	const first = $derived(lines[0]?.n ?? 1);
	const last = $derived(lines[lines.length - 1]?.n ?? first);
	const anchor = $derived({
		bill: billId,
		code: version,
		section: sectionId,
		from: first,
		to: last
	});
</script>

<aside
	class="mt-3 rounded-lg border border-line bg-subtle p-3 text-sm"
	aria-label="Review of this section"
	data-testid="review-panel"
	data-section={sectionId}
>
	{#if !available}
		<p class="m-0 text-muted">Comments and suggested edits are not available right now.</p>
	{/if}
	{#if open}
		<p class="m-0 flex flex-wrap items-center gap-2">
			<WriteLink op="comment" params={anchor}>Comment on this section</WriteLink>
			<span class="text-xs text-muted">
				To suggest an edit, choose the lines in the text (a line number opens them){limit > 0
					? `: at most ${limit}`
					: ''}. What you write is public.
			</span>
		</p>
	{:else}
		<p class="m-0 text-muted">Review of this bill is closed.</p>
	{/if}
</aside>
