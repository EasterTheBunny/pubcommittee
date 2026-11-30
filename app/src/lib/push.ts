// Device notifications (M2-09; design/08 Notifications). Opt-in per device, revocable.
// The page asks permission, the service worker's registration subscribes with the VAPID public key,
// and write-api stores the subscription encrypted. The push payload is only { kind: "updates" }.
// The UI that calls these is the inbox page (M2-15); `api` is the write-api origin
// and `csrf` is the token from GET /v1/me, passed in so this file holds no session state.

export interface PushApi {
	/** Origin of write-api, no trailing slash. */
	api: string;
	/** `csrf_token` of GET /v1/me. */
	csrf: string;
}

/** True when this browser can do Web Push at all. */
export function pushSupported(): boolean {
	return 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;
}

function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
	const pad = '='.repeat((4 - (base64url.length % 4)) % 4);
	const raw = atob((base64url + pad).replace(/-/g, '+').replace(/_/g, '/'));
	return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

const write = (p: PushApi, method: string, path: string, body?: unknown) =>
	fetch(`${p.api}${path}`, {
		method,
		credentials: 'include',
		headers: { 'content-type': 'application/json', 'x-csrf-token': p.csrf },
		body: body === undefined ? undefined : JSON.stringify(body)
	});

// Needs write-api's credentialed CORS (M2-15); the inbox page uses it when signed in, and subscribeBrowser
// with the form page otherwise.
/**
 * Turns notifications on for this device. Returns the subscription id, or null when the person
 * declined permission. Throws when write-api refuses.
 */
export async function subscribeThisDevice(p: PushApi): Promise<string | null> {
	if ((await Notification.requestPermission()) !== 'granted') return null;
	const keyRes = await fetch(`${p.api}/v1/push/public-key`, { credentials: 'include' });
	if (!keyRes.ok) throw new Error('push key unavailable');
	const { public_key } = (await keyRes.json()) as { public_key: string };
	const reg = await navigator.serviceWorker.ready;
	const sub =
		(await reg.pushManager.getSubscription()) ??
		(await reg.pushManager.subscribe({
			userVisibleOnly: true,
			applicationServerKey: keyBytes(public_key)
		}));
	const res = await write(p, 'PUT', '/v1/me/push-subscriptions', sub.toJSON());
	if (!res.ok) throw new Error('subscription refused');
	return ((await res.json()) as { id: string }).id;
}

// Needs write-api's credentialed CORS (M2-15); the inbox page falls back to unsubscribeBrowser and the form.
/**
 * Turns notifications off for this device: removes the stored subscription, then the browser's.
 * Call it before signing out, so the signed-out device is not left subscribed.
 */
export async function unsubscribeThisDevice(p: PushApi, id: string): Promise<void> {
	const res = await write(p, 'DELETE', `/v1/me/push-subscriptions/${encodeURIComponent(id)}`);
	if (!res.ok && res.status !== 404) throw new Error('unsubscribe refused');
	const reg = await navigator.serviceWorker.ready;
	await (await reg.pushManager.getSubscription())?.unsubscribe();
}

/**
 * Subscribes this browser (no write-api call) for the inbox page's opt-in. Returns the endpoint and
 * keys for the push-subscribe form, or null when permission is not granted or the keys are missing.
 */
export async function subscribeBrowser(
	publicKey: string
): Promise<{ endpoint: string; p256dh: string; auth: string } | null> {
	if ((await Notification.requestPermission()) !== 'granted') return null;
	const reg = await navigator.serviceWorker.ready;
	const sub =
		(await reg.pushManager.getSubscription()) ??
		(await reg.pushManager.subscribe({
			userVisibleOnly: true,
			applicationServerKey: keyBytes(publicKey)
		}));
	const json = sub.toJSON();
	const p256dh = json.keys?.p256dh;
	const auth = json.keys?.auth;
	if (!p256dh || !auth) return null;
	return { endpoint: sub.endpoint, p256dh, auth };
}

/** Unsubscribes this browser's current push subscription, if any (no write-api call). */
export async function unsubscribeBrowser(): Promise<void> {
	const reg = await navigator.serviceWorker.ready;
	await (await reg.pushManager.getSubscription())?.unsubscribe();
}
