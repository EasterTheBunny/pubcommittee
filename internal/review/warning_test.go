package review_test

import (
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/review"
)

// TestPublicContentWarningSaysWhatThePersonMustKnow: the copy shown before a
// first write (M2-13; the dialog is M2-15) says the writing is public, that
// the pseudonym is the same for the person everywhere in the bill, that it can
// show their position, and that private matter does not belong in it.
func TestPublicContentWarningSaysWhatThePersonMustKnow(t *testing.T) {
	t.Parallel()
	warning := review.PublicContentWarning
	for _, want := range []string{"public", "pseudonym", "same for you everywhere in this bill", "position", "private"} {
		if !strings.Contains(warning, want) {
			t.Errorf("the warning lacks %q: %s", want, review.PublicContentWarning)
		}
	}
	if strings.ContainsAny(review.PublicContentWarning, "<>{}") {
		t.Error("the warning holds markup or template characters")
	}
}
