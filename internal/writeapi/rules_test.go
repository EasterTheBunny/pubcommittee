package writeapi

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestRuleIdsMatchTheCharterAndTheApp keeps the forms' rule list equal to the
// charter's headings and to the web app's list, so a rule added to the charter
// cannot be missing from a form.
func TestRuleIdsMatchTheCharterAndTheApp(t *testing.T) {
	t.Parallel()
	charter, err := os.ReadFile("../../charter/CHARTER.md")
	if err != nil {
		t.Fatal(err)
	}
	matches := regexp.MustCompile("(?m)^### `([a-z0-9-]+)` — ").FindAllStringSubmatch(string(charter), -1)
	fromCharter := make([]string, 0, len(matches))
	for _, m := range matches {
		fromCharter = append(fromCharter, m[1])
	}
	if !slices.Equal(fromCharter, charterRules()) {
		t.Fatalf("charterRules = %v, the charter says %v", charterRules(), fromCharter)
	}

	app, err := os.ReadFile("../../app/src/lib/rules.ts")
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile(`'([a-z0-9-]+)'`).FindAllStringSubmatch(string(app), -1)
	fromApp := make([]string, 0, len(quoted))
	for _, m := range quoted {
		fromApp = append(fromApp, m[1])
	}
	if !slices.Equal(fromApp, charterRules()) {
		t.Fatalf("app/src/lib/rules.ts = %v, want %v", fromApp, charterRules())
	}
}

// TestRuleFormsOfferTheCharterRules: flag, remove, and suspend choose the rule
// from a list, with a blank first choice so none is picked by default.
func TestRuleFormsOfferTheCharterRules(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"flag", "remove", "suspend"} {
		o, ok := lookupOp(name)
		if !ok {
			t.Fatalf("no form %s", name)
		}
		found := false
		for _, f := range o.Fields {
			if f.Name != nameRule {
				continue
			}
			found = true
			want := append([]string{""}, charterRules()...)
			if f.Kind != kindSelect || !slices.Equal(f.Options, want) {
				t.Errorf("%s: rule field is %q %v", name, f.Kind, f.Options)
			}
		}
		if !found {
			t.Errorf("%s has no rule field", name)
		}
	}
}
