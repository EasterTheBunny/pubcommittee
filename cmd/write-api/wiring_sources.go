//go:build local || memory

package main

import (
	"net/http"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localidp"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// defaultInvites are the seeded test accounts of the local stack: a tester, a
// steward, and a moderator, on the stand-in provider (the outsider is not
// invited, to show the gate).
const defaultInvites = "google:standin-tester,facebook:standin-tester," +
	"google:standin-steward=steward,facebook:standin-steward=steward," +
	"google:standin-moderator=moderator,facebook:standin-moderator=moderator"

// standinPrincipals are the fake people the stand-in provider offers.
func standinPrincipals() []localidp.Principal {
	return []localidp.Principal{
		{Subject: "standin-tester", Label: "Tester (invited)"},
		{Subject: "standin-steward", Label: "Steward (invited, steward role)"},
		{Subject: "standin-moderator", Label: "Moderator (invited, moderator role)"},
		{Subject: "standin-outsider", Label: "Outsider (not invited: sign-in is refused)"},
	}
}

// standin registers the stand-in provider under both provider names, so the
// routes and the contract are the same as with Google and Facebook, and
// returns the hook that mounts its pages.
func standin(publicURL string) (map[write.Provider]write.IdentityProvider, func(*http.ServeMux), error) {
	providers := map[write.Provider]write.IdentityProvider{}
	mounts := map[string]http.Handler{}
	for _, p := range []write.Provider{write.ProviderGoogle, write.ProviderFacebook} {
		path := "/standin/" + string(p)
		idp, err := localidp.New(localidp.Config{BaseURL: publicURL, Path: path, Principals: standinPrincipals()})
		if err != nil {
			return nil, nil, err //nolint:wrapcheck // localidp errors already name the field
		}
		providers[p] = idp
		mounts[path+"/"] = idp.Handler()
	}
	return providers, func(mux *http.ServeMux) {
		for path, h := range mounts {
			mux.Handle(path, h)
		}
	}, nil
}
