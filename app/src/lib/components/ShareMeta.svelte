<script lang="ts">
	import { page } from '$app/state';
	import { SITE, type Card } from '#lib/cards.ts';

	// Open Graph and Twitter card metadata, in the server-rendered head (design/06 Distribution). The
	// card holds official and platform text only; the address is the canonical one with no query, so a
	// shared link names no sharer and carries no tracking.
	let { card }: { card: Card } = $props();
	// Card paths come from `resolve`, which may be relative to this page; resolve them against it.
	const abs = (path: string) => new URL(path, page.url.href).href;
</script>

<svelte:head>
	<meta property="og:site_name" content={SITE} />
	<meta property="og:type" content="website" />
	<meta property="og:title" content={card.title} />
	<meta property="og:description" content={card.description} />
	<meta property="og:url" content={abs(card.path)} />
	<meta property="og:image" content={abs(card.imagePath)} />
	<meta property="og:image:alt" content={card.imageAlt} />
	<meta name="twitter:card" content="summary_large_image" />
	<meta name="twitter:title" content={card.title} />
	<meta name="twitter:description" content={card.description} />
	<meta name="twitter:image" content={abs(card.imagePath)} />
	<meta name="description" content={card.description} />
	{#if card.noindex}
		<meta name="robots" content="noindex" />
	{/if}
</svelte:head>
