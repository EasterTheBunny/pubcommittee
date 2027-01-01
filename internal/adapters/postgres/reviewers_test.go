package postgres_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/postgres"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// TestReviewers runs the Reviewers conformance suite against PostgreSQL. Each
// case gets a fresh schema.
func TestReviewers(t *testing.T) {
	t.Parallel()
	conformance.Reviewers(t, func(t *testing.T) write.Reviewers {
		t.Helper()
		db := newDB(t)
		return postgres.NewReviewers(db)
	})
}

// TestReviewerPrivacy runs the reviewer privacy suite on PostgreSQL.
func TestReviewerPrivacy(t *testing.T) {
	t.Parallel()
	conformance.ReviewerPrivacy(t, func(t *testing.T) conformance.ReviewerPrivacyEnv {
		t.Helper()
		return conformance.ReviewerPrivacyEnv{
			Keys: newKeys(t, "k"), OtherKeys: newKeys(t, "o"), Reviewers: postgres.NewReviewers(newDB(t)),
		}
	})
}
