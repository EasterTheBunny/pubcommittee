<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import type { Card } from '#lib/cards.ts';
	import Icon from './Icon.svelte';

	// One "Share" button that opens a popup, as in the demo (M2-24): the canonical link with a copy button
	// (scripts only), the card preview, and the card download. The popup is the HTML `popover` attribute with
	// a `popovertarget` button, so it opens, closes (the Close button, Escape, or a click outside) and traps
	// nothing without scripts. The link is the canonical address as it is: no sharer identifier, no tracking
	// parameter (design/06 Privacy rules). Used for a bill, a section, lines, a thread, and a suggested edit.
	let {
		card,
		label = 'Share',
		class: klass = ''
	}: {
		card: Pick<Card, 'path' | 'imagePath' | 'imageAlt'>;
		label?: string;
		class?: string;
	} = $props();
	const uid = $props.id();
	const panelId = $derived(`share-${uid}`);
	// Card paths come from `resolve`, which may be relative to this page; resolve them against it.
	const link = $derived(new URL(card.path, page.url.href));
	const image = $derived(new URL(card.imagePath, page.url.href));
	const absolute = $derived(link.origin + link.pathname);

	let canCopy = $state(false);
	let copied = $state(false);
	onMount(() => (canCopy = !!navigator.clipboard));
	async function copy() {
		await navigator.clipboard.writeText(absolute);
		copied = true;
		setTimeout(() => (copied = false), 2000);
	}
</script>

<span class="share {klass}" data-testid="share-box">
	<button type="button" class="btn-secondary btn" popovertarget={panelId} data-testid="share-open">
		<Icon name="share" />
		{label}
	</button>
	<div
		id={panelId}
		popover="auto"
		class="share-popover"
		role="dialog"
		aria-label="Share"
		data-testid="share-panel"
	>
		<h2 class="font-display text-lg font-bold">Share</h2>
		<p class="m-0 mt-2 text-sm text-muted">
			The link below opens exactly these words. It names no one and carries nothing about you.
		</p>
		<p class="mt-2 flex flex-wrap items-center gap-2 text-[15px] break-all">
			<a href={link.pathname} data-testid="share-link">{absolute}</a>
			{#if canCopy}
				<button type="button" class="btn-secondary" onclick={copy} data-testid="share-copy">
					{copied ? 'Copied' : 'Copy link'}
				</button>
			{/if}
		</p>
		<p class="mt-3 text-[13px] text-muted">Preview card. It never shows your own position.</p>
		<img
			src={image.pathname}
			alt={card.imageAlt}
			loading="lazy"
			class="mt-1 w-full max-w-md rounded-lg border border-line bg-card"
			data-testid="share-preview"
		/>
		<p class="mt-2 text-sm">
			<a href={image.pathname} download data-testid="share-image">Download the quote card</a>
		</p>
		<p class="mt-3">
			<button
				type="button"
				class="btn-secondary"
				popovertarget={panelId}
				popovertargetaction="hide"
				data-testid="share-close"
			>
				Close
			</button>
		</p>
	</div>
</span>
