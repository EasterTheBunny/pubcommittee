//go:build memory || local || gcp || emulator

package main

// The configuration every wired target reads: the local targets and the cloud targets alike.

import (
	"fmt"
	"strconv"
	"time"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// Environment variables shared by every target. Origins and hosts are
// configuration: on the local stack the app and write-api run on localhost
// ports (one site, so SameSite=Lax cookies work); in the cloud phase they are
// https://<domain> and https://account.<domain>.
const (
	envWebOrigin      = "WEB_ORIGIN"
	envWebURL         = "WEB_URL"
	envPublicURL      = "PUBLIC_URL"
	envCookieInsecure = "COOKIE_INSECURE"
	envSessionTTL     = "SESSION_TTL"
	envInvites        = "INVITES"
	envLimits         = "WRITE_API_LIMITS"
	envCountryHeader  = "COUNTRY_HEADER"
	envDefaultCountry = "DEFAULT_COUNTRY"
	envClientIPHeader = "CLIENT_IP_HEADER"
	envMarkupCounts   = "MARKUP_REQUESTS_COUNT"
	// envSuggestionMax is the most lines of a suggested edit without the steward role: a whole number,
	// default 3, 0 for no limit (provisional; tuned from tester sessions on phones).
	envSuggestionMax = "SUGGESTION_MAX_LINES"
)

// baseConfig reads the configuration every target shares. WEB_ORIGIN and
// PUBLIC_URL are required; the rest default. defaultInvites is the target's
// invite list when INVITES is unset (none in the cloud).
func baseConfig(getenv func(string) string, defaultInvites string) (writeapi.Config, error) {
	var cfg writeapi.Config
	cfg.WebOrigin = getenv(envWebOrigin)
	cfg.PublicURL = getenv(envPublicURL)
	cfg.WebURL = envOr(getenv, envWebURL, cfg.WebOrigin+"/")
	if cfg.WebOrigin == "" || cfg.PublicURL == "" {
		return cfg, fmt.Errorf("%s and %s are required: %w", envWebOrigin, envPublicURL, data.ErrInvalid)
	}
	cfg.CookieInsecure = getenv(envCookieInsecure) == "1"
	if v := getenv(envSessionTTL); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return cfg, fmt.Errorf("%s %q: %w", envSessionTTL, v, data.ErrInvalid)
		}
		cfg.SessionTTL = d
	}
	limits, err := writeapi.ParseLimits(getenv(envLimits))
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", envLimits, err)
	}
	cfg.Limits = limits
	cfg.Invites, err = writeapi.ParseInvites(envOr(getenv, envInvites, defaultInvites))
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", envInvites, err)
	}
	cfg.CountryHeader = getenv(envCountryHeader)
	cfg.DefaultCountry = getenv(envDefaultCountry)
	cfg.ClientIPHeader = getenv(envClientIPHeader)
	cfg.MarkupRequestsCount = getenv(envMarkupCounts) == "1"
	cfg.SuggestionMaxLines, err = suggestionMaxLines(getenv)
	return cfg, err
}

// suggestionMaxLines reads SUGGESTION_MAX_LINES: the provisional default when unset, else a whole number
// (0 is no limit).
func suggestionMaxLines(getenv func(string) string) (int, error) {
	v := getenv(envSuggestionMax)
	if v == "" {
		return writeapi.DefaultSuggestionMaxLines, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s %q: %w", envSuggestionMax, v, data.ErrInvalid)
	}
	return n, nil
}
