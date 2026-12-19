//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/minchao/go-tdx"
)

// TestIntegration runs every case against the real API with the credentials
// in TDX_CLIENT_ID and TDX_CLIENT_SECRET. With TDX_RECORD=1 it saves the
// responses into testdata for TestOffline; check them for personal data
// before committing.
//
// The cases run one after another and share one client, because the API is
// rate limited (5 calls per minute for a test key): the client waits as long
// as the Retry-After header says when the limit is hit.
func TestIntegration(t *testing.T) {
	id, secret := os.Getenv("TDX_CLIENT_ID"), os.Getenv("TDX_CLIENT_SECRET")
	if id == "" || secret == "" {
		t.Skip("TDX_CLIENT_ID and TDX_CLIENT_SECRET are not set")
	}
	hc := tdx.NewHTTPClient(context.Background(), id, secret,
		tdx.WithMaxRetries(5), tdx.WithUserAgent("go-tdx-integration-test"))

	if os.Getenv("TDX_RECORD") != "" {
		recordHook = record
		t.Cleanup(func() { recordHook = nil })
	}
	mismatches := map[string][]string{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if issues := runCase(t, c, c.server, hc); len(issues) > 0 {
				mismatches[c.name] = issues
			}
		})
	}
	logSummary(t, mismatches)
}

// maxFixtureItems is the most elements an array keeps in a fixture: the
// cases only need some data, and some responses are megabytes.
const maxFixtureItems = 3

// record saves a response body with its arrays truncated and email addresses
// replaced, indented so that fixture diffs are readable.
func record(t *testing.T, body []byte) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("record: %v", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(truncate(v)); err != nil {
		t.Fatalf("record: %v", err)
	}
	path := filepath.Join("testdata", caseName(t)+".json")
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("recorded %s", path)
}

var email = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

// truncate shortens arrays and replaces email addresses, which may be
// personal, in a decoded JSON value.
func truncate(v any) any {
	switch v := v.(type) {
	case []any:
		v = v[:min(len(v), maxFixtureItems)]
		for i := range v {
			v[i] = truncate(v[i])
		}
		return v
	case map[string]any:
		for k := range v {
			v[k] = truncate(v[k])
		}
		return v
	case string:
		return email.ReplaceAllString(v, "user@example.com")
	default:
		return v
	}
}

// caseName returns the case name of a subtest, e.g. "bus_v2_route" for
// "TestAPI/bus_v2_route".
func caseName(t *testing.T) string {
	name := t.Name()
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' {
			return name[i+1:]
		}
	}
	return name
}
