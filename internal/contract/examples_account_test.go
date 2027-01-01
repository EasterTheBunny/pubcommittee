package contract_test

import (
	"net/http"
	"net/url"
	"slices"
)

// accountExamples1 is part of accountExamples.
func accountExamples1() []example {
	return []example{
		{
			Name:   "start sign-in redirects to the provider",
			Method: http.MethodGet,
			Path:   "/auth/google/start",
			Status: http.StatusFound,
			RespHeader: map[string]string{
				"Location":      "https://accounts.example.test/auth",
				"Cache-Control": "private, no-store",
			},
			Write: true,
		},
		{
			Name:   "callback creates the session and redirects",
			Method: http.MethodGet,
			Path:   "/auth/google/callback",
			Query:  url.Values{"code": {"abc"}, "state": {"xyz"}},
			Status: http.StatusFound,
			RespHeader: map[string]string{
				"Location":   "https://example.test/",
				"Set-Cookie": "session=opaque; HttpOnly; Secure; SameSite=Lax",
			},
			Write: true,
		},
		{
			Name:   "callback with a bad state is refused",
			Method: http.MethodGet,
			Path:   "/auth/facebook/callback",
			Query:  url.Values{"code": {"abc"}, "state": {"bad"}},
			Status: http.StatusForbidden,
			Resp:   `{"type":"/problems/forbidden","title":"Forbidden","status":403}`,
			Write:  true,
		},
		{
			Name:   "sign out ends the session",
			Method: http.MethodPost,
			Path:   "/auth/signout",
			Header: writeHeaders(),
			Status: http.StatusNoContent,
			Write:  true,
		},
		{
			Name:   "signed out session state",
			Method: http.MethodGet,
			Path:   "/v1/me",
			Status: http.StatusOK,
			Resp:   `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","signed_in":false}`,
			Write:  true,
		},
	}
}

// accountExamples2 is part of accountExamples.
func accountExamples2() []example {
	return []example{
		{
			Name:   "set the display name",
			Method: http.MethodPut,
			Path:   "/v1/me",
			Header: writeHeaders(),
			Req:    `{"display_name":"Quiet Heron"}`,
			Status: http.StatusOK,
			Resp:   `{"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"user-written","content_class":"user","signed_in":true,"display_name":"Quiet Heron","tier":0,"status":"active","roles":["steward"],"csrf_token":"csrf-token-1","session_expires_day":"2026-12-28"}`,
			Write:  true,
		},
		{
			Name:   "own signals and markup requests",
			Method: http.MethodGet,
			Path:   "/v1/me/signals",
			Status: http.StatusOK,
			Resp: `{"items":[` +
				`{"item":{"kind":"bill_signal","id":"us-119-hr-4127"},"value":"oppose"},` +
				`{"item":{"kind":"support","id":"sg1"},"value":"support"}` +
				`]}`,
			Write: true,
		},
		{
			Name:   "inbox of updates",
			Method: http.MethodGet,
			Path:   "/v1/me/notifications",
			Status: http.StatusOK,
			Resp: `{"last_read_cursor":"c-0","items":[{` +
				`"version":1,"as_of":"2026-11-28T10:00:00Z","provenance":"source","content_class":"platform",` +
				`"id":"n1","cursor":"c-1","kind":"revision","day":"2026-11-27",` +
				`"address":"/v1/suggestions/sg1","title":"A suggested edit you support has a new revision"` +
				`}]}`,
			Write: true,
		},
		{
			Name:   "move the read cursor",
			Method: http.MethodPost,
			Path:   "/v1/me/notifications/read",
			Header: writeHeaders(),
			Req:    `{"cursor":"c-1"}`,
			Status: http.StatusNoContent,
			Write:  true,
		},
		{
			Name:   "VAPID public key",
			Method: http.MethodGet,
			Path:   "/v1/push/public-key",
			Status: http.StatusOK,
			Resp:   `{"public_key":"BPubKeyExample"}`,
			Write:  true,
		},
	}
}

// accountExamples3 is part of accountExamples.
func accountExamples3() []example {
	return []example{
		{
			Name:   "store a device push subscription",
			Method: http.MethodPut,
			Path:   "/v1/me/push-subscriptions",
			Header: writeHeaders(),
			Req:    `{"endpoint":"https://push.example.test/send/abc","keys":{"p256dh":"p256","auth":"auth"}}`,
			Status: http.StatusOK,
			Resp:   `{"id":"ps1"}`,
			Write:  true,
		},
		{
			Name:   "remove a device push subscription",
			Method: http.MethodDelete,
			Path:   "/v1/me/push-subscriptions/ps1",
			Header: writeHeaders(),
			Status: http.StatusNoContent,
			Write:  true,
		},
		{
			Name:   "inbox without a session is unauthorized",
			Method: http.MethodGet,
			Path:   "/v1/me/notifications",
			Query:  url.Values{"cursor": {"old"}},
			Status: http.StatusUnauthorized,
			Resp:   `{"type":"/problems/unauthorized","title":"Unauthorized","status":401}`,
			Write:  true,
		},
		{
			Name:   "subscription removal refused by the origin barrier",
			Method: http.MethodDelete,
			Path:   "/v1/me/push-subscriptions/ps2",
			Header: writeHeaders(),
			Status: http.StatusForbidden,
			Resp:   `{"type":"/problems/barrier-refused","title":"Forbidden","status":403,"barrier":"origin"}`,
			Write:  true,
		},
		{
			Name:   "public key rate limited",
			Method: http.MethodGet,
			Path:   "/v1/push/public-key",
			Query:  url.Values{"x": {"1"}},
			Status: http.StatusTooManyRequests,
			RespHeader: map[string]string{
				"Retry-After": "5",
			},
			Resp:  `{"type":"/problems/rate-limited","title":"Too Many Requests","status":429}`,
			Write: true,
		},
	}
}

// accountExamples are the contract examples of one route group; see example.
func accountExamples() []example {
	return slices.Concat(accountExamples1(), accountExamples2(), accountExamples3())
}
