<script lang="ts">
	import { page } from '$app/state';
	import PushOptIn from '#lib/components/PushOptIn.svelte';
	import { inboxHref } from '#lib/write.ts';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>Inbox · PubCommittee</title>
</svelte:head>

<div class="mx-auto max-w-[1000px] px-4 py-8 sm:px-6">
	<section aria-labelledby="inbox-heading" class="card p-5">
		<h1 id="inbox-heading" class="font-display text-2xl font-bold">Inbox</h1>
		<p class="mt-2 text-[15px] text-ink-2">
			Your inbox is private to you. It lives on your account page.
		</p>
		<p class="mt-3 text-sm">
			<a href={inboxHref(page.data.writeApi)} data-testid="inbox-link">Open your inbox</a>
		</p>
	</section>

	<PushOptIn publicKey={data.publicKey} sub={data.sub} api={page.data.writeApi} />
</div>
