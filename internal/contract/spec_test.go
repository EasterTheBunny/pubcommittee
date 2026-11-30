package contract_test

import (
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/easterthebunny/pubcommittee/internal/contract"
)

var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

const (
	serviceWrite = "write-api"
	cacheNever   = "never"
	userClass    = "user"
)

// textProps are property names that hold prose; a schema with one must either
// carry a content class (x-carries-text), inherit it (x-inherits-meta), or be
// a request body that declares the class the server stamps (x-input).
func textProps() []string {
	return []string{
		"text", "title", "headline", "what_changes", "why_it_matters", "reason",
		"notice", "rules", "heading", "exclusion_reason",
		"body", "replacement", "display_name", "short_form",
	}
}

// summaryProps are property names that are summary or preview fields: they
// carry only official or platform text, never user text (design/10).
func summaryProps() []string {
	return []string{"summary", "preview", "headline", "short_form", "snippet", "excerpt", "one_line", "card_title"}
}

// flatten returns every property and required name of s, following allOf.
func flatten(s *openapi3.Schema) (props map[string]*openapi3.SchemaRef, required map[string]bool) {
	props = map[string]*openapi3.SchemaRef{}
	required = map[string]bool{}
	var walk func(*openapi3.Schema)
	walk = func(s *openapi3.Schema) {
		maps.Copy(props, s.Properties)
		for _, r := range s.Required {
			required[r] = true
		}
		for _, sub := range s.AllOf {
			walk(sub.Value)
		}
	}
	walk(s)
	return props, required
}

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := contract.Spec("http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func hasExt(s *openapi3.Schema, key string) bool {
	v, ok := s.Extensions[key]
	return ok && v == true
}

// carriesText reports x-carries-text on s or any allOf member.
func carriesText(s *openapi3.Schema) bool {
	if hasExt(s, "x-carries-text") {
		return true
	}
	return slices.ContainsFunc(s.AllOf, func(sub *openapi3.SchemaRef) bool { return carriesText(sub.Value) })
}

// allowsUser reports whether the content_class of s (through allOf) can be user.
func allowsUser(s *openapi3.Schema) bool {
	props, _ := flatten(s)
	cc, ok := props["content_class"]
	return ok && slices.Contains(cc.Value.Enum, any(userClass))
}

func TestEveryTextSchemaDeclaresContentClass(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for name, ref := range doc.Components.Schemas {
		checkTextSchema(t, name, ref.Value)
	}
}

func checkTextSchema(t *testing.T, name string, s *openapi3.Schema) {
	t.Helper()
	props, required := flatten(s)
	carries := carriesText(s)
	inherits := hasExt(s, "x-inherits-meta") || s.Extensions["x-exempt-content-class"] != nil
	hasText := slices.ContainsFunc(textProps(), func(p string) bool { _, ok := props[p]; return ok })
	if hasInput(s) {
		class := s.Extensions["x-content-class"]
		if class != userClass && class != "platform" {
			t.Errorf("request schema %s must declare x-content-class user or platform, has %v", name, class)
		}
		return
	}
	if hasText && !carries && !inherits {
		t.Errorf("schema %s has a text property but neither x-carries-text nor x-inherits-meta", name)
	}
	if carries {
		checkRecordMeta(t, name, required)
	}
}

// checkRecordMeta holds a record that carries text to the provenance fields.
func checkRecordMeta(t *testing.T, name string, required map[string]bool) {
	t.Helper()
	if !required["content_class"] {
		t.Errorf("schema %s carries text but does not require content_class", name)
	}
	if slices.Contains([]string{"ClassedText", "AsAmendedPreview", "Statement", "UserText", "StewardNote"}, name) {
		return
	}
	for _, f := range []string{"version", "as_of", "provenance"} {
		if !required[f] {
			t.Errorf("record schema %s does not require %s", name, f)
		}
	}
}

