package contract_test

import (
	"net/http"
	"net/url"
	"slices"
)

// Shared JSON for the write-api examples. Platform records carry metaFields;
// text people wrote carries userMetaFields.
const (
	metaFields     = `"version": 1, "as_of": "2026-11-28T10:00:00Z", "provenance": "source", "content_class": "platform"`
	userMetaFields = `"version": 1, "as_of": "2026-11-28T10:00:00Z", "provenance": "user-written", "content_class": "user"`

	anchorInputTo6 = `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":5,"to":6}`
	anchorInputTo5 = `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":5,"to":5}`
	anchorRef      = `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":5,"to":6,"address":"/v1/bills/us-119-hr-4127/v/ih/s/s4/l/5-6","fragment":"#s4-l5-6"}`
	anchorRefExt   = `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":5,"to":6,"extended":true,"requested_from":5,"requested_to":5,"address":"/v1/bills/us-119-hr-4127/v/ih/s/s4/l/5-6","fragment":"#s4-l5-6"}`

	commentRoot = `{` + userMetaFields + `,"id":"c1","thread_id":"th1","author_pseudonym":"Quiet Heron","body":"Does this apply to small utilities?","day":"2026-11-27","state":"visible","address":"/v1/threads/th1/comments"}`
	threadTh1   = `{` + metaFields + `,"id":"th1","anchor":` + anchorRef + `,"day":"2026-11-27","state":"visible","reply_count":0,"root":` + commentRoot + `,"address":"/v1/threads/th1"}`

	replyC2 = `{` + userMetaFields + `,"id":"c2","thread_id":"th1","author_pseudonym":"Quiet Heron","body":"Yes, see line 7.","day":"2026-11-27","state":"visible","address":"/v1/threads/th1/comments"}`

	suggestionFields = `"id":"sg1","anchor":` + anchorRefExt + `,"title":"Clarify the utility rule","replacement":"may","reason":"Small utilities are covered.","author_pseudonym":"Quiet Heron","day":"2026-11-27"`
	suggestionRev1   = `{` + userMetaFields + `,` + suggestionFields + `,"status":"open","stale":false,"revision":1,"state":"visible","address":"/v1/suggestions/sg1"}`
	suggestionRev2   = `{` + userMetaFields + `,` + suggestionFields + `,"status":"open","stale":false,"revision":2,"state":"visible","address":"/v1/suggestions/sg1"}`
	revisionRev2     = `{` + userMetaFields + `,"suggestion_id":"sg1","revision":2,"title":"Clarify the utility rule","replacement":"may","reason":"Small utilities are covered.","day":"2026-11-27"}`
	revisionInput    = `{"base_revision":1,"title":"Clarify the utility rule","replacement":"may","reason":"Small utilities are covered."}`
	suggestionInput  = `{"anchor":` + anchorInputTo5 + `,"title":"Clarify the utility rule","replacement":"may","reason":"Small utilities are covered."}`

	// Problem bodies for the error examples.
	problemConflict  = `{"type":"/problems/conflict","title":"Conflict","status":409}`
	problemBarrier   = `{"type":"/problems/barrier-refused","title":"Forbidden","status":403,"barrier":"anti-forgery-token"}`
	problemForbidden = `{"type":"/problems/forbidden","title":"Forbidden","status":403}`
)

// logEntry is a public log entry of one steward or moderator action.
func logEntry(id, kind, subject, reason, actorRole string) string {
	return `{` + metaFields + `,"id":"` + id + `","at":"2026-11-28","kind":"` + kind +
		`","subject":"` + subject + `","reason":"` + reason + `","actor_role":"` + actorRole + `"}`
}

