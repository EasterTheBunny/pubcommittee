package writeapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// TestOpposeFormOffersReasonsAndSections: the form page for Oppose, without scripts, lists the three reasons and the
// sections of the latest version as check boxes; a post with checked boxes is one write; the page starts from what the
// person already picked; rider sections left under an unchecked reason are not sent; a refusal says why.
func TestOpposeFormOffersReasonsAndSections(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	c := newClient(t, e, subjTester)
	page := "/forms/bill-oppose?id=" + billPath + "&next=" + url.QueryEscape(webOrigin+"/bills/"+billPath)

	r := b.do(http.MethodGet, page, nil, "")
	if r.StatusCode != http.StatusOK {
		t.Fatalf("form page: %d %s", r.StatusCode, r.Body)
	}
	wantBody(t, r.Body,
		`name="reasons" value="too-complex"`, `name="reasons" value="unrelated-riders"`,
		`name="reasons" value="disagree-with-policy"`, `name="riders" value="s1"`, `name="riders" value="s4"`,
		`class="checks riders"`)
	if strings.Contains(r.Body, " checked") {
		t.Errorf("a person with no picks starts with checked boxes")
	}

	post := url.Values{
		"id": {billPath}, "reasons": {"too-complex", "unrelated-riders"}, "riders": {"s4"},
		"_next": {webOrigin + "/bills/" + billPath},
	}
	if got := formPost(t, b, "bill-oppose", csrf, post, webOrigin); got.StatusCode != http.StatusSeeOther ||
		!strings.Contains(got.Header.Get("Location"), "written=bill-oppose") {
		t.Fatalf("post: %d %q %s", got.StatusCode, got.Header.Get("Location"), got.Body)
	}
	want := []string{
		"bill_signal:" + billPath + "=oppose",
		"oppose_reason:" + billPath + ":too-complex=support",
		"oppose_reason:" + billPath + ":unrelated-riders=support",
		"rider_tag:" + billPath + ":s4=support",
	}
	if got := mine(t, c); !slices.Equal(got, want) {
		t.Fatalf("own list = %v, want %v", got, want)
	}

	// Choosing Oppose again starts from the person's picks.
	r = b.do(http.MethodGet, page, nil, "")
	wantBody(t, r.Body,
		`name="reasons" value="too-complex" checked`, `name="reasons" value="unrelated-riders" checked`,
		`name="riders" value="s4" checked`)
	// A rider left under an unchecked reason is not sent: the write goes through without it.
	post.Set("reasons", "too-complex")
	if got := formPost(t, b, "bill-oppose", csrf, post, webOrigin); got.StatusCode != http.StatusSeeOther {
		t.Fatalf("post without the riders reason: %d %s", got.StatusCode, got.Body)
	}
	if got := mine(t, c); len(got) != 2 {
		t.Fatalf("own list = %v, want the Oppose and one reason", got)
	}
}

// wantBody fails for each piece the page lacks.
func wantBody(t *testing.T, body string, pieces ...string) {
	t.Helper()
	for _, want := range pieces {
		if !strings.Contains(body, want) {
			t.Errorf("the form page lacks %s", want)
		}
	}
}

// TestOpposeFormRefusalSaysWhy: a section that is not in the latest version comes back as a message on the form.
func TestOpposeFormRefusalSaysWhy(t *testing.T) {
	t.Parallel()
	e, _ := pagesEnv(t)
	b, csrf := signedIn(t, e, subjTester)
	post := url.Values{
		"id": {billPath}, "reasons": {"unrelated-riders"}, "riders": {"zz9"}, "_next": {webOrigin + "/bills/" + billPath},
	}
	r := formPost(t, b, "bill-oppose", csrf, post, webOrigin)
	if r.StatusCode != http.StatusBadRequest || !strings.Contains(r.Body, "not in the latest version") {
		t.Fatalf("refusal: %d %s", r.StatusCode, r.Body)
	}
}
