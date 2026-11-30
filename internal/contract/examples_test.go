package contract_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/contract"
)

// example is one request and the response a conforming service gives to it.
// A stub answers exactly Resp; the harness checks the request and the
// response against the spec, so an example that departs from the contract
// fails its test. Every operation M2-04 adds needs at least one example whose
// status is 2xx or 3xx (TestEveryNewOperationHasAnExample).
type example struct {
	Name   string
	Method string
	Path   string // concrete path, without the query
	Query  url.Values
	Header http.Header // request headers: Origin and X-CSRF-Token for writes
	Req    string      // JSON request body; empty for none
	Status int
	Resp   string // response body; empty for none
	// RespHeader holds extra response headers, for example Location or Retry-After.
	RespHeader map[string]string
	// Write marks a write-api example: its stub answers Cache-Control
	// private, no-store and no ETag, as write-api must.
	Write bool
}

// writeHeaders are the headers every write carries (Origin and the
// anti-forgery token); the values are fake.
func writeHeaders() http.Header {
	return http.Header{
		"Origin":       {"https://example.test"},
		"X-Csrf-Token": {"csrf-token-1"},
	}
}

// allExamples is every example of the three groups.
func allExamples() []example {
	return slices.Concat(reviewExamples(), accountExamples(), writeExamples())
}

// serve answers each example with its canned response.
func serve(t *testing.T, all []example) *contract.Harness {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		for _, ex := range all {
			if ex.Method != r.Method || ex.Path != r.URL.Path {
				continue
			}
			if r.URL.Query().Encode() != ex.Query.Encode() {
				continue
			}
			writeExample(w, ex)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	h, err := contract.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func writeExample(w http.ResponseWriter, ex example) {
	switch {
	case ex.Resp == "":
	case ex.Status >= http.StatusBadRequest:
		w.Header().Set("Content-Type", "application/problem+json")
	default:
		w.Header().Set("Content-Type", "application/json")
	}
	if ex.Write {
		w.Header().Set("Cache-Control", "private, no-store")
	} else if ex.Status == http.StatusOK {
		w.Header().Set("ETag", `"abc"`)
	}
	for k, v := range ex.RespHeader {
		w.Header().Set(k, v)
	}
	w.WriteHeader(ex.Status)
	_, _ = w.Write([]byte(ex.Resp))
}

func TestExamplesMatchTheSpec(t *testing.T) {
	t.Parallel()
	all := allExamples()
	h := serve(t, all)
	h.HTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, ex := range all {
		t.Run(ex.Method+" "+ex.Path+" "+ex.Name, func(t *testing.T) {
			t.Parallel()
			res, err := h.Do(t.Context(), ex.Method, ex.Path, ex.Query, ex.Header, []byte(ex.Req))
			if err != nil {
				t.Fatalf("contract: %v", err)
			}
			if res.Status != ex.Status {
				t.Fatalf("status %d, want %d", res.Status, ex.Status)
			}
		})
	}
}

func TestEveryNewOperationHasAnExample(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	h := serve(t, allExamples())
	h.HTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	covered := map[string]bool{}
	for _, ex := range allExamples() {
		if ex.Status >= http.StatusBadRequest {
			continue
		}
		res, err := h.Do(t.Context(), ex.Method, ex.Path, ex.Query, ex.Header, []byte(ex.Req))
		if err != nil {
			continue // reported by TestExamplesMatchTheSpec
		}
		covered[res.Method+" "+res.Route] = true
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if !isNewOperation(op.Tags, op.Extensions) {
				continue
			}
			if !covered[method+" "+path] {
				t.Errorf("%s %s (%s) has no passing example", method, path, op.OperationID)
			}
		}
	}
}

// isNewOperation reports whether an operation is one M2-04 added: a write-api
// operation, or a read-api review or counts route.
func isNewOperation(tags []string, ext map[string]any) bool {
	if ext["x-service"] == "write-api" {
		return true
	}
	return slices.Contains(tags, "review") || slices.Contains(tags, "counts")
}
