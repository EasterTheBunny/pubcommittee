package writeapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// withdrawEnv is a review environment with two signed-in people and a reader of a suggested edit's state.
func withdrawEnv(t *testing.T) (author, other *client, state func(string) data.ModerationState) {
	t.Helper()
	e, store := reviewEnv(t)
	author = newClient(t, e, subjTester)
	other = newClient(t, e, subjSteward)
	state = func(sid string) data.ModerationState {
		t.Helper()
		x, err := store.GetSuggestion(t.Context(), sid)
		if err != nil {
			t.Fatal(err)
		}
		return x.State
	}
	return author, other, state
}

// refusedWithdraw expects the 409 with a plain message and no number, and the suggested edit still visible.
func refusedWithdraw(t *testing.T, c *client, sid string, state func(string) data.ModerationState) {
	t.Helper()
	res := c.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusConflict)
	if d := str(res, "detail"); !strings.Contains(d, "can no longer be withdrawn") || strings.ContainsAny(d, "0123456789") {
		t.Fatalf("refusal detail: %q", d)
	}
	if s := state(sid); s != data.ModerationVisible {
		t.Fatalf("state after a refused withdrawal: %q", s)
	}
}

// TestAuthorWithdrawsWithOnlyOwnActivity: the author's own support and comment do not stop the withdrawal
// (M2-22, decision 7); anyone else still gets 404.
func TestAuthorWithdrawsWithOnlyOwnActivity(t *testing.T) {
	t.Parallel()
	author, other, state := withdrawEnv(t)
	sid := newSuggestion(t, author)
	author.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support"}`, http.StatusOK)
	author.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"My own note"}`, http.StatusCreated)
	other.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNotFound)
	author.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNoContent)
	if s := state(sid); s != data.ModerationWithdrawn {
		t.Fatalf("state after an allowed withdrawal: %q", s)
	}
}

// TestAuthorCannotWithdrawAfterOthersSupport: another person's support refuses with 409; once it is
// withdrawn the author may withdraw.
func TestAuthorCannotWithdrawAfterOthersSupport(t *testing.T) {
	t.Parallel()
	author, other, state := withdrawEnv(t)
	sid := newSuggestion(t, author)
	author.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support"}`, http.StatusOK)
	other.do(http.MethodPut, "/v1/signals/support/"+sid, `{"value":"support"}`, http.StatusOK)
	refusedWithdraw(t, author, sid, state)
	other.do(http.MethodDelete, "/v1/signals/support/"+sid, "", http.StatusNoContent)
	author.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNoContent)
}

// TestAuthorCannotWithdrawAfterOthersComment: another person's comment refuses with 409; once it is
// withdrawn the author may withdraw.
func TestAuthorCannotWithdrawAfterOthersComment(t *testing.T) {
	t.Parallel()
	author, other, state := withdrawEnv(t)
	sid := newSuggestion(t, author)
	cm := other.do(http.MethodPost, "/v1/suggestions/"+sid+"/comments", `{"body":"Why not say hours?"}`, http.StatusCreated)
	refusedWithdraw(t, author, sid, state)
	other.do(http.MethodDelete, "/v1/comments/"+str(cm, "id"), "", http.StatusNoContent)
	author.do(http.MethodDelete, "/v1/suggestions/"+sid, "", http.StatusNoContent)
}
