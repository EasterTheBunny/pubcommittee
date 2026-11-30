package writeapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

const (
	maxBodyBytes = 4 << 10
	// maxItemBodyBytes bounds a review-item body: replacement text up to
	// 8000 characters, 4 bytes each at worst, plus the other fields.
	maxItemBodyBytes = 48 << 10
)

// me builds the Me document of a signed-in person.
func (s *Server) me(r *http.Request, p Principal) (apiv1.Me, error) {
	roles, err := s.ActiveRoles(r.Context(), p.Account.ID)
	if err != nil {
		return apiv1.Me{}, err
	}
	out := apiv1.Me{
		Version: 1, AsOf: s.now().UTC(), Provenance: apiv1.MeProvenanceUserWritten,
		ContentClass: apiv1.UserContentClassUser, SignedIn: true, SuggestionMaxLines: &s.cfg.SuggestionMaxLines,
	}
	name, csrf, tier := p.Account.DisplayName, p.Session.CSRFToken, int(p.Account.Tier)
	status := apiv1.MeStatus(p.Account.Status)
	rs := make([]apiv1.MeRoles, 0, len(roles))
	for _, role := range roles {
		rs = append(rs, apiv1.MeRoles(role))
	}
	out.DisplayName, out.CsrfToken, out.Tier, out.Status, out.Roles = &name, &csrf, &tier, &status, &rs
	out.SessionExpiresDay = &openapi_types.Date{Time: p.Session.ExpiresAt.UTC().Truncate(day)}
	return out, nil
}

// getMe answers 200 with or without a session; signed out carries nothing
// else. The anti-forgery token is returned only to the signed-in browser.
func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	p, err := s.sessionFor(r)
	switch {
	case errors.Is(err, data.ErrNotFound):
		if !s.allow(w, r, classAuth, s.clientID(r)) {
			return
		}
		writeJSON(w, http.StatusOK, apiv1.Me{
			Version: 1, AsOf: s.now().UTC(), Provenance: apiv1.MeProvenanceUserWritten,
			ContentClass: apiv1.UserContentClassUser, SignedIn: false, SuggestionMaxLines: &s.cfg.SuggestionMaxLines,
		})
		return
	case err != nil:
		s.log.WarnContext(r.Context(), "session lookup failed", "err", err)
		problemFor(w, err)
		return
	}
	if !s.allow(w, r, classRead, string(p.Account.ID)) {
		return
	}
	doc, err := s.me(r, p)
	if err != nil {
		problemFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// decodeJSON reads one small JSON object; it answers 415 or 400 itself.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSONLimit(w, r, dst, maxBodyBytes)
}

// decodeJSONLimit is decodeJSON with a body size limit.
func decodeJSONLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, typeInvalid, "send application/json", "")
		return false
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "the body is not the expected JSON", "")
		return false
	}
	return true
}

// setDisplayName changes the person's private display name.
func (s *Server) setDisplayName(w http.ResponseWriter, r *http.Request, p Principal) {
	var in apiv1.DisplayNameInput
	if !decodeJSON(w, r, &in) {
		return
	}
	name, ok := cleanDisplayName(in.DisplayName)
	if !ok {
		writeProblem(w, http.StatusBadRequest, typeInvalid, "display_name must be 1 to 40 characters", "")
		return
	}
	acct, err := s.ports.Accounts.Update(r.Context(), p.Account.ID, write.AccountUpdate{DisplayName: &name})
	if err != nil {
		problemFor(w, err)
		return
	}
	p.Account = acct
	doc, err := s.me(r, p)
	if err != nil {
		problemFor(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}
