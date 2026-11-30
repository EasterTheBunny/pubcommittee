package writeapi

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/review"
)

// TestAppWarningMatches: the app shows the public-content warning from its own copy
// (app/src/lib/warning.ts); it must say exactly what review.PublicContentWarning says.
func TestAppWarningMatches(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../app/src/lib/warning.ts")
	if err != nil {
		t.Skipf("app copy not present: %v", err)
	}
	_, decl, ok := strings.Cut(string(raw), "export const")
	if !ok {
		t.Fatal("no exported constant in warning.ts")
	}
	var got strings.Builder
	for _, m := range regexp.MustCompile(`'([^'\n]*)'`).FindAllStringSubmatch(decl, -1) {
		got.WriteString(m[1])
	}
	if got.String() != review.PublicContentWarning {
		t.Fatalf("app warning differs:\n app: %q\n  go: %q", got.String(), review.PublicContentWarning)
	}
}
