// How long a page that shows review items may be cached (M2-23, operator 2026-11-28): comments, threads, and suggested
// edits change by the minute, so the bill and version pages, the section and line pages, the section suggestions page,
// and the suggested edit and thread pages share one short age. The service worker holds its copy no longer than the
// `max-age` the page was served with. Other pages (home, catalog, policy, log, brief) keep their own caching.

/** Seconds a review page may be cached when `REVIEW_PAGE_MAX_AGE` is not set. */
export const REVIEW_PAGE_MAX_AGE_DEFAULT = 20;

/** The configured age in seconds: a whole number of 0 or more; anything else is the default. Read on each call. */
export function reviewPageMaxAge(env: Record<string, string | undefined> = process.env): number {
	const raw = env.REVIEW_PAGE_MAX_AGE;
	if (raw === undefined || !/^\d{1,6}$/.test(raw.trim())) return REVIEW_PAGE_MAX_AGE_DEFAULT;
	return Number(raw.trim());
}

/** The `Cache-Control` of a review page. */
export const reviewCacheControl = (env: Record<string, string | undefined> = process.env) =>
	`public, max-age=${reviewPageMaxAge(env)}`;
