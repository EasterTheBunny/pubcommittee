package gcpsecret_test

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/api/option"

	"github.com/easterthebunny/pubcommittee/internal/adapters/gcpsecret"
	"github.com/easterthebunny/pubcommittee/internal/data"
)

const okRef = "projects/example-project/secrets/google-client-secret/versions/latest"

func reader(t *testing.T, h http.HandlerFunc) *gcpsecret.Reader {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r, err := gcpsecret.New(t.Context(), option.WithEndpoint(srv.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRead(t *testing.T) {
	t.Parallel()
	r := reader(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/"+okRef+":access" {
			t.Errorf("path = %s", req.URL.Path)
		}
		_, _ = w.Write([]byte(`{"name":"` + okRef + `","payload":{"data":"` +
			base64.StdEncoding.EncodeToString([]byte("fake-value")) + `"}}`))
	})
	got, err := r.Read(t.Context(), okRef)
	if err != nil || string(got) != "fake-value" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReadErrors(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		status int
		want   error
	}{
		"missing":   {http.StatusNotFound, data.ErrNotFound},
		"forbidden": {http.StatusForbidden, data.ErrNotFound},
		"outage":    {http.StatusServiceUnavailable, data.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := reader(t, func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, `{"error":{"message":"secret-in-body"}}`, c.status)
			})
			_, err := r.Read(t.Context(), okRef)
			if !errors.Is(err, c.want) || strings.Contains(err.Error(), "secret-in-body") {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestCheckRef(t *testing.T) {
	t.Parallel()
	if err := gcpsecret.CheckRef(okRef); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{
		"", "s", "google-client-secret", "projects/p/secrets/s/versions/latest",
		"projects/example-project/secrets/x/versions/", "projects/example-project/secrets/x/versions/v1",
		"projects/example-project/secrets/x/y/versions/1", "projects/example-project/secrets/x/versions/1/../..",
	} {
		if err := gcpsecret.CheckRef(bad); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("CheckRef(%q) = %v, want ErrInvalid", bad, err)
		}
	}
	r := reader(t, func(http.ResponseWriter, *http.Request) { t.Error("a call was made for a bad reference") })
	if _, err := r.Read(t.Context(), "bad"); !errors.Is(err, data.ErrInvalid) {
		t.Errorf("Read bad ref: %v", err)
	}
}
