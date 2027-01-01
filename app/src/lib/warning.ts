// The public-content warning shown above every content form (M2-13, M2-15; operator 2026-11-28: always
// shown, no stored acknowledgement). The words are fixed by `review.PublicContentWarning` in
// internal/review/review.go; a Go test (internal/writeapi, TestAppWarningMatches) keeps this copy equal.
export const publicContentWarning =
	'Comments and suggested edits are public. ' +
	'Anyone can read them, they carry a pseudonym that is the same for you everywhere in this bill, ' +
	'and what you write may show your position on the bill. ' +
	'Do not write anything you want to keep private.';
