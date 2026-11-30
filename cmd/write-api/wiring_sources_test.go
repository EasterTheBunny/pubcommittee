//go:build local || memory

package main

import (
	"slices"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// TestSeededRolesSignInWithEitherOption: the steward and the moderator are
// invited on both stand-in options, so either can sign in with Google or
// Facebook (M2-19, walkthrough step 11); the outsider is on neither.
func TestSeededRolesSignInWithEitherOption(t *testing.T) {
	t.Parallel()
	invites, err := writeapi.ParseInvites(defaultInvites)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string][]write.Role{}
	for _, inv := range invites {
		have[string(inv.Provider)+":"+inv.Subject] = inv.Roles
	}
	for _, p := range []write.Provider{write.ProviderGoogle, write.ProviderFacebook} {
		checkInvite(t, have, p, "standin-steward", []write.Role{write.RoleSteward})
		checkInvite(t, have, p, "standin-moderator", []write.Role{write.RoleModerator})
		checkInvite(t, have, p, "standin-tester", nil)
		if _, ok := have[string(p)+":standin-outsider"]; ok {
			t.Errorf("the outsider is invited on %s", p)
		}
	}
}

// checkInvite fails unless the subject is invited on the provider with exactly the roles.
func checkInvite(t *testing.T, have map[string][]write.Role, p write.Provider, subject string, want []write.Role) {
	t.Helper()
	roles, ok := have[string(p)+":"+subject]
	if !ok || !slices.Equal(roles, want) {
		t.Errorf("%s on %s: invited %v with roles %v, want %v", subject, p, ok, roles, want)
	}
}

// TestSuggestionMaxLinesSetting: SUGGESTION_MAX_LINES defaults to 3, takes another whole number, 0 is no
// limit, and a bad value is refused.
func TestSuggestionMaxLinesSetting(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		env     string
		want    int
		wantErr bool
	}{{"", 3, false}, {"5", 5, false}, {"0", 0, false}, {"-1", 0, true}, {"many", 0, true}} {
		cfg, err := baseConfig(func(k string) string {
			return map[string]string{
				"WEB_ORIGIN": "http://localhost:3000", "PUBLIC_URL": "http://localhost:8082", "SUGGESTION_MAX_LINES": tc.env,
			}[k]
		}, "")
		if (err != nil) != tc.wantErr || (err == nil && cfg.SuggestionMaxLines != tc.want) {
			t.Errorf("%q: %d, %v; want %d, error %v", tc.env, cfg.SuggestionMaxLines, err, tc.want, tc.wantErr)
		}
	}
}