func hasInput(s *openapi3.Schema) bool { return hasExt(s, "x-input") }

func TestSummaryClassesExcludeUser(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for _, v := range doc.Components.Schemas["TrustedContentClass"].Value.Enum {
		if v == userClass {
			t.Fatal("TrustedContentClass allows user text")
		}
	}
	meta := doc.Components.Schemas["Meta"].Value.Properties["content_class"]
	if meta.Ref != "#/components/schemas/TrustedContentClass" {
		t.Fatalf("Meta.content_class refers to %q, want TrustedContentClass", meta.Ref)
	}
	um := doc.Components.Schemas["UserMeta"].Value.Properties["content_class"]
	if um.Ref != "#/components/schemas/UserContentClass" || len(um.Value.Enum) != 1 || um.Value.Enum[0] != userClass {
		t.Fatalf("UserMeta.content_class must be exactly user, got %q %v", um.Ref, um.Value.Enum)
	}
}

// TestSummaryFieldsNeverAllowUser fails when a summary or preview field can
// hold user text: the field's owner is a user record, or the field is itself
// user-classed or a UserText quotation.
func TestSummaryFieldsNeverAllowUser(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	userSchemas := map[string]bool{}
	for name, ref := range doc.Components.Schemas {
		if allowsUser(ref.Value) {
			userSchemas[name] = true
		}
	}
	for _, want := range []string{"Comment", "Suggestion", "SuggestionRevision", "Me", "UserMeta", "UserText"} {
		if !userSchemas[want] {
			t.Errorf("%s should be a user-class schema", want)
		}
	}
	for name, ref := range doc.Components.Schemas {
		checkSummaryFields(t, name, ref.Value, userSchemas)
	}
}

func checkSummaryFields(t *testing.T, name string, s *openapi3.Schema, userSchemas map[string]bool) {
	t.Helper()
	props, _ := flatten(s)
	for _, field := range summaryProps() {
		p, ok := props[field]
		if !ok {
			continue
		}
		if userSchemas[name] {
			t.Errorf("schema %s is user-class and has summary field %s", name, field)
		}
		if userSchemas[strings.TrimPrefix(p.Ref, "#/components/schemas/")] || allowsUser(p.Value) {
			t.Errorf("summary field %s.%s allows user text", name, field)
		}
	}
}

func TestPathsAndOperations(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	ids := map[string]string{}
	for path, item := range doc.Paths.Map() {
		checkPath(t, path, item)
		for method, op := range item.Operations() {
			if prev, dup := ids[op.OperationID]; dup {
				t.Errorf("operationId %s is used by %s and %s %s", op.OperationID, prev, method, path)
			}
			ids[op.OperationID] = method + " " + path
			service := serviceOf(op)
			if service != "read-api" && service != serviceWrite {
				t.Errorf("%s %s has x-service %q", method, path, service)
			}
			for _, p := range slices.Concat(item.Parameters, op.Parameters) {
				checkParam(t, method+" "+path, p.Value)
			}
			if service == serviceWrite {
				checkWriteOperation(t, method, path, op)
			} else {
				checkReadOperation(t, method, path, op)
			}
		}
	}
}

func serviceOf(op *openapi3.Operation) string {
	if s, ok := op.Extensions["x-service"].(string); ok {
		return s
	}
	return "read-api"
}

func checkPath(t *testing.T, path string, _ *openapi3.PathItem) {
	t.Helper()
	if !strings.HasPrefix(path, "/v1") && !strings.HasPrefix(path, "/auth/") {
		t.Errorf("path %s is outside /v1 and /auth", path)
	}
	lower := strings.ToLower(path)
	for _, banned := range []string{"author", "account", "pseudonym", "reporter", "user"} {
		if strings.Contains(lower, banned) {
			t.Errorf("path %s addresses %ss", path, banned)
		}
	}
}

