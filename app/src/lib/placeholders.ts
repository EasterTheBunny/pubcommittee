// Registry of features that are not built yet. Every "future" control opens an inline note
// from this list (PlaceholderLink.svelte), naming the milestone and the design doc (design/MILESTONES.md).

export interface Placeholder {
	title: string;
	milestone: 'M1' | 'M2' | 'M3' | 'M4' | 'M5' | 'M6';
	doc: string;
	body: string;
}

export const placeholders = {
	'share-embed': {
		title: 'Embed on a website',
		milestone: 'M4',
		doc: 'design/06-sharing.md',
		body: 'Gives a snippet that renders the quoted lines with live support counts. Under consideration for a later milestone.'
	},
	'address-confirm': {
		title: 'Address confirmation',
		milestone: 'M5',
		doc: 'design/08-onboarding-and-verification.md',
		body: 'Match your address to the voter roll, or enter a code mailed on a postcard. Unlocks state and district breakdowns in briefs.'
	},
	ingestion: {
		title: 'Automatic bill ingestion',
		milestone: 'M1',
		doc: 'design/01-bill-ingestion-and-display.md',
		body: 'New bills and versions are pulled from Congress’s published XML, split into addressable lines, and linked to the US Code.'
	},
	'as-amended': {
		title: 'Preview as amended (unofficial)',
		milestone: 'M1',
		doc: 'design/01-bill-ingestion-and-display.md',
		body: 'Applies mechanical “strike and insert” instructions to the current provision and shows the result, always labelled unofficial.'
	},
	'explanation-check': {
		title: 'Check change explanations',
		milestone: 'M2',
		doc: 'design/05-roles-and-stewardship.md',
		body: 'Stewards review automatic explanations, fix errors, and resolve citations the parser could not match. Every correction is signed and public.'
	},
	'revision-history': {
		title: 'Revision history',
		milestone: 'M2',
		doc: 'design/03-review-features-and-support.md',
		body: 'Every revision of a suggestion is kept and viewable. A revision that changes meaning resets support.'
	},
	'combine-duplicates': {
		title: 'Combine duplicates',
		milestone: 'M3',
		doc: 'design/05-roles-and-stewardship.md',
		body: 'Links suggestions that make the same change so support is not split. Needs sign-off from stewards of two different parties. Supporters keep their support.'
	},
	appeal: {
		title: 'Ask for a second review',
		milestone: 'M3',
		doc: 'design/05-roles-and-stewardship.md',
		body: 'Any author can ask a steward from another party’s office to review a steward action. Every appeal outcome is public.'
	},
	'steward-queues': {
		title: 'Steward work queues',
		milestone: 'M2',
		doc: 'design/05-roles-and-stewardship.md',
		body: 'Queues for unresolved citations, unreviewed suggestions, stale items, duplicate candidates, rider-heavy sections and pending sign-offs.'
	},
	'lineage-candidates': {
		title: 'Suggested bill links',
		milestone: 'M3',
		doc: 'design/04-bill-lineage-and-competing-bills.md',
		body: 'The system compares new bills by text similarity and by US Code sections amended, and suggests copies, companions or competing bills. A steward confirms each link.'
	},
	'email-delivery': {
		title: 'Email delivery of briefs',
		milestone: 'M3',
		doc: 'design/07-legislator-brief-and-responses.md',
		body: 'Briefs go out weekly while a bill is active, and immediately before committee markup and floor votes.'
	},
	export: {
		title: 'Export brief',
		milestone: 'M3',
		doc: 'design/07-legislator-brief-and-responses.md',
		body: 'Exports the brief in the formats drafting offices already use. Formats will be chosen with pilot offices.'
	},
	'responsiveness-record': {
		title: 'Responsiveness record',
		milestone: 'M3',
		doc: 'design/07-legislator-brief-and-responses.md',
		body: 'A public, per-member record of whether and how an office answered, not whether it agreed.'
	},
	'amendment-matching': {
		title: 'Closing the loop',
		milestone: 'M4',
		doc: 'design/07-legislator-brief-and-responses.md',
		body: 'When a new official version matches a citizen suggestion, everyone who supported it is notified.'
	},
	audit: {
		title: 'Independent audit',
		milestone: 'M4',
		doc: 'design/09-integrity-moderation-and-privacy.md',
		body: 'Support counts are independently audited each session without exposing who supported what.'
	},
	'machine-access': {
		title: 'Data for machines',
		milestone: 'M1',
		doc: 'design/10-machine-access.md',
		body: 'Every page gets a structured form, plus bulk exports, a change feed, and a read-only agent tool interface. Machines can read everything the public can; nothing lets software write on a person’s behalf. User content is always labelled as such. Line ranges already have their own address, e.g. /bills/us-119-hr-4127/v/eh/s/s4/l/1-3.'
	},
	'automation-disclosure': {
		title: 'Automation disclosure',
		milestone: 'M3',
		doc: 'design/10-machine-access.md',
		body: 'Suspected automated support is disclosed in the brief like a campaign spike: the item, the window, the size, and the share suspected. It is never silently discounted, and detection never looks at a position.'
	},
	'official-links': {
		title: 'Official bill page and text',
		milestone: 'M1',
		doc: 'design/01-bill-ingestion-and-display.md',
		body: 'Opens the legislature’s own page for the bill, or the official text of the chosen version. The catalog never republishes text of bills that are not in review.'
	},
	'markup-decision': {
		title: 'Steward decision on a markup request',
		milestone: 'M3',
		doc: 'design/01-bill-ingestion-and-display.md',
		body: 'A steward accepts or declines against the published selection policy only. Acceptance needs a second steward from another party. Every decision is public with its reason; requesters stay private.'
	},
	'request-notify': {
		title: 'Tell me the outcome',
		milestone: 'M2',
		doc: 'design/01-bill-ingestion-and-display.md',
		body: 'Optional. You see the outcome on your own requests when signed in. An email is sent only if you add one for this request, and the record is deleted once sent.'
	},
	'district-breakdown': {
		title: 'District breakdowns',
		milestone: 'M5',
		doc: 'design/07-legislator-brief-and-responses.md',
		body: 'Once addresses are confirmed, each member sees support from their own constituents beside the national figures.'
	}
} satisfies Record<string, Placeholder>;

export type PlaceholderId = keyof typeof placeholders;
