package integration

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestOffline runs every case against the response recorded in testdata.
func TestOffline(t *testing.T) {
	mismatches := map[string][]string{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", c.name+".json"))
			if err != nil {
				t.Fatalf("%v: record it with TDX_RECORD=1 make test-integration", err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != c.path {
					t.Errorf("request path %s, want %s", r.URL.Path, c.path)
				}
				if got := r.URL.Query().Get("$format"); got != "" && got != "JSON" {
					t.Errorf("$format = %s, want JSON", got)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(body)
			}))
			defer srv.Close()
			if issues := runCase(t, c, srv.URL, srv.Client()); len(issues) > 0 {
				mismatches[c.name] = issues
			}
		})
	}
	logSummary(t, mismatches)
}
