package writeapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Defaults of Config.
const (
	DefaultSessionTTL  = 30 * 24 * time.Hour
	DefaultWritePerMin = 60
	DefaultReadPerMin  = 300
	DefaultAuthPerMin  = 30
	DefaultBurst       = 10
	// DefaultSuggestionMaxLines is the provisional most lines of a suggested edit without the steward role
	// (operator, 2026-11-28); it is tuned from tester sessions through SUGGESTION_MAX_LINES.
	DefaultSuggestionMaxLines = 3
)

// Limits are the per-minute rates of the three limiter classes and the burst
// each bucket holds. Writes and reads are per account; auth is per client
// address (kept only as an HMAC under k_rate, with the day).
type Limits struct {
	WritePerMin int
	ReadPerMin  int
	AuthPerMin  int
	Burst       int
}

// DefaultLimits returns the built-in limits; operators set real values
// through configuration.
func DefaultLimits() Limits {
	return Limits{
		WritePerMin: DefaultWritePerMin, ReadPerMin: DefaultReadPerMin,
		AuthPerMin: DefaultAuthPerMin, Burst: DefaultBurst,
	}
}

// ParseLimits reads "write=60,read=300,auth=30,burst=10" over the defaults.
// An unknown name or a bad number is ErrInvalid.
func ParseLimits(spec string) (Limits, error) {
	out := DefaultLimits()
	if strings.TrimSpace(spec) == "" {
		return out, nil
	}
	fields := map[string]*int{
		"write": &out.WritePerMin, "read": &out.ReadPerMin, "auth": &out.AuthPerMin, "burst": &out.Burst,
	}
	for part := range strings.SplitSeq(spec, ",") {
		name, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		n, err := strconv.Atoi(val)
		dst := fields[name]
		if !ok || err != nil || n < 1 || dst == nil {
			return Limits{}, fmt.Errorf("limit %q: %w", part, data.ErrInvalid)
		}
		*dst = n
	}
	return out, nil
}

// Recorder counts write requests without identity (telemetry.Instruments
// implements it).
type Recorder interface {
	RecordWrite(ctx context.Context, route, outcome, barrier string)
}

type noRecorder struct{}

func (noRecorder) RecordWrite(context.Context, string, string, string) {}

// Config is the service configuration: values that differ between the local
// stack (localhost ports, one site) and a cloud environment
// (https://<domain>, api.<domain>).
type Config struct {
	// WebOrigin is the one allowed Origin of a write, for example
	// https://<domain> or http://localhost:3000.
	WebOrigin string
	// WebURL is where a finished sign-in redirects.
	WebURL string
	// PublicURL is the public base of this service, for example
	// https://api.<domain>; provider callbacks are built from it.
	PublicURL string
	// CookieInsecure drops the Secure attribute; set only for a local stack
	// that is not served over HTTPS and whose browser refuses Secure cookies.
	CookieInsecure bool
	// SessionTTL is the server-side session lifetime; zero means the default.
	SessionTTL time.Duration
	// Providers are the sign-in providers by name.
	Providers map[write.Provider]write.IdentityProvider
	// Invites are the invited test accounts (M2); nobody else signs in.
	Invites []Invite
	// CountryHeader names the edge header with the client's country code;
	// DefaultCountry stands in when it is absent (local runs only).
	CountryHeader  string
	DefaultCountry string
	// ClientIPHeader names a trusted proxy header whose last value is the
	// client address; empty means the socket address. The address is only
	// ever hashed.
	ClientIPHeader string
	Limits         Limits
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Log is the logger; nil means slog.Default.
	Log *slog.Logger
	// Metrics counts writes; nil counts nothing.
	Metrics Recorder
	// MarkupRequestsCount makes a markup request a review action on its bill,
	// so the person counts as a reviewer of it. Open question (M2-08b, design
	// 03 § Count display): the default is false, a request does not count.
	MarkupRequestsCount bool
	// SuggestionMaxLines is the most lines (nested lines counted) a suggested edit may cover without the
	// steward role; 0 is no limit. Stewards have no limit. `GET /v1/me` publishes the value so the web app
	// uses the same one (M2-19; provisional, tuned from tester sessions).
	SuggestionMaxLines int
	// OldestKeyVersion is the lowest key version a stored row may still be at. A row found under it or a later
	// version is moved to the current one when its owner next touches it (rekey.go). Zero means the first version.
	OldestKeyVersion int
	// OldestIdentityKeyVersion is the same for sign-in identities. They move only when the person signs in, so
	// their older key version stays in use long after the re-keying job has moved every other row.
	OldestIdentityKeyVersion int
}

// validate reports ErrInvalid for a configuration the service cannot run on.
func (c Config) validate() error {
	for name, raw := range map[string]string{"WebOrigin": c.WebOrigin, "WebURL": c.WebURL, "PublicURL": c.PublicURL} {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("config %s %q: %w", name, raw, data.ErrInvalid)
		}
	}
	if o, _ := url.Parse(c.WebOrigin); o.Path != "" || o.RawQuery != "" {
		return fmt.Errorf("config WebOrigin %q is not an origin: %w", c.WebOrigin, data.ErrInvalid)
	}
	if len(c.Providers) == 0 {
		return fmt.Errorf("config: no providers: %w", data.ErrInvalid)
	}
	return nil
}

// ReviewPorts are the public-document ports the review routes need: the
// writer and reader of threads, comments, and suggestions, the official text
// (to check anchors), and the bill documents (review state).
type ReviewPorts struct {
	Items  write.ReviewItems
	Reader data.ReviewReader
	Text   data.BillText
	Docs   data.PublicDocs
}

// Deps are the ports and configuration of a Server. Review is optional:
// without it the review routes are not registered.
type Deps struct {
	Ports  write.PrivatePorts
	Review *ReviewPorts
	// Moderation is optional too: without it the flag, moderator, and
	// steward routes are not registered. It needs Review.
	Moderation *ModerationPorts
	// Notify is optional too: without it the inbox and push-subscription routes
	// are not registered. It needs Review and the private list, subscription,
	// and cursor ports.
	Notify *NotifyPorts
	Config Config
}

// withDefaults fills the zero values of the optional fields.
func (c Config) withDefaults() Config {
	if c.SessionTTL <= 0 {
		c.SessionTTL = DefaultSessionTTL
	}
	if c.Limits == (Limits{}) {
		c.Limits = DefaultLimits()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.Metrics == nil {
		c.Metrics = noRecorder{}
	}
	return c
}