// writeExamples1 is part of writeExamples.
func writeExamples1() []example {
	return []example{
		{
			Name: "create a thread", Method: http.MethodPost, Path: "/v1/threads", Write: true,
			Header: writeHeaders(),
			Req:    `{"anchor":` + anchorInputTo6 + `,"body":"Does this apply to small utilities?"}`,
			Status: http.StatusCreated, Resp: threadTh1,
			RespHeader: map[string]string{"Location": "/v1/threads/th1"},
		},
		{
			Name: "reply to a thread", Method: http.MethodPost, Path: "/v1/threads/th1/comments", Write: true,
			Header: writeHeaders(),
			Req:    `{"body":"Yes, see line 7."}`,
			Status: http.StatusCreated, Resp: replyC2,
			RespHeader: map[string]string{"Location": "/v1/threads/th1/comments/c2"},
		},
		{
			Name: "withdraw own comment", Method: http.MethodDelete, Path: "/v1/comments/c1", Write: true,
			Header: writeHeaders(), Status: http.StatusNoContent,
		},
		{
			Name: "suggest an edit", Method: http.MethodPost, Path: "/v1/suggestions", Write: true,
			Header: writeHeaders(),
			Req:    suggestionInput,
			Status: http.StatusCreated, Resp: suggestionRev1,
			RespHeader: map[string]string{"Location": "/v1/suggestions/sg1"},
		},
		{
			Name: "revise a suggested edit", Method: http.MethodPost, Path: "/v1/suggestions/sg1/revisions", Write: true,
			Header: writeHeaders(),
			Req:    revisionInput,
			Status: http.StatusCreated, Resp: revisionRev2,
			RespHeader: map[string]string{"Location": "/v1/suggestions/sg1/revisions/2"},
		},
		{
			Name: "withdraw a suggested edit", Method: http.MethodDelete, Path: "/v1/suggestions/sg1", Write: true,
			Header: writeHeaders(), Status: http.StatusNoContent,
		},
		{
			Name: "author accepts a wording fix", Method: http.MethodPost, Path: "/v1/suggestions/sg1/wording-fix", Write: true,
			Header: writeHeaders(),
			Req:    `{"decision":"accept"}`,
			Status: http.StatusOK, Resp: suggestionRev2,
		},
		{
			Name: "support an item", Method: http.MethodPut, Path: "/v1/signals/support/sg1", Write: true,
			Header: writeHeaders(),
			Req:    `{"value":"support"}`,
			Status: http.StatusOK,
			Resp:   `{"item":{"kind":"support","id":"sg1"},"value":"support"}`,
		},
	}
}

// writeExamples2 is part of writeExamples.
func writeExamples2() []example {
	return []example{
		{
			Name: "change of value", Method: http.MethodPut, Path: "/v1/signals/bill_signal/us-119-hr-4127", Write: true,
			Header: writeHeaders(),
			Req:    `{"value":"oppose"}`,
			Status: http.StatusOK,
			Resp:   `{"item":{"kind":"bill_signal","id":"us-119-hr-4127"},"value":"oppose"}`,
		},
		{
			Name: "oppose with reasons and rider sections", Method: http.MethodPut, Path: "/v1/signals/bill_signal/us-119-hr-4127", Write: true,
			Header: writeHeaders(),
			Req:    `{"value":"oppose","reasons":["too-complex","unrelated-riders"],"rider_sections":["s4"]}`,
			Status: http.StatusOK,
			Resp:   `{"item":{"kind":"bill_signal","id":"us-119-hr-4127"},"value":"oppose"}`,
		},
		{
			Name: "withdraw a signal", Method: http.MethodDelete, Path: "/v1/signals/support/sg1", Write: true,
			Header: writeHeaders(), Status: http.StatusNoContent,
		},
		{
			Name: "request markup with a private reason", Method: http.MethodPut, Path: "/v1/markup-requests/us-119-hr-4127", Write: true,
			Header: writeHeaders(),
			Req:    `{"reason":"My district is affected."}`,
			Status: http.StatusOK,
			Resp:   `{"item":{"kind":"markup_request","id":"us-119-hr-4127"},"value":"support"}`,
		},
		{
			Name: "request markup without a body", Method: http.MethodPut, Path: "/v1/markup-requests/us-119-hr-4128", Write: true,
			Header: writeHeaders(),
			Status: http.StatusOK,
			Resp:   `{"item":{"kind":"markup_request","id":"us-119-hr-4128"},"value":"support"}`,
		},
		{
			Name: "withdraw a markup request", Method: http.MethodDelete, Path: "/v1/markup-requests/us-119-hr-4127", Write: true,
			Header: writeHeaders(), Status: http.StatusNoContent,
		},
		{
			Name: "flag a comment", Method: http.MethodPost, Path: "/v1/flags", Write: true,
			Header:     writeHeaders(),
			Req:        `{"target":"comment/c1","rule":"personal-attack"}`,
			Status:     http.StatusCreated,
			Resp:       `{"id":"f1","target":"comment/c1","rule":"personal-attack","state":"open"}`,
			RespHeader: map[string]string{"Location": "/v1/flags/f1"},
		},
		{
			Name: "steward marks a suggestion well formed", Method: http.MethodPost, Path: "/v1/steward/suggestions/sg1/actions", Write: true,
			Header: writeHeaders(),
			Req:    `{"action":"mark-well-formed"}`,
			Status: http.StatusOK,
			Resp:   logEntry("l1", "steward-action", "suggestion/sg1", "Marked well formed.", "steward-2"),
		},
	}
}

