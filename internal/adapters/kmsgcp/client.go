package kmsgcp

import (
	"context"
	"errors"
	"fmt"
	"slices"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// client is API over the real Cloud KMS client. Credentials come from
// workload identity (application default credentials), never config.
type client struct {
	c *kms.KeyManagementClient
}

// NewClient opens a KMS client with application default credentials.
func NewClient(ctx context.Context) (API, func() error, error) {
	c, err := kms.NewKeyManagementClient(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("kmsgcp: client: %w", err)
	}
	return &client{c: c}, c.Close, nil
}

// errKMS is a KMS failure that is neither the caller's fault nor transient
// (permission denied, unimplemented): it needs an operator.
var errKMS = errors.New("kms call failed")

// mapErr turns a KMS error into a port error; nothing vendor-typed crosses.
func mapErr(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("kms: %w", err)
	}
	code := status.Code(err)
	// Invalid: the key, version, or data is wrong. Transient: retry later.
	invalid := []codes.Code{codes.NotFound, codes.InvalidArgument, codes.FailedPrecondition}
	transient := []codes.Code{
		codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Aborted, codes.Internal,
	}
	switch {
	case slices.Contains(invalid, code):
		return fmt.Errorf("kms: %s: %w", code, data.ErrInvalid)
	case slices.Contains(transient, code):
		return fmt.Errorf("kms: %s: %w", code, data.ErrUnavailable)
	}
	return fmt.Errorf("kms: %s: %w", code, errKMS)
}

func (c *client) MacSign(ctx context.Context, versionName string, msg []byte) ([]byte, error) {
	r, err := c.c.MacSign(ctx, &kmspb.MacSignRequest{Name: versionName, Data: msg})
	if err != nil {
		return nil, mapErr(err)
	}
	return r.GetMac(), nil
}

func (c *client) Encrypt(ctx context.Context, keyName string, plaintext, aad []byte) ([]byte, string, error) {
	r, err := c.c.Encrypt(ctx, &kmspb.EncryptRequest{
		Name: keyName, Plaintext: plaintext, AdditionalAuthenticatedData: aad,
	})
	if err != nil {
		return nil, "", mapErr(err)
	}
	return r.GetCiphertext(), r.GetName(), nil
}

func (c *client) Decrypt(ctx context.Context, keyName string, ciphertext, aad []byte) ([]byte, error) {
	r, err := c.c.Decrypt(ctx, &kmspb.DecryptRequest{
		Name: keyName, Ciphertext: ciphertext, AdditionalAuthenticatedData: aad,
	})
	if err != nil {
		return nil, mapErr(err)
	}
	return r.GetPlaintext(), nil
}
