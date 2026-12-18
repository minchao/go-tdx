package main

import (
	"fmt"
	"regexp"
	"strings"
)

// patch fixes specification problems found by calling the real API that the
// generic fixes cannot handle. Unlike the generic fixes, patches fail when
// they no longer apply, so that a fixed specification is noticed and the
// patch removed.
type patch struct {
	reason string
	apply  func(doc map[string]any) error
}

// itemsPatch: the wrapper responses of these groups declare their data in an
// "Items" property, but the API returns it under the plural of the item type
// name, such as "Routes", "N1Datas" or "Newses". Without the patch, the
// generated Items field is always nil and no error is reported.
//
// Found on 2026-12-19, and checked against all 50 endpoints of the two groups
// that returned data without extra parameters.
var itemsPatch = patch{
	reason: `wrapper data is returned in the plural of the item type, not "Items"`,
	apply:  pluralizeWrapperItems,
}

// patches are keyed by target output directory.
var patches = map[string][]patch{
	"basic/bus/v3":  {itemsPatch},
	"basic/ship/v3": {itemsPatch},
}

func applyPatches(out string, doc map[string]any) error {
	for _, p := range patches[out] {
		if err := p.apply(doc); err != nil {
			return fmt.Errorf("patch %q: %w", p.reason, err)
		}
	}
	return nil
}

var typeName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

// pluralizeWrapperItems renames the "Items" array property of every component
// schema to the plural of its item type name, the last segment of the item
// schema name.
func pluralizeWrapperItems(doc map[string]any) error {
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	renamed := 0
	for name, s := range schemas {
		schema, _ := s.(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		items, ok := props["Items"].(map[string]any)
		if !ok {
			continue
		}
		itemSchema, _ := items["items"].(map[string]any)
		ref, _ := itemSchema["$ref"].(string)
		typ := ref[strings.LastIndexAny(ref, "./")+1:]
		if items["type"] != "array" || !typeName.MatchString(typ) {
			return fmt.Errorf("schema %s: Items is not an array of a named schema", name)
		}
		if err := renameProperty(schema, "Items", plural(typ)); err != nil {
			return fmt.Errorf("schema %s: %w", name, err)
		}
		renamed++
	}
	if renamed == 0 {
		return fmt.Errorf("schemas with an Items property: %w", errNotFound)
	}
	return nil
}

// plural returns the plural TDX uses for a type name, as observed in the API
// responses: "Authority" to "Authorities", "News" to "Newses" and even
// "ShipLiveBoards" to "ShipLiveBoardses".
func plural(typ string) string {
	switch {
	case strings.HasSuffix(typ, "s"):
		return typ + "es"
	case strings.HasSuffix(typ, "y") && len(typ) > 1 && !strings.ContainsRune("aeiou", rune(typ[len(typ)-2])):
		return typ[:len(typ)-1] + "ies"
	default:
		return typ + "s"
	}
}

// renameProperty renames a property of an object schema, also in its
// required list.
func renameProperty(schema map[string]any, from, to string) error {
	props, _ := schema["properties"].(map[string]any)
	prop, ok := props[from]
	if !ok {
		return fmt.Errorf("property %s: %w", from, errNotFound)
	}
	if _, exists := props[to]; exists {
		return fmt.Errorf("property %s already exists", to)
	}
	delete(props, from)
	props[to] = prop
	if required, ok := schema["required"].([]any); ok {
		for i, r := range required {
			if r == from {
				required[i] = to
			}
		}
	}
	return nil
}

// responseSchema returns the schema object of the 200 JSON response of GET
// path, following a reference to a component schema.
func responseSchema(doc map[string]any, path string) (map[string]any, error) {
	paths, _ := doc["paths"].(map[string]any)
	item, _ := paths[path].(map[string]any)
	op, _ := item["get"].(map[string]any)
	responses, _ := op["responses"].(map[string]any)
	ok, _ := responses["200"].(map[string]any)
	content, _ := ok["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	schema, _ := media["schema"].(map[string]any)
	if schema == nil {
		return nil, fmt.Errorf("response schema of GET %s: %w", path, errNotFound)
	}
	ref, isRef := schema["$ref"].(string)
	if !isRef {
		return schema, nil
	}
	name, _ := strings.CutPrefix(ref, schemaRefPrefix)
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	target, _ := schemas[name].(map[string]any)
	if target == nil {
		return nil, fmt.Errorf("schema %s: %w", ref, errNotFound)
	}
	return target, nil
}
