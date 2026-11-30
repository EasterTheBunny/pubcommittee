import { writeApiInternalUrl } from '#lib/server/api.ts';
import type { PageServerLoad } from './$types';

// The inbox is private to the person: never cached. The page reads write-api's public VAPID key
// (one GET, no cookie). A failure leaves the opt-in hidden; it never fails the page.
export const load: PageServerLoad = async ({ fetch, setHeaders, url }) => {
	setHeaders({ 'cache-control': 'private, no-store' });
	let publicKey: string | null = null;
	try {
		const res = await fetch(writeApiInternalUrl() + '/v1/push/public-key');
		if (res.ok) {
			const body = (await res.json()) as { public_key?: unknown };
			if (typeof body.public_key === 'string' && body.public_key !== '') {
				publicKey = body.public_key;
			}
		}
	} catch {
		publicKey = null;
	}
	return { publicKey, sub: url.searchParams.get('sub') };
};
