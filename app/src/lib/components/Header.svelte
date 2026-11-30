<script lang="ts">
	import { page } from '$app/state';
	import { catalogHref, homeHref, logHref, policyHref } from '#lib/links.ts';
	import Icon from './Icon.svelte';
	import InstallButton from './InstallButton.svelte';
	import { accountHref, formHref } from '#lib/write.ts';
	import { pushSupported, unsubscribeThisDevice } from '#lib/push.ts';
	import { session, signOut } from '#lib/session.svelte.ts';

	// Signed-in state shows after load (the server renders the signed-out view); sign-out without scripts
	// is the write-api form page.
	const api = $derived(page.data.writeApi as string);
	async function leaveSession() {
		const csrf = session.me?.csrf_token ?? '';
		const done = await signOut(api, async () => {
			const id = localStorage.getItem('pc-push-sub');
			if (id && pushSupported()) await unsubscribeThisDevice({ api, csrf }, id);
			localStorage.removeItem('pc-push-sub');
		});
		if (!done) location.href = formHref(api, 'signout', {}, location.origin + location.pathname);
	}

	// The page the person is on: signing in from here comes back here (M2-22). The write markers are dropped.
	const here = $derived.by(() => {
		const u = new URL(page.url.href);
		u.searchParams.delete('written');
		u.searchParams.delete('item');
		u.hash = '';
		return u.toString();
	});

	const path = $derived(page.url.pathname);
	const nav = $derived([
		{
			href: homeHref(),
			label: 'Bills in review',
			active: path === homeHref() || path.startsWith('/bills/')
		},
		{ href: catalogHref(), label: 'Catalog', active: path.startsWith('/catalog') },
		{ href: policyHref(), label: 'Selection policy', active: path.startsWith('/policy') },
		{ href: logHref(), label: 'Public log', active: path.startsWith('/log') }
	]);
</script>

<header class="border-b border-line bg-card">
	<div class="mx-auto flex max-w-[1200px] flex-wrap items-center gap-x-7 gap-y-3 px-4 py-3 sm:px-6">
		<a href={homeHref()} class="flex items-center gap-2.5 text-ink no-underline hover:text-ink">
			<Icon name="doc" size={26} />
			<span class="font-display text-lg font-bold">PubCommittee</span>
		</a>
		<nav aria-label="Primary" class="flex flex-wrap gap-x-5 gap-y-1 text-sm font-medium">
			{#each nav as item (item.label)}
				<a
					href={item.href}
					aria-current={item.active ? 'page' : undefined}
					class="no-underline {item.active
						? 'border-b-2 border-ink pb-0.5 text-ink hover:text-ink'
						: 'text-muted hover:text-ink'}"
				>
					{item.label}
				</a>
			{/each}
		</nav>
		<div class="ml-auto flex items-center gap-4 text-sm">
			<InstallButton />
			{#if session.signedIn}
				<span data-testid="signed-in-as">Signed in as {session.me?.display_name}</span>
				<a href={accountHref(api, here)} data-testid="account-link" rel="nofollow">Your account</a>
				<button type="button" class="underline" data-testid="sign-out" onclick={leaveSession}>
					Sign out
				</button>
			{:else}
				<a href={accountHref(api, here)} data-testid="account-link" rel="nofollow">
					Sign in or account
				</a>
			{/if}
		</div>
	</div>
</header>
