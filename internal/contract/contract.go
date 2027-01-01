// Package contract validates live HTTP responses against api/openapi.yaml.
// Service tests (M1-10) build a Harness against a running read-api and call
// Get for each route; any response that departs from the spec fails the test.
package contract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	apiv1 "github.com/easterthebunny/pubcommittee/api/v1"
)

// Contract departures reported by checkConventions.
var (
	errWeakETag      = errors.New("200 without a strong ETag")
	errNoRetryAfter  = errors.New("429 without Retry-After")
	errProblemFormat = errors.New("error response is not application/problem+json")
	errCacheable     = errors.New("write-api response is not Cache-Control: private, no-store")
)

// Harness checks responses of one running service against the embedded spec.
type Harness struct {
	// BaseURL is the service root, for example http://127.0.0.1:8080.
	BaseURL string
	// HTTP is the client used for requests; nil means http.DefaultClient.
	HTTP *http.Client

	router routers.Router
}

// Spec returns the embedded OpenAPI document with its server list replaced by
// root, so the router matches paths regardless of the documented servers.
func Spec(root string) (*openapi3.T, error) {
	doc, err := apiv1.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load embedded spec: %w", err)
	}
	doc.Servers = openapi3.Servers{{URL: root}}
	return doc, nil
}

// yamlText decodes a YAML body as its text, because the spec types
// /v1/openapi.yaml as a string; the default decoder would parse it into an
// object and fail the check.
func yamlText(body io.Reader, _ http.Header, _ *openapi3.SchemaRef, _ openapi3filter.EncodingFn) (any, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("read yaml body: %w", err)
	}
	return string(b), nil
}

// New builds a Harness for the service at baseURL.
func New(baseURL string) (*Harness, error) {
	openapi3filter.RegisterBodyDecoder("application/yaml", yamlText)
	baseURL = strings.TrimRight(baseURL, "/")
	doc, err := Spec(baseURL)
	if err != nil {
		return nil, err
	}
	router, err := legacy.NewRouter(doc)
	if err != nil {
		return nil, fmt.Errorf("build router: %w", err)
	}
	return &Harness{BaseURL: baseURL, router: router}, nil
}

// Result is a validated response.
type Result struct {
	Status int
	Header http.Header
	Body   []byte
	// Route is the spec path template the request matched, for example
	// /v1/threads/{id}; Method is the request method.
	Route  string
	Method string
}

// Get requests path (with optional query and extra request headers), then
// validates the status, headers, and body against the spec. The returned
// error names the first departure from the contract.
func (h *Harness) Get(ctx context.Context, path string, query url.Values, hdr http.Header) (Result, error) {
	return h.send(ctx, http.MethodGet, path, query, hdr, nil, false)
}

// Do sends a request with method, validates the request against the spec
// before it leaves (parameters, and a body that must be JSON matching the schema),
// then validates the status, headers, and body of the response. A non-empty
// body is sent as application/json. Authentication is not checked here: the
// harness calls stubs and services that enforce it themselves.
func (h *Harness) Do(
	ctx context.Context, method, path string, query url.Values, hdr http.Header, body []byte,
) (Result, error) {
	return h.send(ctx, method, path, query, hdr, body, true)
}

// send is Do; Get skips the request check so a test can send a malformed
// request on purpose and see the service refuse it.
func (h *Harness) send(
	ctx context.Context, method, path string, query url.Values, hdr http.Header, body []byte, checkReq bool,
) (Result, error) {
	req, err := newRequest(ctx, h.BaseURL, method, path, query, hdr, body)
	if err != nil {
		return Result{}, err
	}
	res := Result{Method: method}
	if checkReq {
		route, err := h.checkRequest(ctx, req, body)
		res.Route = route
		if err != nil {
			return res, err
		}
	}
	client := h.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return res, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", path, err)
	}
	res.Status, res.Header, res.Body = resp.StatusCode, resp.Header, out
	return res, h.validate(ctx, req, resp, out)
}

// newRequest builds the request; a non-empty body is sent as JSON.
func newRequest(
	ctx context.Context, base, method, path string, query url.Values, hdr http.Header, body []byte,
) (*http.Request, error) {
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	if len(body) > 0 {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	maps.Copy(req.Header, hdr)
	if len(body) > 0 && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// checkRequest validates req against the spec and returns the matched route.
func (h *Harness) checkRequest(ctx context.Context, req *http.Request, body []byte) (string, error) {
	route, params, err := h.router.FindRoute(req)
	if err != nil {
		return "", fmt.Errorf("%s %s is not a route in the spec: %w", req.Method, req.URL.Path, err)
	}
	in := &openapi3filter.RequestValidationInput{
		Request:    req,
		PathParams: params,
		Route:      route,
		Options:    &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	if len(body) > 0 {
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	if err := openapi3filter.ValidateRequest(ctx, in); err != nil {
		return route.Path, fmt.Errorf("%s %s request: %w", req.Method, req.URL.Path, err)
	}
	if len(body) > 0 {
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	return route.Path, nil
}

func (h *Harness) validate(ctx context.Context, req *http.Request, resp *http.Response, body []byte) error {
	route, params, err := h.router.FindRoute(req)
	if err != nil {
		return fmt.Errorf("%s is not a route in the spec: %w", req.URL.Path, err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: params,
			Route:      route,
			Options:    &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		},
		Status:  resp.StatusCode,
		Header:  resp.Header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
		return fmt.Errorf("%s %s -> %d: %w", req.Method, req.URL.Path, resp.StatusCode, err)
	}
	writeAPI := route.Operation != nil && route.Operation.Extensions["x-service"] == "write-api"
	return checkConventions(resp, body, writeAPI)
}

// checkConventions enforces rules the schema language cannot: a strong ETag
// on every read-api 200, Cache-Control private, no-store on every write-api
// response, Retry-After on every 429, problem media type on errors.
func checkConventions(resp *http.Response, body []byte, writeAPI bool) error {
	if err := checkCaching(resp, writeAPI); err != nil {
		return err
	}
	if resp.StatusCode == http.StatusTooManyRequests && resp.Header.Get("Retry-After") == "" {
		return errNoRetryAfter
	}
	if resp.StatusCode >= http.StatusBadRequest && len(body) > 0 {
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
			return fmt.Errorf("%w: status %d, content type %q", errProblemFormat, resp.StatusCode, ct)
		}
	}
	return nil
}

func checkCaching(resp *http.Response, writeAPI bool) error {
	if writeAPI {
		if cc := resp.Header.Get("Cache-Control"); cc != "private, no-store" {
			return fmt.Errorf("%w (got %q)", errCacheable, cc)
		}
		return nil
	}
	if resp.StatusCode == http.StatusOK {
		if etag := resp.Header.Get("ETag"); etag == "" || strings.HasPrefix(etag, "W/") {
			return fmt.Errorf("%w (got %q)", errWeakETag, etag)
		}
	}
	return nil
}

// MustGet is Get that fails the test on any contract departure.
func (h *Harness) MustGet(t *testing.T, path string, query url.Values) Result {
	t.Helper()
	res, err := h.Get(t.Context(), path, query, nil)
	if err != nil {
		t.Fatalf("contract: %v", err)
	}
	return res
}

// MustDo is Do that fails the test on any contract departure.
func (h *Harness) MustDo(t *testing.T, method, path string, query url.Values, hdr http.Header, body []byte) Result {
	t.Helper()
	res, err := h.Do(t.Context(), method, path, query, hdr, body)
	if err != nil {
		t.Fatalf("contract: %v", err)
	}
	return res
}
