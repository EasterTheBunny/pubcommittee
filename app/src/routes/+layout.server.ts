import { apiPathFor } from '#lib/addresses.ts';
import { publicApiUrl, suggestionMaxLines, writeApiUrl } from '#lib/server/api.ts';
import type { LayoutServerLoad } from './$types';

// Every page links to its read-api resource with rel="alternate" (design/10 Machine-readable forms).
// `writeApi` is where browsers go to sign in and write; pages never call it (M2-15).
// `suggestionMaxLines` is write-api's setting of the most lines of a suggested edit (0 is no limit); the
// pages that start one stop a longer selection with it (M2-19).
export const load: LayoutServerLoad = async ({ url, fetch }) => {
	const path = apiPathFor(url);
	return {
		alternate: path ? publicApiUrl() + path : null,
		writeApi: writeApiUrl(),
		suggestionMaxLines: await suggestionMaxLines(fetch)
	};
};
