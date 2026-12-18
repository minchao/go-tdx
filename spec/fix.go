package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Generic fixes applied to every TDX OpenAPI 3 document. The reason for each
// fix is given where it is applied.

const schemaRefPrefix = "#/components/schemas/"

var invalidName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// fixSpec applies all fixes to a decoded OpenAPI 3 document.
func fixSpec(doc map[string]any) error {
	renamed, err := renameSchemas(doc)
	if err != nil {
		return err
	}
	fix(doc, renamed)
	wrapODataLists(doc)
	return nil
}

// wrapODataLists wraps array responses of OData endpoints in {"value": [...]}
// (fix 7): TDX returns OData collections wrapped, but the spec declares a bare
// array.
func wrapODataLists(doc map[string]any) {
	paths, _ := doc["paths"].(map[string]any)
	for path, item := range paths {
		if !strings.HasPrefix(path, "/service/odata/") {
			continue
		}
		pathItem, _ := item.(map[string]any)
		op, _ := pathItem["get"].(map[string]any)
		responses, _ := op["responses"].(map[string]any)
		ok, _ := responses["200"].(map[string]any)
		content, _ := ok["content"].(map[string]any)
		media, _ := content["application/json"].(map[string]any)
		schema, _ := media["schema"].(map[string]any)
		if schema["type"] != "array" {
			continue
		}
		media["schema"] = map[string]any{
			"type":       "object",
			"properties": map[string]any{"value": schema},
		}
	}
}

// renameSchemas replaces invalid characters in component schema names
// (fix 3) and returns the old-to-new name mapping. It fails if two schemas
// would end up with the same name.
func renameSchemas(doc map[string]any) (map[string]string, error) {
	renamed := map[string]string{}
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	if schemas == nil {
		return renamed, nil
	}
	out := make(map[string]any, len(schemas))
	for name, schema := range schemas {
		newName := invalidName.ReplaceAllString(name, "_")
		if _, dup := out[newName]; dup {
			return nil, fmt.Errorf("schema name collision after rename: %q", newName)
		}
		out[newName] = schema
		if newName != name {
			renamed[name] = newName
		}
	}
	components["schemas"] = out
	return renamed, nil
}

func fix(n any, renamed map[string]string) {
	switch v := n.(type) {
	case map[string]any:
		// Fix 2: "file" is not a valid OAS3 type.
		if v["type"] == "file" {
			v["type"], v["format"] = "string", "binary"
		}
		// Fix 6: TDX date/time values are not always RFC 3339
		// (e.g. "2026-12-19", "2026-12-19T11:40"), so decode them as strings.
		if v["type"] == "string" && (v["format"] == "date-time" || v["format"] == "date") {
			delete(v, "format")
		}
		// Fix 5: remove duplicate enum values.
		if e, ok := v["enum"].([]any); ok {
			v["enum"] = dedupe(e)
		}
		// Fix 3: follow renamed schemas.
		if ref, ok := v["$ref"].(string); ok {
			if name, ok := strings.CutPrefix(ref, schemaRefPrefix); ok {
				if newName, ok := renamed[name]; ok {
					v["$ref"] = schemaRefPrefix + newName
				}
			}
		}
		if c, ok := v["content"].(map[string]any); ok {
			v["content"] = fixContent(c)
		}
		for _, x := range v {
			fix(x, renamed)
		}
	case []any:
		for _, x := range v {
			fix(x, renamed)
		}
	}
}

// fixContent normalizes media type keys (fix 4) and keeps only
// application/json when it is present (fix 1).
func fixContent(c map[string]any) map[string]any {
	out := map[string]any{}
	for key, media := range c {
		mt, _, _ := strings.Cut(key, ",")
		mt, _, _ = strings.Cut(mt, ";")
		mt = strings.TrimSpace(mt)
		if _, exists := out[mt]; !exists {
			out[mt] = media
		}
	}
	if j, ok := out["application/json"]; ok {
		return map[string]any{"application/json": j}
	}
	return out
}

func dedupe(values []any) []any {
	seen := map[string]bool{}
	out := make([]any, 0, len(values))
	for _, x := range values {
		b, _ := json.Marshal(x)
		if !seen[string(b)] {
			seen[string(b)] = true
			out = append(out, x)
		}
	}
	return out
}
