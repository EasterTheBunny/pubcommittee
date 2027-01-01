package adminapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/adapters/memory"
	"github.com/easterthebunny/pubcommittee/internal/adminapi"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

// fakeBook is a RoleBook that numbers grants like the real one.
type fakeBook struct {
	grants  []adminapi.RoleGrantRequest
	revoked []string
}

func (f *fakeBook) Grant(_ context.Context, g adminapi.RoleGrantRequest) (string, error) {
	f.grants = append(f.grants, g)
	return g.Role + "-" + strconv.Itoa(len(f.grants)), nil
}

func (f *fakeBook) Revoke(_ context.Context, id string, _ time.Time) error {
	f.revoked = append(f.revoked, id)
	return nil
}

func rolesServer(t *testing.T, book adminapi.RoleBook) (http.Handler, *memory.Store) {
	t.Helper()
	store := memory.New()
	s, err := adminapi.New(adminapi.Deps{
		Ports: store.PlatformPorts(), Roles: book, Auth: headerAuth{}, Now: testNowFn,
		Config: adminapi.Config{
			Operators:       []adminapi.Operator{{ID: "op-1", Name: "Operator One", Principal: principalOp1}},
			DeployPrincipal: principalDeploy,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s.Handler(), store
}

func callRoles(t *testing.T, h http.Handler, principal, method, path string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(raw))
	req.Header.Set("X-Test-Principal", principal)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// TestRoleGrantsAreLoggedWithoutTheIdentity: a grant and a revocation each
// write a public log entry naming the operator and the public role id, never
// the provider identity; only an operator may call; a steward grant needs its
// verification.
func TestRoleGrantsAreLoggedWithoutTheIdentity(t *testing.T) {
	t.Parallel()
	book := &fakeBook{}
	h, store := rolesServer(t, book)
	grant := map[string]any{
		"provider": "google", "subject": "fake-subject-1", "role": "moderator", "scope": "us", "reason": "test moderator",
	}
	for _, who := range []string{principalOther, principalDeploy} {
		if code, _ := callRoles(t, h, who, http.MethodPost, adminapi.RolesRoute, grant); code != http.StatusForbidden {
			t.Fatalf("%s: %d", who, code)
		}
	}
	code, body := callRoles(t, h, principalOp1, http.MethodPost, adminapi.RolesRoute, grant)
	if code != http.StatusOK || !strings.Contains(string(body), "moderator-1") {
		t.Fatalf("grant: %d %s", code, body)
	}
	grantSteward(t, h)
	if code, _ := callRoles(t, h, principalOp1, http.MethodDelete, adminapi.RolesRoute+"/moderator-1",
		map[string]any{"reason": "term ended"}); code != http.StatusOK || len(book.revoked) != 1 {
		t.Fatalf("revoke: %d, %v", code, book.revoked)
	}
	assertRoleLog(t, store)
}

// assertRoleLog checks the three entries name the operator and hold no identity.
func assertRoleLog(t *testing.T, store *memory.Store) {
	t.Helper()
	log, err := store.ListLog(t.Context(), data.Page{})
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf("%+v", log)
	if len(log.Items) != 3 || strings.Contains(raw, "fake-subject") || strings.Contains(raw, "checked with") ||
		log.Items[0].Actor == nil || log.Items[0].Actor.ID != "op-1" {
		t.Fatalf("log = %s", raw)
	}
}

// grantSteward checks that a steward grant needs its verification.
func grantSteward(t *testing.T, h http.Handler) {
	t.Helper()
	steward := map[string]any{
		"provider": "google", "subject": "fake-subject-2", "role": "steward", "scope": "us", "reason": "test steward",
	}
	if code, _ := callRoles(t, h, principalOp1, http.MethodPost, adminapi.RolesRoute, steward); code != http.StatusUnprocessableEntity {
		t.Fatalf("steward without verification: %d", code)
	}
	steward["verification"] = "checked with the member's office"
	if code, _ := callRoles(t, h, principalOp1, http.MethodPost, adminapi.RolesRoute, steward); code != http.StatusOK {
		t.Fatalf("steward: %d", code)
	}
}

// TestRolesRoutesNeedARoleStore: a target without a private store answers 503
// and writes nothing.
func TestRolesRoutesNeedARoleStore(t *testing.T) {
	t.Parallel()
	h, store := rolesServer(t, nil)
	code, _ := callRoles(t, h, principalOp1, http.MethodPost, adminapi.RolesRoute, map[string]any{
		"provider": "google", "subject": "s", "role": "moderator", "scope": "us", "reason": "r",
	})
	if code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", code)
	}
	if log, _ := store.ListLog(t.Context(), data.Page{}); len(log.Items) != 0 {
		t.Fatalf("log = %+v", log)
	}
}
