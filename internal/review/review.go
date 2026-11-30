// Package review holds the rules of line comments and suggested edits that
// both services share: when an item is stale and the public-content warning
// copy. A revision of a supported suggestion is free (M2-24), so there is no
// additive rule. It holds no storage and no account data.
package review

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// PublicContentWarning is the copy shown before a person's first write
// (comment or suggested edit). The UI (M2-15) shows it; the words are fixed
// here so every client says the same thing.
const PublicContentWarning = "Comments and suggested edits are public. " +
	"Anyone can read them, they carry a pseudonym that is the same for you everywhere in this bill, " +
	"and what you write may show your position on the bill. " +
	"Do not write anything you want to keep private."

// Stale reports whether the lines an anchor names changed or were removed in
// the latest version: the stored comparison of the anchor's version with the
// latest version (every older version has a direct one) classifies the
// range. An item on the latest version is never stale. No stored comparison,
// or a range the comparison does not cover, is not stale: nothing is known to
// have changed. The anchor itself is never rewritten (re-anchoring is a
// steward action, M2-10).
func Stale(
	ctx context.Context, comps data.ComparisonReader, a data.Anchor, latest, method string,
) (bool, error) {
	if comps == nil || a.Version.Version == latest {
		return false, nil
	}
	c, err := comps.GetComparison(ctx, data.ComparisonRef{
		Bill: a.Version.Bill, From: a.Version.Version, To: latest, Method: method,
	})
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stale: get comparison: %w", err)
	}
	res, err := c.Lookup(a.Section, a.From, a.To)
	if errors.Is(err, data.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stale: lookup: %w", err)
	}
	return res.Class == data.LineChanged || res.Class == data.LineRemoved, nil
}
