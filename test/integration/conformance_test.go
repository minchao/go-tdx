package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// specDir holds the fixed specifications the clients are generated from.
var specDir = filepath.Join("..", "..", "spec")

// operation is the 200 JSON response schema of one GET path of a
// specification.
type operation struct {
	doc    map[string]any
	path   *regexp.Regexp
	schema map[string]any
}

var operations = sync.OnceValues(loadOperations)

// loadOperations indexes the specifications by category ("basic",
// "advanced", ...), the first directory below spec.
func loadOperations() (map[string][]operation, error) {
	files, err := filepath.Glob(filepath.Join(specDir, "*", "*.json"))
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no specifications in %s: %v", specDir, err)
	}
	ops := map[string][]operation{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		category := filepath.Base(filepath.Dir(f))
		paths, _ := doc["paths"].(map[string]any)
		for p, item := range paths {
			schema := lookup(item, "get", "responses", "200", "content", "application/json", "schema")
			if schema == nil {
				continue
			}
			ops[category] = append(ops[category], operation{doc: doc, path: pathPattern(p), schema: schema})
		}
	}
	return ops, nil
}

var pathParam = regexp.MustCompile(`\\\{[^}]+\\\}`)

// pathPattern turns a path template such as /v2/Bus/Route/City/{City} into
// a regexp matching request paths.
func pathPattern(template string) *regexp.Regexp {
	return regexp.MustCompile("^" + pathParam.ReplaceAllString(regexp.QuoteMeta(template), "[^/]+") + "$")
}

// conformance compares a response body with the response schema of the
// request path, and returns where they differ: required fields missing from
// the response, and fields the specification does not declare.
func conformance(server, path string, body []byte) ([]string, error) {
	ops, err := operations()
	if err != nil {
		return nil, err
	}
	category := server[strings.LastIndex(server, "/")+1:]
	var op *operation
	for i := range ops[category] {
		if ops[category][i].path.MatchString(path) {
			op = &ops[category][i]
			break
		}
	}
	if op == nil {
		return nil, fmt.Errorf("no %s specification has GET %s", category, path)
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	issues := map[string]bool{}
	walk(op.doc, op.schema, v, "", issues)
	out := make([]string, 0, len(issues))
	for i := range issues {
		out = append(out, i)
	}
	sort.Strings(out)
	return out, nil
}

// walk checks value v against schema s. Array elements share one location,
// e.g. "[].StationGroupID", so each problem is reported once.
func walk(doc, s map[string]any, v any, at string, issues map[string]bool) {
	s = resolve(doc, s)
	switch v := v.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		if props == nil {
			return // free-form object
		}
		required, _ := s["required"].([]any)
		for _, r := range required {
			name, _ := r.(string)
			if _, ok := v[name]; !ok {
				issues["missing required field "+join(at, name)] = true
			}
		}
		for name, value := range v {
			prop, ok := props[name].(map[string]any)
			if !ok {
				issues["unknown field "+join(at, name)] = true
				continue
			}
			walk(doc, prop, value, join(at, name), issues)
		}
	case []any:
		items, _ := s["items"].(map[string]any)
		for _, x := range v {
			walk(doc, items, x, at+"[]", issues)
		}
	}
}

func join(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}

// resolve follows a $ref and merges the parts of an allOf, which TDX uses to
// wrap a single $ref.
func resolve(doc, s map[string]any) map[string]any {
	for range 10 { // guards against reference cycles
		ref, ok := s["$ref"].(string)
		if !ok {
			break
		}
		name, _ := strings.CutPrefix(ref, "#/components/schemas/")
		s = lookup(doc, "components", "schemas", name)
	}
	parts, ok := s["allOf"].([]any)
	if !ok {
		return s
	}
	merged := map[string]any{}
	props := map[string]any{}
	var required []any
	add := func(part map[string]any) {
		for k, v := range part {
			switch k {
			case "allOf":
			case "properties":
				for name, prop := range v.(map[string]any) {
					props[name] = prop
				}
			case "required":
				required = append(required, v.([]any)...)
			default:
				merged[k] = v
			}
		}
	}
	add(s)
	for _, p := range parts {
		part, _ := p.(map[string]any)
		add(resolve(doc, part))
	}
	if len(props) > 0 {
		merged["properties"] = props
	}
	if len(required) > 0 {
		merged["required"] = required
	}
	return merged
}

// lookup returns the value at a path of keys in nested JSON objects.
func lookup(v any, keys ...string) map[string]any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	m, _ := v.(map[string]any)
	return m
}

func TestWalk(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"components": {"schemas": {
		"Wrapper": {"type": "object", "required": ["Items", "UpdateTime"], "properties": {
			"Items": {"type": "array", "items": {"$ref": "#/components/schemas/Stop"}},
			"UpdateTime": {"type": "string"}
		}},
		"Stop": {"type": "object", "required": ["StopUID", "StationGroupID"], "properties": {
			"StopUID": {"type": "string"},
			"StationGroupID": {"type": "string", "nullable": true},
			"Position": {"allOf": [{"$ref": "#/components/schemas/Point"}], "nullable": true}
		}},
		"Point": {"type": "object", "required": ["Lat"], "properties": {"Lat": {"type": "number"}}}
	}}}`), &doc); err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal([]byte(`{
		"Items": [
			{"StopUID": "A", "StationGroupID": null, "Position": {"Lat": 25, "Lon": 121}},
			{"StopUID": "B", "Position": {}},
			{"StopUID": "C", "Extra": 1}
		],
		"Routes": []
	}`), &v); err != nil {
		t.Fatal(err)
	}
	issues := map[string]bool{}
	walk(doc, map[string]any{"$ref": "#/components/schemas/Wrapper"}, v, "", issues)
	want := map[string]bool{
		"missing required field UpdateTime":             true,
		"unknown field Routes":                          true,
		"missing required field Items[].StationGroupID": true,
		"missing required field Items[].Position.Lat":   true,
		"unknown field Items[].Position.Lon":            true,
		"unknown field Items[].Extra":                   true,
	}
	if !reflect.DeepEqual(issues, want) {
		t.Errorf("got %v\nwant %v", issues, want)
	}
}

func TestConformance_unknownPath(t *testing.T) {
	if _, err := conformance("https://tdx.transportdata.tw/api/basic", "/v9/Nothing", []byte(`{}`)); err == nil {
		t.Fatal("want error")
	}
}
