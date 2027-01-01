package writeapi_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestSuggestFormStartsFromTheOfficialWords: without scripts, the suggested-edit form page opens with the
// official words of exactly the lines chosen in "Replacement words" (M2-22, decision 5); words already in
// the address are kept.
func TestSuggestFormStartsFromTheOfficialWords(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	b, _ := signedIn(t, e, subjTester)
	page := "/forms/suggest?bill=us-119-hr-4127&code=ih&section=s4&next=" + url.QueryEscape(webOrigin+"/")
	got := b.do(http.MethodGet, page+"&from=1&to=1", nil, "")
	want := "The Secretary shall publish clinic hours:</textarea>"
	if got.StatusCode != http.StatusOK || !strings.Contains(got.Body, want) {
		t.Fatalf("form page: %d %s", got.StatusCode, got.Body)
	}
	own := b.do(http.MethodGet, page+"&from=1&to=1&replacement=my+words", nil, "")
	if !strings.Contains(own.Body, "my words</textarea>") || strings.Contains(own.Body, "weekday hours") {
		t.Fatalf("words in the address were replaced: %s", own.Body)
	}
}

// TestSignInFromAPageReturnsToIt: the account link of a page names the page; signing in lands back on it
// (M2-22, decision 8). An address on another site is dropped.
func TestSignInFromAPageReturnsToIt(t *testing.T) {
	t.Parallel()
	e, _ := reviewEnv(t)
	from := webOrigin + "/suggestions/s123?x=1"
	b := e.browser()
	page := b.do(http.MethodGet, "/account?next="+url.QueryEscape(from), nil, "")
	if page.StatusCode != http.StatusOK || !strings.Contains(page.Body, "/auth/google/start?next="+url.QueryEscape(from)) {
		t.Fatalf("sign-in page: %d %s", page.StatusCode, page.Body)
	}
	foreign := b.do(http.MethodGet, "/account?next="+url.QueryEscape("https://evil.example/x"), nil, "")
	if strings.Contains(foreign.Body, "evil.example") {
		t.Fatalf("a foreign address was kept: %s", foreign.Body)
	}
}
