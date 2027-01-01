<script lang="ts">
	import { page } from '$app/state';
	import { writtenNotices } from '#lib/write.ts';

	// Feedback where the thing the person made lands (M2-22): a write that creates a page (a comment thread,
	// a suggested edit) sends the person to it with `?written=<op>`, and this says so at the new item, not in
	// a notice at the top of the page. It never carries a count (design/03 Count display).
	let { ops }: { ops: string[] } = $props();
	const written = $derived(page.url.searchParams.get('written') ?? '');
	const text = $derived(ops.includes(written) ? (writtenNotices[written] ?? '') : '');
</script>

{#if text}
	<p class="write-status mt-2" role="status" data-testid="write-status" data-op={written}>
		{text}
	</p>
{/if}
