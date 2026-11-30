package contract_test

import (
	"net/http"
	"net/url"
	"slices"
)

// anchorS4L5 is the AnchorRef of the review items on lines 5 and 6 of section s4.
const anchorS4L5 = `{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":5,"to":6,"address":"/v1/bills/us-119-hr-4127/v/ih/s/s4/l/5-6","fragment":"#s4-l5-6"}`

// reviewSuggestion is the suggested edit sg1 at its latest revision.
const reviewSuggestion = `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","id":"sg1","anchor":` + anchorS4L5 + `,"title":"Exempt small utilities from the fee","replacement":"Small utilities with fewer than 500 customers are exempt from the fee.","reason":"The fee would close small utilities that serve rural towns.","author_pseudonym":"Quiet Heron","day":"2026-11-26","status":"open","stale":true,"steward_review":"well-formed","revision":2,"state":"visible","address":"/v1/suggestions/sg1"}`

// reviewThread is the thread th1 with its root comment c1.
const reviewThread = `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","id":"th1","anchor":` + anchorS4L5 + `,"day":"2026-11-27","state":"visible","reply_count":1,"root":{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","id":"c1","thread_id":"th1","author_pseudonym":"Quiet Heron","body":"Does this apply to small utilities?","day":"2026-11-27","state":"visible","address":"/v1/threads/th1/comments"},"address":"/v1/threads/th1"}`

// reviewExamples1 is part of reviewExamples.
func reviewExamples1() []example {
	return []example{
		{
			Name:   "review index with links",
			Method: http.MethodGet,
			Path:   "/v1/bills/us-119-hr-4127/v/ih/review",
			Status: http.StatusOK,
			Resp: `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","bill":"us-119-hr-4127","code":"ih","review_state":"open","links":[` +
				`{"rel":"threads","href":"/v1/bills/us-119-hr-4127/v/ih/threads","title":"Line-comment threads"},` +
				`{"rel":"suggestions","href":"/v1/bills/us-119-hr-4127/v/ih/suggestions","title":"Suggested edits"}]}`,
		},
		{
			Name:   "threads of one version",
			Method: http.MethodGet,
			Path:   "/v1/bills/us-119-hr-4127/v/ih/threads",
			Status: http.StatusOK,
			Resp:   `{"items":[` + reviewThread + `]}`,
		},
		{
			Name:   "threads on one line with none found",
			Method: http.MethodGet,
			Path:   "/v1/bills/us-119-hr-4127/v/ih/threads",
			Query:  url.Values{"section": {"s4"}, "line": {"5"}},
			Status: http.StatusOK,
			Resp:   `{"items":[]}`,
		},
		{
			Name:   "open suggested edits of one version",
			Method: http.MethodGet,
			Path:   "/v1/bills/us-119-hr-4127/v/ih/suggestions",
			Query:  url.Values{"status": {"open"}},
			Status: http.StatusOK,
			Resp:   `{"items":[` + reviewSuggestion + `]}`,
		},
		{
			Name:   "declined suggested edit with removed state",
			Method: http.MethodGet,
			Path:   "/v1/bills/us-119-hr-4127/v/ih/suggestions",
			Query:  url.Values{"status": {"declined"}},
			Status: http.StatusOK,
			Resp: `{"items":[{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","id":"sg2",` +
				`"anchor":{"bill":"us-119-hr-4127","code":"ih","section":"s4","from":7,"to":7,"address":"/v1/bills/us-119-hr-4127/v/ih/s/s4/l/7","fragment":"#s4-l7"},` +
				`"author_pseudonym":"Brisk Otter","day":"2026-11-25","status":"declined","stale":false,"revision":1,"state":"removed","address":"/v1/suggestions/sg2"}]}`,
		},
		{
			Name:   "one thread with its root comment",
			Method: http.MethodGet,
			Path:   "/v1/threads/th1",
			Status: http.StatusOK,
			Resp:   reviewThread,
		},
	}
}

