// Command spec downloads the TDX OpenAPI 3 specifications used by go-tdx,
// fixes known problems in them and writes them under the spec directory.
//
// Run it from the module root with "make spec".
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const baseURL = "https://tdx.transportdata.tw"

// target is a TDX service group to generate a client package for.
type target struct {
	Category string // service category code, e.g. "basic"
	Group    string // group name as listed by the ForSwagger API
	Version  string // group version as listed by the ForSwagger API
	Out      string // output package directory, e.g. "basic/bus/v2"
}

var targets = []target{
	{Category: "basic", Group: "公共運輸-公車", Version: "v2", Out: "basic/bus/v2"},
	{Category: "basic", Group: "公共運輸-公車", Version: "v3", Out: "basic/bus/v3"},
	{Category: "basic", Group: "公共運輸-軌道", Version: "v2", Out: "basic/rail/v2"},
	{Category: "basic", Group: "公共運輸-軌道", Version: "v3", Out: "basic/rail/v3"},
	{Category: "basic", Group: "公共運輸-航空", Version: "v2", Out: "basic/air/v2"},
	{Category: "basic", Group: "公共運輸-航運", Version: "v3", Out: "basic/ship/v3"},
	{Category: "basic", Group: "公共運輸-自行車", Version: "v2", Out: "basic/bike/v2"},
	{Category: "basic", Group: "觀光資訊", Version: "v2", Out: "basic/tourism/v2"},
	{Category: "basic", Group: "共通資料-公共運輸", Version: "v2", Out: "basic/common/v2"},
	{Category: "advanced", Group: "公共運輸-公車", Version: "v2", Out: "advanced/bus/v2"},
	{Category: "advanced", Group: "公共運輸-自行車", Version: "v2", Out: "advanced/bike/v2"},
	{Category: "advanced", Group: "公共運輸-軌道", Version: "v2", Out: "advanced/rail/v2"},
	{Category: "tourism", Group: "觀光資訊資料庫開放資料", Version: "V2", Out: "tourism/opendata/v2"},
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := run(ctx, &http.Client{Timeout: time.Minute}, baseURL, "spec", os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "spec:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, hc *http.Client, base, outDir string, log io.Writer) error {
	var categories []category
	if err := getJSON(ctx, hc, base+"/webapi/serviceCategory/ForSwagger", &categories); err != nil {
		return fmt.Errorf("list service groups: %w", err)
	}
	for _, t := range targets {
		id, err := findGroup(categories, t)
		if err != nil {
			return err
		}
		var doc map[string]any
		if err := getJSON(ctx, hc, base+"/webapi/File/Swagger/V3/"+id, &doc); err != nil {
			return fmt.Errorf("%s: download specification: %w", t.Out, err)
		}
		if v, _ := doc["openapi"].(string); !strings.HasPrefix(v, "3.") {
			return fmt.Errorf("%s: unexpected openapi version %q", t.Out, v)
		}
		if err := fixSpec(doc); err != nil {
			return fmt.Errorf("%s: %w", t.Out, err)
		}
		if err := applyPatches(t.Out, doc); err != nil {
			return fmt.Errorf("%s: %w", t.Out, err)
		}
		path := filepath.Join(outDir, specPath(t.Out))
		if err := writeJSON(path, doc); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(log, "wrote", path)
	}
	return nil
}

// category is an entry of the ForSwagger API response.
type category struct {
	Code   string `json:"code"`
	Groups []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"groups"`
}

// findGroup returns the ID of the group matching t. Group IDs are generated
// by TDX and may change, so they are looked up by name on every run.
func findGroup(categories []category, t target) (string, error) {
	for _, c := range categories {
		if c.Code != t.Category {
			continue
		}
		for _, g := range c.Groups {
			if normalizeName(g.Name) == t.Group && g.Version == t.Version {
				return g.ID, nil
			}
		}
	}
	return "", fmt.Errorf("%s: group %s/%s %s not found", t.Out, t.Category, t.Group, t.Version)
}

// normalizeName removes surrounding spaces and zero-width characters, which
// appear in some TDX group names.
func normalizeName(s string) string {
	s = strings.NewReplacer("\u200b", "", "\ufeff", "").Replace(s)
	return strings.TrimSpace(s)
}

// specPath maps an output package directory to its specification file,
// e.g. "basic/bus/v2" to "basic/bus.v2.json".
func specPath(out string) string {
	dir, version := filepath.Split(out)
	category, name, _ := strings.Cut(strings.TrimSuffix(dir, "/"), "/")
	return filepath.Join(category, strings.ReplaceAll(name, "/", "-")+"."+version+".json")
}

func getJSON(ctx context.Context, hc *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: unexpected status %s", url, resp.Status)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("GET %s: invalid JSON: %w", url, err)
	}
	return nil
}

// writeJSON writes v as indented JSON. Map keys are sorted by encoding/json,
// so the output is stable, and HTML escaping is disabled to keep the
// descriptions readable.
func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

var errNotFound = errors.New("not found")