func checkReadOperation(t *testing.T, method, path string, op *openapi3.Operation) {
	t.Helper()
	if method != http.MethodGet {
		t.Errorf("%s %s: read-api serves GET only", method, path)
		return
	}
	if strings.HasPrefix(path, "/auth/") {
		t.Errorf("GET %s: sign-in routes belong to write-api", path)
	}
	checkResponses(t, path, op)
	switch op.Extensions["x-cache"] {
	case "immutable", "short", "batch":
	default:
		t.Errorf("GET %s has x-cache %v; read-api routes use immutable, short, or batch", path, op.Extensions["x-cache"])
	}
}

func checkResponses(t *testing.T, path string, op *openapi3.Operation) {
	t.Helper()
	for _, code := range []string{"200", "304", "429", "503"} {
		if op.Responses.Value(code) == nil {
			t.Errorf("GET %s lacks a %s response", path, code)
		}
	}
	if ok := op.Responses.Value("200"); ok != nil {
		if _, has := ok.Value.Headers["ETag"]; !has {
			t.Errorf("GET %s 200 does not document ETag", path)
		}
	}
}

// checkWriteOperation holds write-api operations to the barrier rules: never
// cacheable, session cookie, Origin and anti-forgery headers on every
// state-changing call, JSON bodies only, and the error problems.
func checkWriteOperation(t *testing.T, method, path string, op *openapi3.Operation) {
	t.Helper()
	where := method + " " + path
	if op.Extensions["x-cache"] != cacheNever {
		t.Errorf("%s: write-api operations have x-cache never, got %v", where, op.Extensions["x-cache"])
	}
	for _, code := range []string{"429", "503"} {
		if op.Responses.Value(code) == nil {
			t.Errorf("%s lacks a %s response", where, code)
		}
	}
	if op.Responses.Value("304") != nil {
		t.Errorf("%s answers 304; write-api responses are never cached", where)
	}
	checkWriteResponses(t, where, op)
	if method != http.MethodGet {
		checkStateChange(t, where, op)
	}
	checkRoles(t, where, op)
}

func checkWriteResponses(t *testing.T, where string, op *openapi3.Operation) {
	t.Helper()
	for code, resp := range op.Responses.Map() {
		if !strings.HasPrefix(code, "2") && !strings.HasPrefix(code, "3") {
			continue
		}
		if h := resp.Value.Headers["Cache-Control"]; h == nil || h.Ref != "#/components/headers/NoStore" {
			t.Errorf("%s %s does not document Cache-Control: private, no-store", where, code)
		}
		if _, has := resp.Value.Headers["ETag"]; has {
			t.Errorf("%s %s documents an ETag; write-api responses are never cached", where, code)
		}
		checkNoTotals(t, where, resp.Value)
	}
}

// checkNoTotals fails when a write response carries a count: no write reveals
// a current total (design/03, M2-07).
func checkNoTotals(t *testing.T, where string, resp *openapi3.Response) {
	t.Helper()
	for _, mt := range resp.Content {
		if mt.Schema == nil {
			continue
		}
		props, _ := flatten(mt.Schema.Value)
		for _, bad := range []string{"published", "suppressed", "fewer_than", "count", "total", "support_count", "oppose_count"} {
			if _, has := props[bad]; has {
				t.Errorf("%s response carries %s: a write must not reveal a count", where, bad)
			}
		}
	}
}

func checkStateChange(t *testing.T, where string, op *openapi3.Operation) {
	t.Helper()
	names := map[string]bool{}
	for _, p := range op.Parameters {
		names[p.Ref] = true
	}
	for _, ref := range []string{"#/components/parameters/OriginHeader", "#/components/parameters/CsrfHeader"} {
		if !names[ref] {
			t.Errorf("%s does not require %s", where, ref)
		}
	}
	if op.Security == nil || !slices.ContainsFunc(*op.Security, func(r openapi3.SecurityRequirement) bool {
		_, ok := r["sessionCookie"]
		return ok
	}) {
		t.Errorf("%s does not require the session cookie", where)
	}
	for _, code := range []string{"401", "403"} {
		if op.Responses.Value(code) == nil {
			t.Errorf("%s lacks a %s response", where, code)
		}
	}
	if op.RequestBody != nil {
		checkRequestBody(t, where, op)
	}
}

