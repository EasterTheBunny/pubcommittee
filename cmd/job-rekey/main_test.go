//go:build memory

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/rekey"
)

func testEnv(m map[string]string) func(string) string {
	return func(k string) string {
		if k == "OTEL_SDK_DISABLED" {
			return "true"
		}
		return m[k]
	}
}

// TestRunPrintsOneReport runs the job on empty stores, for real and dry.
func TestRunPrintsOneReport(t *testing.T) {
	t.Parallel()
	env := testEnv(map[string]string{"KMS_KEY_VERSION": "3", "KMS_OLDEST_KEY_VERSION": "2"})
	for _, args := range [][]string{nil, {"--dry-run"}} {
		var out bytes.Buffer
		if err := run(args, env, &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		var rep rekey.Report
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("%v: report %q: %v", args, out.String(), err)
		}
		if !rep.Done || rep.Version != 3 || rep.OldestVersion != 2 || rep.DryRun != (len(args) == 1) {
			t.Errorf("%v: report = %+v", args, rep)
		}
	}
}

func TestRunRefusesBadVersions(t *testing.T) {
	t.Parallel()
	for name, m := range map[string]map[string]string{
		"zero":                 {"KMS_KEY_VERSION": "0"},
		"text":                 {"KMS_KEY_VERSION": "two"},
		"oldest above current": {"KMS_KEY_VERSION": "2", "KMS_OLDEST_KEY_VERSION": "3"},
	} {
		if err := run(nil, testEnv(m), &bytes.Buffer{}); !errors.Is(err, data.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}
