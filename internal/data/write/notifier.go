package write

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// maxEndpointLen is the longest accepted push endpoint, as in the contract.
const maxEndpointLen = 2048

// ValidatePushEndpoint checks a push endpoint a person sent: an absolute
// https URL with a host name, no credentials, no IP literal, no "localhost",
// and the default port. The endpoint is called by job-notify, so a person
// must not be able to aim it at an internal address; the adapter also
// refuses to connect to a private address. ErrInvalid otherwise.
func ValidatePushEndpoint(endpoint string) error {
	bad := func(why string) error { return fmt.Errorf("push endpoint: %s: %w", why, data.ErrInvalid) }
	if endpoint == "" || len(endpoint) > maxEndpointLen {
		return bad("empty or too long")
	}
	u, err := url.Parse(endpoint)
	if err != nil || !u.IsAbs() || u.Scheme != "https" {
		return bad("not an https URL")
	}
	if !plainHTTPS(u) {
		return bad("credentials, port, or fragment")
	}
	if !publicName(u.Hostname()) {
		return bad("host is not a public name")
	}
	return nil
}

// plainHTTPS reports whether u has no credentials, fragment, or non-default port.
func plainHTTPS(u *url.URL) bool {
	return u.User == nil && u.Hostname() != "" && u.Fragment == "" && (u.Port() == "" || u.Port() == "443")
}

// publicName reports whether host is a dotted name, not an IP literal and not localhost.
func publicName(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	return host != "localhost" && strings.Contains(host, ".")
}

// PushPayload is the only message a device is ever sent: it says updates are
// waiting and nothing else, so a lock screen or a shared device reveals
// nothing (design/08 § Notifications). The Notifier takes no payload
// argument, so no adapter or caller can add content.
const PushPayload = `{"kind":"updates"}`

// ErrSubscriptionGone is returned by Notifier.Send when the push service
// reports the subscription as gone (it was revoked or expired). The caller
// deletes the subscription.
var ErrSubscriptionGone = errors.New("push subscription gone")

// Notifier sends one content-free Web Push message to one device.
type Notifier interface {
	// Send encrypts PushPayload for the subscription and delivers it.
	// ErrSubscriptionGone means the subscription is to be deleted; any other
	// error is transient and the caller tries again on a later run.
	Send(ctx context.Context, sub PushSubscription) error
}
