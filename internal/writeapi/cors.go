package writeapi

import (
	"net/http"
	"strconv"
	"time"
)

// Credentialed CORS (M2-15, operator 2026-11-28; architecture § Web tier, Cross-origin rules). The web
// app calls write-api from the browser with the session cookie, so exactly one origin, Config.WebOrigin,
// is let in: never "*", never an echo of another origin. Every other origin, "null", or a missing
// Origin gets no Access-Control-* header on any route, and its writes stay refused by the Origin barrier.
const (
	corsMethods = "GET, POST, PUT, DELETE" // the methods api/openapi.yaml uses on write-api
	corsHeaders = "Content-Type, X-CSRF-Token"
	corsMaxAge  = 10 * time.Minute
)

// cors adds the credentialed CORS headers for the web origin and answers its preflights. Other
// requests pass through untouched (Vary: Origin is still set, so no cache mixes the two answers).
// It runs before the bearer-token check: a preflight carries no Authorization header.
func (s *Server) cors(w http.ResponseWriter, r *http.Request) (done bool) {
	h := w.Header()
	h.Add("Vary", "Origin")
	if o := r.Header.Get("Origin"); o == "" || o != s.cfg.WebOrigin {
		return false
	}
	h.Set("Access-Control-Allow-Origin", s.cfg.WebOrigin)
	h.Set("Access-Control-Allow-Credentials", "true")
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
		return false
	}
	h.Add("Vary", "Access-Control-Request-Method")
	h.Add("Vary", "Access-Control-Request-Headers")
	h.Set("Access-Control-Allow-Methods", corsMethods)
	h.Set("Access-Control-Allow-Headers", corsHeaders)
	h.Set("Access-Control-Max-Age", strconv.Itoa(int(corsMaxAge/time.Second)))
	w.WriteHeader(http.StatusNoContent)
	return true
}
