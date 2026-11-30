package writeapi

// charterRules are the ids of the charter's moderation rules (charter/CHARTER.md
// § Moderation rules), in the charter's order. The flag, remove, and suspend
// forms offer exactly these; rules_test.go keeps the list equal to the charter
// and to the web app's list (app/src/lib/rules.ts). The API's own check of a
// rule id (validRule) is unchanged.
func charterRules() []string {
	return []string{
		"threats",
		"harassment",
		"personal-data",
		"spam",
		"automated-submission",
		"injection-text",
		"multiple-accounts",
	}
}

// ruleSelect is the rule input of a form: a blank choice, then the charter's rule ids,
// so a rule is never picked by default.
func ruleSelect() field {
	return field{
		Name: nameRule, Label: labelRule, Kind: kindSelect, JSON: nameRule, Required: true,
		Options: append([]string{""}, charterRules()...),
	}
}
