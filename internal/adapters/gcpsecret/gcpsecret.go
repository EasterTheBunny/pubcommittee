// Package gcpsecret reads secret values from Secret Manager by reference. A
// reference is a resource name, projects/<project>/secrets/<name>/versions/<n|latest>;
// the name is configuration, the value never is: it is read at start with the
// workload identity, held in memory only, and never logged or put in an
// environment variable or image.
package gcpsecret

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/secretmanager/v1"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// refPattern is a secret version resource name.
var refPattern = regexp.MustCompile(
	`^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/secrets/[A-Za-z0-9_-]{1,255}/versions/(latest|[0-9]+)$`)

// Reader reads secret versions.
type Reader struct {
	svc *secretmanager.Service
}

// New builds a Reader with the default credentials (workload identity). It
// makes no network call. Options are for tests (an endpoint and no auth).
func New(ctx context.Context, opts ...option.ClientOption) (*Reader, error) {
	svc, err := secretmanager.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("secret manager client: %w", data.ErrUnavailable)
	}
	return &Reader{svc: svc}, nil
}

// CheckRef reports ErrInvalid unless ref is a secret version resource name.
// It is the same check Read makes, so configuration fails before any call.
func CheckRef(ref string) error {
	if !refPattern.MatchString(ref) {
		return fmt.Errorf("secret reference %q is not projects/<project>/secrets/<name>/versions/<n|latest>: %w",
			ref, data.ErrInvalid)
	}
	return nil
}

// Read returns the value of the version ref names. ErrNotFound when it does
// not exist or is not readable by the caller's identity; ErrUnavailable when
// Secret Manager cannot be reached. Errors never carry the value.
func (r *Reader) Read(ctx context.Context, ref string) ([]byte, error) {
	if err := CheckRef(ref); err != nil {
		return nil, err
	}
	resp, err := r.svc.Projects.Secrets.Versions.Access(ref).Context(ctx).Do()
	if err != nil {
		var ge *googleapi.Error
		if errors.As(err, &ge) && (ge.Code == http.StatusNotFound || ge.Code == http.StatusForbidden) {
			return nil, fmt.Errorf("secret %q: %w", ref, data.ErrNotFound)
		}
		return nil, fmt.Errorf("secret %q: %w", ref, data.ErrUnavailable)
	}
	if resp.Payload == nil {
		return nil, fmt.Errorf("secret %q: empty payload: %w", ref, data.ErrNotFound)
	}
	v, err := base64.StdEncoding.DecodeString(resp.Payload.Data)
	if err != nil {
		return nil, fmt.Errorf("secret %q: payload: %w", ref, data.ErrInvalid)
	}
	return v, nil
}
