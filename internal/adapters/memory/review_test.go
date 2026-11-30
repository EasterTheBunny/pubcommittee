package memory_test

import (
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

func TestReview(t *testing.T) {
	t.Parallel()
	conformance.Review(t, func(t *testing.T) (data.ReviewReader, write.ReviewItems) {
		t.Helper()
		s := memory.New()
		return s, s
	})
}
