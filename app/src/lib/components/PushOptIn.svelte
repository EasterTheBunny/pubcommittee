<script lang="ts">
	import { onMount } from 'svelte';
	import {
		pushSupported,
		subscribeBrowser,
		subscribeThisDevice,
		unsubscribeBrowser,
		unsubscribeThisDevice
	} from '#lib/push.ts';
	import { session } from '#lib/session.svelte.ts';

	// Device notifications (M2-09, M2-15). Scripts only. A signed-in person's browser subscribes this device
	// and calls write-api by fetch (credentialed CORS, anti-forgery token from GET /v1/me). When that is not
	// possible or a call fails, the page goes to a write-api form that holds the token, as before.
	let { publicKey, sub, api }: { publicKey: string | null; sub: string | null; api: string } =
		$props();

	const KEY = 'pc-push-sub';

	let mounted = $state(false);
	let supported = $state(false);
	let storedId = $state<string | null>(null);
	let failed = $state(false);

	onMount(() => {
		mounted = true;
		supported = pushSupported();
		if (sub) localStorage.setItem(KEY, sub);
		storedId = localStorage.getItem(KEY);
	});

	// The page this form returns to, without any marker from write-api.
	const here = () => location.origin + location.pathname;

	async function turnOn() {
		failed = false;
		if (!publicKey) return;
		try {
			if (session.signedIn) {
				try {
					const id = await subscribeThisDevice({ api, csrf: session.me?.csrf_token ?? '' });
					if (id === null) return; // permission declined
					localStorage.setItem(KEY, id);
					storedId = id;
					return;
				} catch {
					// Fall through to the form path below.
				}
			}
			const s = await subscribeBrowser(publicKey);
			if (!s) return;
			const u = new URL(`${api}/forms/push-subscribe`);
			u.searchParams.set('endpoint', s.endpoint);
			u.searchParams.set('p256dh', s.p256dh);
			u.searchParams.set('auth', s.auth);
			u.searchParams.set('next', here());
			location.href = u.toString();
		} catch {
			failed = true;
		}
	}

	async function turnOff() {
		failed = false;
		const id = localStorage.getItem(KEY);
		if (id && session.signedIn) {
			try {
				await unsubscribeThisDevice({ api, csrf: session.me?.csrf_token ?? '' }, id);
				localStorage.removeItem(KEY);
				storedId = null;
				return;
			} catch {
				// Fall through to the form path below.
			}
		}
		try {
			await unsubscribeBrowser();
		} catch {
			failed = true;
			return;
		}
		localStorage.removeItem(KEY);
		storedId = null;
		if (!id) return;
		const u = new URL(`${api}/forms/push-unsubscribe`);
		u.searchParams.set('id', id);
		u.searchParams.set('next', here());
		location.href = u.toString();
	}
</script>

<section aria-labelledby="push-heading" class="mt-6 card p-5">
	<h2 id="push-heading" class="font-display text-xl font-bold">Device notifications</h2>
	{#if !mounted || !supported || !publicKey}
		<p class="mt-2 text-[15px] text-ink-2">
			Device notifications need scripts and a browser that supports them.
		</p>
	{:else}
		{#if storedId}
			<p class="mt-2 text-[15px] text-ink-2">Notifications are on for this device.</p>
			<button type="button" class="mt-3 btn-secondary" data-testid="push-off" onclick={turnOff}>
				Turn off notifications on this device
			</button>
		{:else}
			<button type="button" class="mt-3 btn-primary" data-testid="push-on" onclick={turnOn}>
				Turn on notifications on this device
			</button>
		{/if}
		<p class="mt-3 text-sm text-muted">
			A notification never shows what changed; open the bill to see the change.
		</p>
		{#if failed}
			<p class="mt-2 text-sm" role="alert">Notifications could not be changed on this device.</p>
		{/if}
	{/if}
</section>
