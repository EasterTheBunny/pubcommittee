package write

import (
	"context"
	"errors"
	"fmt"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// maxGrantNumber bounds the search for a free public role id.
const maxGrantNumber = 100000

// GrantPublic stores a grant under a public role id: "<role>-<n>", for example
// "moderator-3", with the first n that is free. The grant id is the actor id
// of every public log entry the holder makes, so it names a role, not a
// person; the operator holds the mapping from a grant to a person (M2-00).
// g.ID is ignored. It returns the stored grant.
func GrantPublic(ctx context.Context, roles Roles, g RoleGrant) (RoleGrant, error) {
	for n := 1; n <= maxGrantNumber; n++ {
		g.ID = fmt.Sprintf("%s-%d", g.Role, n)
		err := roles.Grant(ctx, g)
		switch {
		case err == nil:
			return g, nil
		case errors.Is(err, data.ErrConflict):
			continue
		default:
			return RoleGrant{}, fmt.Errorf("grant %s: %w", g.Role, err)
		}
	}
	return RoleGrant{}, fmt.Errorf("grant %s: no free public id: %w", g.Role, data.ErrConflict)
}
