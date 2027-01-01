<script lang="ts">
	import { onMount } from 'svelte';
	import { lineCount, officialWords, rangeLabel } from '#lib/anchors.ts';
	import { linesHref } from '#lib/links.ts';
	import { selection } from '#lib/selection.svelte.ts';
	import { session, suggestionLimit } from '#lib/session.svelte.ts';
	import type { Line } from '#lib/types.ts';
	import WriteLink from './WriteLink.svelte';

	// Enhancement for readers with scripts: shows the selected lines and copies their canonical
	// address. Without scripts the "address of line" links on every line do the same job.
	// A suggested edit starts only from a selection (M2-19): at most 3 lines, exactly the lines chosen
	// (M2-24), unless the person is a steward, who is warned that more reads poorly on a phone.
	let {
		billId,
		version,
		open = false,
		sections = []
	}: {
		billId: string;
		version: string;
		open?: boolean;
		sections?: { id: string; lines: Line[] }[];
	} = $props();

	let mounted = $state(false);
	let copied = $state(false);

	onMount(() => {
		mounted = true;
		selection.fromHash(location.hash);
		const onHash = () => selection.fromHash(location.hash);
		window.addEventListener('hashchange', onHash);
		return () => window.removeEventListener('hashchange', onHash);
	});

	const sel = $derived(selection.current);
	const href = $derived(
		sel ? linesHref({ billId, version, sectionId: sel.sectionId, from: sel.from, to: sel.to }) : ''
	);
	// How many lines the selection covers: exactly those chosen.
	const count = $derived(
		sel ? lineCount(sections.find((s) => s.id === sel.sectionId)?.lines ?? [], sel.from, sel.to) : 0
	);
	const limit = $derived(suggestionLimit());
	const steward = $derived(session.signedIn && session.hasRole('steward'));
	const tooLong = $derived(limit > 0 && count > limit);

	async function copy() {
		await navigator.clipboard.writeText(location.origin + href);
		copied = true;
		setTimeout(() => (copied = false), 2500);
	}
</script>

{#if mounted && sel}
	<div
		role="region"
		aria-label="Selected lines"
		class="fixed inset-x-0 bottom-0 z-40 border-t border-line-strong bg-card px-4 py-3 shadow-lg"
	>
		<div class="mx-auto flex max-w-[1000px] flex-wrap items-center gap-3">
			<strong class="text-sm">{rangeLabel(sel.from, sel.to)} of {sel.sectionId}</strong>
			<button type="button" class="btn-primary" onclick={copy}>
				{copied ? 'Link copied' : 'Copy link'}
			</button>
			<a {href} class="btn-secondary">Open address</a>
			{#if open}
				{@const where = {
					bill: billId,
					code: version,
					section: sel.sectionId,
					from: sel.from,
					to: sel.to
				}}
				<WriteLink op="comment" params={where}>Comment on these lines</WriteLink>
				{#if !tooLong || steward}
					<WriteLink
						op="suggest"
						params={where}
						prefill={{
							replacement: officialWords(
								sections.find((x) => x.id === sel.sectionId)?.lines ?? [],
								sel.from,
								sel.to
							)
						}}
					>
						Suggest an edit
					</WriteLink>
				{/if}
			{/if}
			<button type="button" class="btn-ghost" onclick={() => selection.clear()}>Clear</button>
			<span class="text-xs text-muted">Shift-click a second line number to extend.</span>
			{#if open && tooLong}
				<p class="basis-full text-sm" data-testid="selection-limit">
					{#if steward}
						This covers {count} lines. More than {limit} lines reads poorly on a phone.
					{:else}
						A suggested edit covers at most {limit} lines; this covers {count}. Select fewer lines,
						or comment on these lines.
					{/if}
				</p>
			{/if}
		</div>
	</div>
{/if}
