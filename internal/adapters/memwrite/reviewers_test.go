package memwrite_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestReviewers runs the Reviewers conformance suite against the in-memory
// adapter.
func TestReviewers(t *testing.T) {
	t.Parallel()
	conformance.Reviewers(t, func(t *testing.T) write.Reviewers {
		t.Helper()
		return memwrite.NewReviewers()
	})
}

// TestReviewerPrivacy runs the reviewer privacy suite on the in-memory record.
func TestReviewerPrivacy(t *testing.T) {
	t.Parallel()
	conformance.ReviewerPrivacy(t, func(t *testing.T) conformance.ReviewerPrivacyEnv {
		t.Helper()
		return conformance.ReviewerPrivacyEnv{
			Keys: newMySignalsKeys(t, "k"), OtherKeys: newMySignalsKeys(t, "o"), Reviewers: memwrite.NewReviewers(),
		}
	})
}