// reviewExamples2 is part of reviewExamples.
func reviewExamples2() []example {
	return []example{
		{
			Name:   "comments of one thread",
			Method: http.MethodGet,
			Path:   "/v1/threads/th1/comments",
			Status: http.StatusOK,
			Resp: `{"items":[` +
				`{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","id":"c1","thread_id":"th1","author_pseudonym":"Quiet Heron","body":"Does this apply to small utilities?","day":"2026-11-27","state":"visible","address":"/v1/threads/th1/comments"},` +
				`{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","id":"c2","thread_id":"th1","author_pseudonym":"Brisk Otter","day":"2026-11-27","state":"withdrawn","address":"/v1/threads/th1/comments"}]}`,
		},
		{
			Name:   "one suggested edit at its latest revision",
			Method: http.MethodGet,
			Path:   "/v1/suggestions/sg1",
			Status: http.StatusOK,
			Resp:   reviewSuggestion,
		},
		{
			Name:   "revisions of one suggested edit",
			Method: http.MethodGet,
			Path:   "/v1/suggestions/sg1/revisions",
			Status: http.StatusOK,
			Resp: `{"items":[` +
				`{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","suggestion_id":"sg1","revision":1,"title":"Exempt utilities from the fee","replacement":"Utilities are exempt from the fee.","reason":"Small utilities serve rural towns.","day":"2026-11-26"},` +
				`{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","suggestion_id":"sg1","revision":2,"title":"Exempt small utilities from the fee","replacement":"Small utilities with fewer than 500 customers are exempt from the fee.","reason":"The fee would close small utilities that serve rural towns.","day":"2026-11-27"}]}`,
		},
		{
			Name:   "published counts of one bill",
			Method: http.MethodGet,
			Path:   "/v1/snapshots/bills/us-119-hr-4127",
			Status: http.StatusOK,
			Resp: `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","bill":"us-119-hr-4127","batch":"2026-11-28T10:00:00Z","threshold":5,` +
				`"reviewers":{"published":48,"suppressed":false},"items":[` +
				`{"item":{"kind":"bill_signal","id":"us-119-hr-4127"},"batch":"2026-11-28T10:00:00Z","suppressed":false,"published":12,"share_bp":2500},` +
				`{"item":{"kind":"bill_signal","id":"us-119-hr-4127:reviewers"},"batch":"2026-11-28T10:00:00Z","suppressed":false,"published":48},` +
				`{"item":{"kind":"support","id":"sg1"},"batch":"2026-11-28T10:00:00Z","suppressed":true,"fewer_than":5}]}`,
		},
		{
			Name:   "published count of one item",
			Method: http.MethodGet,
			Path:   "/v1/snapshots/items/support/sg1",
			Status: http.StatusOK,
			Resp:   `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","item":{"kind":"support","id":"sg1"},"batch":"2026-11-28T10:00:00Z","suppressed":true,"fewer_than":5}`,
		},
	}
}

// reviewExamples3 is part of reviewExamples.
func reviewExamples3() []example {
	return []example{
		{
			Name:   "brief data of one bill",
			Method: http.MethodGet,
			Path:   "/v1/briefs/us-119-hr-4127",
			Status: http.StatusOK,
			Resp: `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","bill":"us-119-hr-4127","code":"ih","review_state":"open","batch":"2026-11-28T10:00:00Z","threshold":5,` +
				`"reviewers":{"published":48,"suppressed":false},` +
				`"bill_signal":{"support":{"published":12,"suppressed":false,"share_bp":2500},"oppose":{"suppressed":true,"fewer_than":5}},` +
				`"oppose_reasons":[{"reason":"too-complex","count":{"published":6,"suppressed":false,"share_bp":5000}},` +
				`{"reason":"unrelated-riders","count":{"suppressed":true,"fewer_than":5}},` +
				`{"reason":"disagree-with-policy","count":{"published":9,"suppressed":false,"share_bp":7500}}],` +
				`"rider_sections":[{"section_id":"s4","heading":{"text":"Fee limits","content_class":"official"},"tags":{"published":3,"suppressed":false,"share_bp":2500}}],` +
				`"suggestions":[{"suggestion_id":"sg1","address":"/v1/suggestions/sg1","anchor":` + anchorS4L5 + `,` +
				`"short_form":{"text":"Section 4, lines 5 to 6: fee exemption for small utilities","content_class":"platform"},` +
				`"bill_text":{"text":"Fees apply to all utilities.","content_class":"official"},` +
				`"replacement":{"text":"Small utilities with fewer than 500 customers are exempt from the fee.","content_class":"user","author_pseudonym":"Quiet Heron","address":"/v1/suggestions/sg1"},` +
				`"reason":{"text":"The fee would close small utilities that serve rural towns.","content_class":"user","author_pseudonym":"Quiet Heron","address":"/v1/suggestions/sg1"},` +
				`"top_concern":{"text":"Rural service would suffer.","content_class":"user","author_pseudonym":"Brisk Otter","address":"/v1/threads/th1"},` +
				`"support":{"published":12,"suppressed":false},"steward_review":"well-formed","status":"open"}],` +
				`"disclosure":{"text":"Counts cover the people who chose to track this bill.","content_class":"platform"}}`,
		},
		{
			Name:   "moderation log for one item",
			Method: http.MethodGet,
			Path:   "/v1/moderation-log",
			Query:  url.Values{"subject": {"comment/c1"}},
			Status: http.StatusOK,
			Resp:   `{"items":[{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform","id":"log-1","at":"2026-11-27","kind":"moderation","subject":"comment/c1","reason":"Removed under rule personal-attack.","actor_role":"moderator-1"}]}`,
		},
		{
			Name:   "unknown thread",
			Method: http.MethodGet,
			Path:   "/v1/threads/nothere",
			Status: http.StatusNotFound,
			Resp:   `{"type":"/problems/not-found","title":"Not Found","status":404}`,
		},
		{
			Name:       "suggested edit rate limited",
			Method:     http.MethodGet,
			Path:       "/v1/suggestions/sg2",
			Status:     http.StatusTooManyRequests,
			RespHeader: map[string]string{"Retry-After": "3"},
			Resp:       `{"type":"/problems/rate-limited","title":"Too Many Requests","status":429}`,
		},
	}
}

// reviewExamples are the contract examples of one route group; see example.
func reviewExamples() []example {
	return slices.Concat(reviewExamples1(), reviewExamples2(), reviewExamples3())
}
