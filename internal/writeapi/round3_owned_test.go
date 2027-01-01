package writeapi_test

import (
	"net/http"
	"testing"
)

// TestOwnedSaysWhenTheAuthorMayWithdraw: the ownership answer lists the author's suggested edits that only the
// author supports or comments on, so the page hides the withdraw control from the rest (M2-22, decision 7). It
// is empty for anyone else, and carries no count.
func TestOwnedSaysWhenTheAuthorMayWithdraw(t *testing.T) {
	t.Parallel()
	e, _ := modEnv(t)
	author := newClient(t, e, subjTester)
	other := newClient(t, e, subjSteward)
	alone := newModerationSuggestion(t, author)
	shared := newModerationSuggestion(t, author)
	other.do(http.MethodPost, "/v1/suggestions/"+shared+"/comments", `{"body":"Why not say hours?"}`, http.StatusCreated)
	author.do(http.MethodPost, "/v1/suggestions/"+alone+"/comments", `{"body":"My own note"}`, http.StatusCreated)

	items := `{"items":[{"kind":"suggestion","id":"` + alone + `"},{"kind":"suggestion","id":"` + shared + `"}]}`
	mine := author.do(http.MethodPost, "/v1/me/owned", items, http.StatusOK)
	own, _ := mine["items"].([]any)
	free, _ := mine["withdrawable"].([]any)
	if len(own) != 2 || len(free) != 1 {
		t.Fatalf("the author owns both and may withdraw one: %v", mine)
	}
	if ref, _ := free[0].(map[string]any); ref["id"] != alone {
		t.Fatalf("withdrawable: %v", free)
	}
	theirs := other.do(http.MethodPost, "/v1/me/owned", items, http.StatusOK)
	if got, _ := theirs["withdrawable"].([]any); len(got) != 0 {
		t.Fatalf("another person must be told nothing: %v", theirs)
	}
}
