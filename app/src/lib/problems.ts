// What a refusal from write-api means in words for a person: the same words as the write-api form pages
// (internal/writeapi/forms.go problemMessage), so the in-page form and the no-script page say the same.
// It never repeats what the person wrote.
import type { FormOp } from './write.ts';

const conflicts: Partial<Record<FormOp, string>> = {
	revise:
		'This suggested edit already has support, so a revision may only add words. ' +
		'Yours removes or rewrites words that supporters read. Keep every earlier word in place and add to it.',
	'withdraw-suggestion':
		'Other people have supported or commented on this suggested edit, so it can no longer be withdrawn.',
	'markup-request': 'This bill cannot take a markup request now.',
	'wording-fix':
		'The offered wording no longer fits your latest revision. Ask the steward to offer it again.'
};

/** The sentence write-api refuses every steward action with while a wording fix waits for the author (M2-26). */
export const stewardFixPending =
	"A steward's wording fix is waiting for the author's decision. " +
	'Steward actions on this suggested edit resume once the author accepts or rejects it.';

/** The forms whose 409 write-api explains with its own words, as the write-api form pages do (M2-24). */
const ownMessage = new Set<string>([
	'remove',
	'suspend',
	'dismiss-flag',
	'undo',
	'steward',
	'revise'
]);

const byStatus: Record<number, string> = {
	401: 'Your session ended. Sign in again.',
	403: 'You are not allowed to do that.',
	404: 'That item is not there, or it is not yours to change.',
	429: 'You are sending too much too fast. Wait a minute and try again.',
	400: 'That was not accepted. Check the fields.'
};

export function problemMessage(
	name: FormOp,
	status: number,
	barrier?: string,
	detail?: string
): string {
	// The detail of a refusal is fixed text written by write-api (never what the person wrote).
	if (detail && status === 400) return `That was not accepted: ${detail}.`;
	if (detail && status === 403) return `You are not allowed to do that: ${detail}.`;
	if (status === 409) {
		if (detail === stewardFixPending) return detail;
		if (detail && ownMessage.has(name)) return `That was not done: ${detail}.`;
		if (name.startsWith('bill')) return 'Review of this bill is closed, so signals are frozen.';
		return (
			conflicts[name] ??
			'That conflicts with the current state of the item. Reload the page and try again.'
		);
	}
	if (barrier) return 'This page expired. Send it again.';
	return byStatus[status] ?? 'This is unavailable right now. Try again soon.';
}
