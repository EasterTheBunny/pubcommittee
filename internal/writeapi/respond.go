package writeapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// Problem types of write-api (api/openapi.yaml, schema Problem).
const (
	typeInvalid      = "/problems/invalid"
	typeNotFound     = "/problems/not-found"
	typeConflict     = "/problems/conflict"
	typeRateLimited  = "/problems/rate-limited"
	typeUnavailable  = "/problems/unavailable"
	typeUnauthorized = "/problems/unauthorized"
	typeForbidden    = "/problems/forbidden"
	typeBarrier      = "/problems/barrier-refused"
)

// Write barriers, named as in the contract.
const (
	BarrierOrigin   = "origin"
	BarrierAntiCSRF = "anti-forgery-token"
	// barrierBearer is counted in metrics only; the contract's barrier
	// field has no value for it, so the response is /problems/forbidden.
	barrierBearer  = "bearer"
	barrierSession = "session"
)

type problemBody struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Status  int    `json:"status"`
	Detail  string `json:"detail,omitempty"`
	Barrier string `json:"barrier,omitempty"`
}

// writeProblem writes an RFC 9457 response. The detail is fixed text, never
// an error string, so no internal detail or input reaches the client.
func writeProblem(w http.ResponseWriter, status int, typ, detail, barrier string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	b := problemBody{Type: typ, Title: http.StatusText(status), Status: status, Detail: detail, Barrier: barrier}
	if err := json.NewEncoder(w).Encode(b); err != nil {
		slog.Warn("write problem response", "err", err)
	}
}

func problemBarrier(w http.ResponseWriter, barrier, detail string) {
	writeProblem(w, http.StatusForbidden, typeBarrier, detail, barrier)
}

func problemForbidden(w http.ResponseWriter, detail string) {
	writeProblem(w, http.StatusForbidden, typeForbidden, detail, "")
}

func problemUnauthorized(w http.ResponseWriter) {
	writeProblem(w, http.StatusUnauthorized, typeUnauthorized, "sign in to continue", "")
}

func problemRateLimited(w http.ResponseWriter, retryAfter int) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeProblem(w, http.StatusTooManyRequests, typeRateLimited, "too many requests; retry later", "")
}

// problemFor maps a typed data error to its problem; anything else is 503
// for a dependency failure we cannot name, never the error text.
func problemFor(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, data.ErrNotFound):
		writeProblem(w, http.StatusNotFound, typeNotFound, "not found", "")
	case errors.Is(err, data.ErrInvalid):
		writeProblem(w, http.StatusBadRequest, typeInvalid, "invalid request", "")
	case errors.Is(err, data.ErrConflict):
		writeProblem(w, http.StatusConflict, typeConflict, "conflict", "")
	default:
		writeProblem(w, http.StatusServiceUnavailable, typeUnavailable, "temporarily unavailable", "")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write json response", "err", err)
	}
}
