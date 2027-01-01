package writeapi_test

import (
	"net/http"
	"testing"
)

// TestCommentKeepsExactRange: a comment on part of a block is stored as chosen, and so is a suggested edit
// (M2-22 made comments exact; M2-24 made suggested edits exact too).
func TestCommentKeepsExactRange(t *testing.T) {
	t.Parallel()
	e, store := reviewEnv(t)
	c := newClient(t, e, subjTester)

	// s4 line 1 has nested lines 2 and 3, line 4 has none: lines 1 to 2 are part of the block 1 to 3.
	th := c.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("1", "2")+`,"body":"Part of a block"}`, http.StatusCreated)
	a, _ := th["anchor"].(map[string]any)
	if a["from"] != float64(1) || a["to"] != float64(2) || a["extended"] == true || a["requested_to"] != nil {
		t.Fatalf("anchor of the comment: %v", a)
	}
	got, err := store.GetThread(t.Context(), str(th, "id"))
	if err != nil || got.Anchor.From != 1 || got.Anchor.To != 2 {
		t.Fatalf("stored thread: %+v, %v", got.Anchor, err)
	}
	// A line outside the section is still refused.
	c.do(http.MethodPost, "/v1/threads", `{"anchor":`+anchorAt("1", "99")+`,"body":"Past the end"}`, http.StatusNotFound)

	// A suggested edit on the same lines is kept as chosen too.
	sg := c.do(http.MethodPost, "/v1/suggestions",
		`{"anchor":`+anchorAt("1", "2")+`,"title":"Clearer","replacement":"words","reason":"plain"}`, http.StatusCreated)
	if sa, _ := sg["anchor"].(map[string]any); sa["to"] != float64(2) || sa["extended"] == true {
		t.Fatalf("anchor of the suggested edit: %v", sa)
	}
}
