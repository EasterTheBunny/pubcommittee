// The ids of the charter's moderation rules (charter/CHARTER.md, Moderation rules), in the charter's order.
// The flag, remove, and suspend forms offer exactly these. A Go test (internal/writeapi/rules_test.go)
// keeps this list equal to the charter and to write-api's list; the write-api check of a rule id is unchanged.
export const charterRules = [
	'threats',
	'harassment',
	'personal-data',
	'spam',
	'automated-submission',
	'injection-text',
	'multiple-accounts'
];
