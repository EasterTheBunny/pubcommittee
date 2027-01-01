import { expect, test } from '@playwright/test';
import { itemCard, type BillFacts, type WhereFacts } from '../src/lib/cards.ts';

// Share cards for review items, run in Node without a browser (M2-15): a stale item says so in
// platform text, and a removed item stays the generic card.
const bill: BillFacts = {
	title: 'Stub Hours Act',
	ref: { type: 'hr', number: 1 },
	status: 'introduced',
	sponsor: 'Rep. Example'
};
const where: WhereFacts = {
	versionLabel: 'ih',
	sectionLabel: 'Sec. 2.',
	heading: 'Hours',
	range: { from: 2, to: 2 },
	officialLines: ['Offices close at six.']
};
const path = '/threads/stub-1';
const staleSentence = 'The lines this item is about changed in a later version.';

test('a fresh visible card has no stale wording', () => {
	const card = itemCard('thread', bill, where, path, 'visible');
	expect(card.title).not.toContain('changed in a later version');
	expect(card.description).not.toContain('changed in a later version');
	expect(card.noindex).toBe(false);
});

test('a stale visible card starts its description with the platform sentence', () => {
	const card = itemCard('thread', bill, where, path, 'visible', true);
	expect(card.description.startsWith(`${staleSentence} `)).toBe(true);
	expect(card.imageAlt.endsWith(', lines changed in a later version')).toBe(true);
	expect(card.noindex).toBe(false);
});

test('a removed item with stale=true is still the generic card', () => {
	const card = itemCard('suggestion', bill, where, path, 'removed', true);
	expect(card.title).toBe('PubCommittee: this item is not available');
	expect(card.noindex).toBe(true);
	expect(card.description).not.toContain('changed in a later version');
});

test('a stale card names no support counts', () => {
	const card = itemCard('suggestion', bill, where, path, 'visible', true);
	expect(card.title).not.toMatch(/support/i);
	expect(card.description).not.toMatch(/support/i);
});
