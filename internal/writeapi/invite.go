package writeapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Invite admits one provider identity to sign in during M2 (the test-user
// gate). Roles are granted when the account is first created.
type Invite struct {
	Provider write.Provider
	Subject  string
	Roles    []write.Role
}

// ParseInvites reads "google:<subject>,facebook:<subject>=steward+moderator".
// A bad provider, an empty subject, or an unknown role is ErrInvalid.
func ParseInvites(spec string) ([]Invite, error) {
	var out []Invite
	for part := range strings.SplitSeq(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		who, roles, _ := strings.Cut(part, "=")
		prov, subject, ok := strings.Cut(who, ":")
		inv := Invite{Provider: write.Provider(prov), Subject: subject}
		if !ok || subject == "" || !knownProvider(inv.Provider) {
			return nil, fmt.Errorf("invite %q: %w", part, data.ErrInvalid)
		}
		var err error
		if inv.Roles, err = parseRoles(roles); err != nil {
			return nil, fmt.Errorf("invite %q: %w", part, err)
		}
		out = append(out, inv)
	}
	return out, nil
}

// parseRoles reads "steward+moderator"; an empty string is no roles.
func parseRoles(spec string) ([]write.Role, error) {
	var out []write.Role
	for r := range strings.SplitSeq(spec, "+") {
		if r == "" {
			continue
		}
		role := write.Role(r)
		if role != write.RoleSteward && role != write.RoleModerator && role != write.RoleOffice {
			return nil, fmt.Errorf("role %q: %w", r, data.ErrInvalid)
		}
		out = append(out, role)
	}
	return out, nil
}

func knownProvider(p write.Provider) bool {
	return p == write.ProviderGoogle || p == write.ProviderFacebook
}

// identityKey is HMAC(k_identity, provider ‖ subject): the only form in which
// a provider subject is held or stored.
func identityKey(ctx context.Context, k write.Keys, p write.Provider, subject string) (data.Keyed, error) {
	key, err := k.HMAC(ctx, write.KeyIdentity, write.CurrentKeyVer, identityMessage(p, subject))
	if err != nil {
		return data.Keyed{}, fmt.Errorf("identity key: %w", err)
	}
	return key, nil
}

// identityMessage is what an identity key hashes.
func identityMessage(p write.Provider, subject string) []byte {
	return write.JoinParts(string(p), subject)
}

// inviteList holds invites by identity key, so raw subjects are dropped at
// start.
type inviteList struct {
	byKey map[string][]write.Role
}

func newInviteList(ctx context.Context, k write.Keys, invites []Invite) (inviteList, error) {
	l := inviteList{byKey: map[string][]write.Role{}}
	for _, inv := range invites {
		key, err := identityKey(ctx, k, inv.Provider, inv.Subject)
		if err != nil {
			return inviteList{}, err
		}
		l.byKey[key.String()] = inv.Roles
	}
	return l, nil
}

// roles returns the roles of an invited identity; ok is false when the
// identity is not invited.
func (l inviteList) roles(key data.Keyed) (roles []write.Role, ok bool) {
	roles, ok = l.byKey[key.String()]
	return roles, ok
}
