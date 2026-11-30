package contract_test

import "net/http"

// walkthroughExamples are the operations M2-19 added: a comment on a suggested edit (its own thread,
// ts-<suggestion id>) and the ownership call.
func walkthroughExamples() []example {
	const thread = "ts-sg1"
	suggestionComment := `{` + userMetaFields + `,"id":"c3","thread_id":"` + thread +
		`","author_pseudonym":"Quiet Heron","body":"Why not say hours?","day":"2026-11-28",` +
		`"state":"visible","address":"/v1/threads/` + thread + `/comments"}`
	return []example{
		{
			Name: "comment on a suggested edit", Method: http.MethodPost, Path: "/v1/suggestions/sg1/comments", Write: true,
			Header: writeHeaders(),
			Req:    `{"body":"Why not say hours?"}`,
			Status: http.StatusCreated, Resp: suggestionComment,
			RespHeader: map[string]string{"Location": "/v1/threads/" + thread + "/comments"},
		},
		{
			Name: "which of these items are mine", Method: http.MethodPost, Path: "/v1/me/owned", Write: true,
			Header: writeHeaders(),
			Req:    `{"items":[{"kind":"suggestion","id":"sg1"},{"kind":"comment","id":"c3"}]}`,
			Status: http.StatusOK,
			Resp:   `{"items":[{"kind":"suggestion","id":"sg1"}]}`,
		},
	}
}