func checkRequestBody(t *testing.T, where string, op *openapi3.Operation) {
	t.Helper()
	for ctype := range op.RequestBody.Value.Content {
		if ctype != "application/json" {
			t.Errorf("%s accepts %s; writes take JSON only", where, ctype)
		}
	}
	if op.Responses.Value("415") == nil {
		t.Errorf("%s lacks a 415 response", where)
	}
	if op.RequestBody.Value.Required && op.Responses.Value("400") == nil {
		t.Errorf("%s lacks a 400 response", where)
	}
}

func checkRoles(t *testing.T, where string, op *openapi3.Operation) {
	t.Helper()
	roles, ok := op.Extensions["x-roles"].([]any)
	if !ok {
		return
	}
	for _, r := range roles {
		if !slices.Contains([]any{"steward", "moderator", "office"}, r) {
			t.Errorf("%s names unknown role %v", where, r)
		}
	}
	if op.Responses.Value("403") == nil {
		t.Errorf("%s needs a role but lacks a 403 response", where)
	}
}

func checkParam(t *testing.T, where string, p *openapi3.Parameter) {
	t.Helper()
	lower := strings.ToLower(p.Name)
	for _, banned := range []string{"author", "account", "pseudonym", "reporter", "user"} {
		if strings.Contains(lower, banned) {
			t.Errorf("%s filters or addresses by %s via %s", where, banned, p.Name)
		}
	}
}

func TestSnakeCaseProperties(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for name, ref := range doc.Components.Schemas {
		props, _ := flatten(ref.Value)
		for p := range props {
			if !snakeCase.MatchString(p) {
				t.Errorf("schema %s property %q is not snake_case", name, p)
			}
		}
	}
}

func TestProblemTypes(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	enum := doc.Components.Schemas["Problem"].Value.Properties["type"].Value.Enum
	want := []string{
		"not-found", "conflict", "invalid", "rate-limited", "unavailable",
		"unauthorized", "forbidden", "barrier-refused",
	}
	if len(enum) != len(want) {
		t.Fatalf("problem types %v, want %v", enum, want)
	}
	for _, w := range want {
		if !slices.Contains(enum, any("/problems/"+w)) {
			t.Errorf("problem type /problems/%s missing", w)
		}
	}
}

// TestNoAccountOrKeyFields fails when any schema exposes an account id, a
// keyed hash, or a timestamp finer than a day on a review item or signal.
func TestNoAccountOrKeyFields(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for name, ref := range doc.Components.Schemas {
		props, _ := flatten(ref.Value)
		for p := range props {
			if forbiddenField(p) {
				t.Errorf("schema %s has property %s: no account id, keyed hash, or exact time", name, p)
			}
		}
	}
	for _, name := range []string{
		"Comment", "Thread", "Suggestion", "SuggestionRevision", "MySignalEntry", "SignalReceipt",
		"Flag", "FlagReceipt", "Notification", "Me",
	} {
		props, _ := flatten(doc.Components.Schemas[name].Value)
		for p, ref := range props {
			if p != "as_of" && ref.Value.Format == "date-time" {
				t.Errorf("schema %s property %s is a time of day; public timestamps are days", name, p)
			}
		}
	}
}

func forbiddenField(p string) bool {
	if p == "account_id" || p == "updated_at" || strings.HasPrefix(p, "created") {
		return true
	}
	return strings.HasSuffix(p, "_key") && p != "public_key"
}