// writeExamples3 is part of writeExamples.
func writeExamples3() []example {
	return []example{
		{
			Name: "steward offers a wording fix", Method: http.MethodPost, Path: "/v1/steward/suggestions/sg2/actions", Write: true,
			Header: writeHeaders(),
			Req:    `{"action":"offer-wording-fix","wording_fix":{"replacement":"may"}}`,
			Status: http.StatusOK,
			Resp:   logEntry("l2", "steward-action", "suggestion/sg2", "Offered a wording fix.", "steward-2"),
		},
		{
			Name: "moderator lists open flags", Method: http.MethodGet, Path: "/v1/moderator/flags", Write: true,
			Query:  url.Values{"state": {"open"}},
			Status: http.StatusOK,
			Resp:   `{"items":[{"id":"f1","target":"comment/c1","rule":"personal-attack","day":"2026-11-27","state":"open"}]}`,
		},
		{
			Name: "moderator dismisses a flag", Method: http.MethodPost, Path: "/v1/moderator/flags/f1/dismissal", Write: true,
			Header: writeHeaders(),
			Req:    `{"reason":"No rule broken."}`,
			Status: http.StatusOK,
			Resp:   logEntry("l3", "dismissal", "comment/c1", "No rule broken.", "moderator-3"),
		},
		{
			Name: "moderator removes an item", Method: http.MethodPost, Path: "/v1/moderator/removals", Write: true,
			Header: writeHeaders(),
			Req:    `{"target":"comment/c2","rule":"personal-attack","flag_id":"f2"}`,
			Status: http.StatusOK,
			Resp:   logEntry("l4", "moderation", "comment/c2", "Breaks personal-attack.", "moderator-3"),
		},
		{
			Name: "moderator suspends an author", Method: http.MethodPost, Path: "/v1/moderator/suspensions", Write: true,
			Header: writeHeaders(),
			Req:    `{"target":"comment/c3","rule":"automated-submission","reason":"Bulk identical text."}`,
			Status: http.StatusOK,
			Resp:   logEntry("l5", "moderation", "comment/c3", "Bulk identical text.", "moderator-3"),
		},
		{
			Name: "thread was removed", Method: http.MethodPost, Path: "/v1/threads/th9/comments", Write: true,
			Header: writeHeaders(),
			Req:    `{"body":"x"}`,
			Status: http.StatusConflict, Resp: problemConflict,
		},
		{
			Name: "review of the bill is closed", Method: http.MethodPut, Path: "/v1/signals/bill_signal/us-119-hr-9999", Write: true,
			Header: writeHeaders(),
			Req:    `{"value":"support"}`,
			Status: http.StatusConflict, Resp: problemConflict,
		},
	}
}

// writeExamples5 is part of writeExamples: the round 4 routes (M2-24).
func writeExamples5() []example {
	return []example{
		{
			Name: "the author reads the offered wording", Method: http.MethodGet, Path: "/v1/suggestions/sg1/wording-fix", Write: true,
			Status: http.StatusOK,
			Resp: `{` + userMetaFields + `,"base_revision":1,"title":"Clearer","replacement":"may","reason":"Small utilities are covered.",` +
				`"day":"2026-11-28"}`,
		},
		{
			Name: "moderator lists their own actions", Method: http.MethodGet, Path: "/v1/moderator/actions", Write: true,
			Status: http.StatusOK,
			Resp: `{"items":[{"id":"m1","kind":"removal","target":"comment/c2","rule":"personal-attack",` +
				`"at":"2026-11-28T10:00:00Z","undoable":true,"undo_until":"2026-11-29T10:00:00Z","undone":false}]}`,
		},
		{
			Name: "moderator undoes their own removal", Method: http.MethodPost, Path: "/v1/moderator/actions/m1/undo", Write: true,
			Header: writeHeaders(),
			Req:    `{"reason":"Removed by mistake."}`,
			Status: http.StatusOK,
			Resp:   logEntry("l6", "moderation", "comment/c2", "Removed by mistake.", "moderator-3"),
		},
	}
}

// writeExamples4 is part of writeExamples.
func writeExamples4() []example {
	return []example{
		{
			Name: "bill is not eligible for markup", Method: http.MethodPut, Path: "/v1/markup-requests/us-119-hr-5000", Write: true,
			Header: writeHeaders(),
			Status: http.StatusConflict, Resp: problemConflict,
		},
		{
			Name: "stale base revision", Method: http.MethodPost, Path: "/v1/suggestions/sg9/revisions", Write: true,
			Header: writeHeaders(),
			Req:    revisionInput,
			Status: http.StatusConflict, Resp: problemConflict,
		},
		{
			Name: "missing anti-forgery barrier", Method: http.MethodPost, Path: "/v1/threads/th8/comments", Write: true,
			Header: writeHeaders(),
			Req:    `{"body":"x"}`,
			Status: http.StatusForbidden, Resp: problemBarrier,
		},
		{
			Name: "steward role required", Method: http.MethodPost, Path: "/v1/steward/suggestions/sg3/actions", Write: true,
			Header: writeHeaders(),
			Req:    `{"action":"flag-changed"}`,
			Status: http.StatusForbidden, Resp: problemForbidden,
		},
	}
}

// writeExamples are the contract examples of one route group; see example.
func writeExamples() []example {
	return slices.Concat(writeExamples1(), writeExamples2(), writeExamples3(), writeExamples4(), writeExamples5(), walkthroughExamples())
}