func TestEveryM1RoutePresent(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for _, p := range []string{
		"/v1", "/v1/openapi.yaml", "/v1/bills", "/v1/bills/{bill}", "/v1/bills/{bill}/v/{version}",
		"/v1/bills/{bill}/v/{version}/s/{section}", "/v1/bills/{bill}/v/{version}/s/{section}/l/{range}",
		"/v1/bills/{bill}/s/{section}", "/v1/bills/{bill}/s/{section}/l/{range}",
		"/v1/bills/{bill}/v/{version}/explanations", "/v1/bills/{bill}/v/{version}/summary",
		"/v1/bills/{bill}/v/{version}/changes", "/v1/bills/{bill}/v/{version}/citations",
		"/v1/bills/{bill}/v/{version}/citations/unresolved", "/v1/bills/{bill}/v/{version}/compare/{other}",
		"/v1/selection-policy", "/v1/selection-policy/{version}", "/v1/moderation-log",
		"/v1/feed", "/v1/exports", "/v1/exports/{export}",
	} {
		item := doc.Paths.Value(p)
		if item == nil {
			t.Errorf("route %s missing from the spec", p)
			continue
		}
		if item.Get == nil || serviceOf(item.Get) != "read-api" {
			t.Errorf("route %s lost its read-api GET", p)
		}
	}
}

func TestEveryM2RoutePresent(t *testing.T) {
	t.Parallel()
	doc := loadSpec(t)
	for route, methods := range map[string][]string{
		"/v1/bills/{bill}/v/{version}/review":      {http.MethodGet},
		"/v1/bills/{bill}/v/{version}/threads":     {http.MethodGet},
		"/v1/bills/{bill}/v/{version}/suggestions": {http.MethodGet},
		"/v1/threads":                          {http.MethodPost},
		"/v1/threads/{id}":                     {http.MethodGet},
		"/v1/threads/{id}/comments":            {http.MethodGet, http.MethodPost},
		"/v1/comments/{id}":                    {http.MethodDelete},
		"/v1/suggestions":                      {http.MethodPost},
		"/v1/suggestions/{id}":                 {http.MethodGet, http.MethodDelete},
		"/v1/suggestions/{id}/revisions":       {http.MethodGet, http.MethodPost},
		"/v1/signals/{kind}/{id}":              {http.MethodPut, http.MethodDelete},
		"/v1/markup-requests/{bill}":           {http.MethodPut, http.MethodDelete},
		"/v1/snapshots/bills/{bill}":           {http.MethodGet},
		"/v1/snapshots/items/{kind}/{id}":      {http.MethodGet},
		"/v1/briefs/{bill}":                    {http.MethodGet},
		"/v1/flags":                            {http.MethodPost},
		"/v1/me":                               {http.MethodGet, http.MethodPut},
		"/v1/me/signals":                       {http.MethodGet},
		"/v1/me/notifications":                 {http.MethodGet},
		"/v1/me/notifications/read":            {http.MethodPost},
		"/v1/me/push-subscriptions":            {http.MethodPut},
		"/v1/me/push-subscriptions/{id}":       {http.MethodDelete},
		"/v1/push/public-key":                  {http.MethodGet},
		"/v1/steward/suggestions/{id}/actions": {http.MethodPost},
		"/v1/moderator/flags":                  {http.MethodGet},
		"/v1/moderator/flags/{id}/dismissal":   {http.MethodPost},
		"/v1/moderator/removals":               {http.MethodPost},
		"/v1/moderator/suspensions":            {http.MethodPost},
		"/auth/{provider}/start":               {http.MethodGet},
		"/auth/{provider}/callback":            {http.MethodGet},
		"/auth/signout":                        {http.MethodPost},
	} {
		item := doc.Paths.Value(route)
		if item == nil {
			t.Errorf("route %s missing from the spec", route)
			continue
		}
		for _, m := range methods {
			if item.GetOperation(m) == nil {
				t.Errorf("%s %s missing from the spec", m, route)
			}
		}
	}
}
