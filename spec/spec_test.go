package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(s), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFixSpec(t *testing.T) {
	doc := decode(t, `{
		"openapi": "3.0.4",
		"paths": {
			"/a": {"get": {"responses": {"200": {"content": {
				"application/json": {"schema": {"$ref": "#/components/schemas/Wrapper[Item]"}},
				"application/xml": {"schema": {"$ref": "#/components/schemas/Wrapper[Item]"}},
				"text/json": {"schema": {"type": "string"}}
			}}}}},
			"/b": {"get": {"responses": {"200": {"content": {
				"application/json, application/stream+json;q=0.7, text/csv;charset=UTF-8;q=0.3": {"schema": {"type": "string"}}
			}}}}},
			"/c": {"get": {"responses": {"200": {"content": {
				"text/csv": {"schema": {"type": "file"}}
			}}}}}
		},
		"components": {"schemas": {
			"Wrapper[Item]": {"type": "object", "properties": {
				"Kind": {"type": "string", "enum": ["A", "B", "A"]},
				"UpdateTime": {"type": "string", "format": "date-time"},
				"Date": {"type": "string", "format": "date"},
				"Count": {"type": "integer", "format": "int32"}
			}}
		}}
	}`)
	if err := fixSpec(doc); err != nil {
		t.Fatal(err)
	}
	want := decode(t, `{
		"openapi": "3.0.4",
		"paths": {
			"/a": {"get": {"responses": {"200": {"content": {
				"application/json": {"schema": {"$ref": "#/components/schemas/Wrapper_Item_"}}
			}}}}},
			"/b": {"get": {"responses": {"200": {"content": {
				"application/json": {"schema": {"type": "string"}}
			}}}}},
			"/c": {"get": {"responses": {"200": {"content": {
				"text/csv": {"schema": {"type": "string", "format": "binary"}}
			}}}}}
		},
		"components": {"schemas": {
			"Wrapper_Item_": {"type": "object", "properties": {
				"Kind": {"type": "string", "enum": ["A", "B"]},
				"UpdateTime": {"type": "string"},
				"Date": {"type": "string"},
				"Count": {"type": "integer", "format": "int32"}
			}}
		}}
	}`)
	if !reflect.DeepEqual(doc, want) {
		t.Errorf("fixSpec:\n got %s\nwant %s", encode(t, doc), encode(t, want))
	}
}

func TestFixSpec_schemaNameCollision(t *testing.T) {
	doc := decode(t, `{"components": {"schemas": {"A[B]": {}, "A_B_": {}}}}`)
	if err := fixSpec(doc); err == nil || !strings.Contains(err.Error(), "collision") {
		t.Fatalf("want collision error, got %v", err)
	}
}

func TestWrapODataLists(t *testing.T) {
	doc := decode(t, `{"paths": {
		"/service/odata/V2/Tourism/Attraction": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"type": "array", "items": {"$ref": "#/components/schemas/Attraction"}}}}}}}},
		"/service/odata/V2/Tourism/Attraction/{ID}": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Attraction"}}}}}}},
		"/v2/Bus/Route": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"type": "array"}}}}}}}
	}}`)
	wrapODataLists(doc)
	got := func(path string) string {
		s, err := responseSchema(doc, path)
		if err != nil {
			t.Fatal(err)
		}
		return encode(t, s)
	}
	if g := got("/service/odata/V2/Tourism/Attraction"); g != `{"properties":{"value":{"items":{"$ref":"#/components/schemas/Attraction"},"type":"array"}},"type":"object"}` {
		t.Errorf("collection not wrapped: %s", g)
	}
	paths := doc["paths"].(map[string]any)
	single := paths["/service/odata/V2/Tourism/Attraction/{ID}"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
	if g := encode(t, single); g != `{"$ref":"#/components/schemas/Attraction"}` {
		t.Errorf("single entity changed: %s", g)
	}
	if g := got("/v2/Bus/Route"); g != `{"type":"array"}` {
		t.Errorf("non-OData path changed: %s", g)
	}
}

func shipDoc(t *testing.T) map[string]any {
	return decode(t, `{
		"openapi": "3.0.4",
		"paths": {"/v3/Ship/Authority": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Wrapper_Authority_"}}}}}}}},
		"components": {"schemas": {
			"Wrapper_Authority_": {"type": "object", "required": ["Items", "VersionID"], "properties": {
				"Items": {"type": "array", "items": {"$ref": "#/components/schemas/PTX.Service.DTO.Shared.Specification.V3.Base.Authority"}},
				"VersionID": {"type": "integer"}
			}},
			"Wrapper_News_": {"type": "object", "properties": {
				"Items": {"type": "array", "items": {"$ref": "#/components/schemas/PTX.Service.DTO.Ship.Specification.V3.News"}}
			}},
			"PTX.Service.DTO.Shared.Specification.V3.Base.Authority": {"type": "object"},
			"PTX.Service.DTO.Ship.Specification.V3.News": {"type": "object"}
		}}
	}`)
}

func TestApplyPatches_items(t *testing.T) {
	doc := shipDoc(t)
	if err := applyPatches("basic/ship/v3", doc); err != nil {
		t.Fatal(err)
	}
	s, _ := responseSchema(doc, "/v3/Ship/Authority")
	if g := encode(t, s); g != `{"properties":{"Authorities":{"items":{"$ref":"#/components/schemas/PTX.Service.DTO.Shared.Specification.V3.Base.Authority"},"type":"array"},"VersionID":{"type":"integer"}},"required":["Authorities","VersionID"],"type":"object"}` {
		t.Errorf("patched schema: %s", g)
	}
	news := doc["components"].(map[string]any)["schemas"].(map[string]any)["Wrapper_News_"].(map[string]any)["properties"].(map[string]any)
	if _, ok := news["Newses"]; !ok {
		t.Errorf("want Newses, got %s", encode(t, news))
	}
	// Applying again must fail: the patch no longer matches.
	if err := applyPatches("basic/ship/v3", doc); !errors.Is(err, errNotFound) {
		t.Errorf("want errNotFound when the patch no longer applies, got %v", err)
	}
}

func TestPlural(t *testing.T) {
	for in, want := range map[string]string{
		"Route":            "Routes",
		"N1Data":           "N1Datas",
		"News":             "Newses",
		"ShipLiveBoards":   "ShipLiveBoardses",
		"Authority":        "Authorities",
		"SeatAvailability": "SeatAvailabilities",
		"Day":              "Days",
	} {
		if got := plural(in); got != want {
			t.Errorf("plural(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestApplyPatches_itemsNotNamedSchema(t *testing.T) {
	doc := decode(t, `{"components": {"schemas": {"W": {"properties": {"Items": {"type": "array", "items": {"type": "string"}}}}}}}`)
	if err := applyPatches("basic/bus/v3", doc); err == nil {
		t.Fatal("want error")
	}
}

func TestApplyPatches_noPatches(t *testing.T) {
	if err := applyPatches("basic/bus/v2", shipDoc(t)); err != nil {
		t.Fatal(err)
	}
}

func TestFindGroup(t *testing.T) {
	var cats []category
	if err := json.Unmarshal([]byte(`[
		{"code": "basic", "groups": [
			{"id": "bus-v2", "name": "公共運輸-公車", "version": "v2"},
			{"id": "bus-v3", "name": " 公共運輸-公車\u200b", "version": "v3"}
		]},
		{"code": "advanced", "groups": [{"id": "adv-bus-v2", "name": "公共運輸-公車", "version": "v2"}]}
	]`), &cats); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		t    target
		want string
	}{
		{target{Category: "basic", Group: "公共運輸-公車", Version: "v2"}, "bus-v2"},
		{target{Category: "basic", Group: "公共運輸-公車", Version: "v3"}, "bus-v3"},
		{target{Category: "advanced", Group: "公共運輸-公車", Version: "v2"}, "adv-bus-v2"},
	} {
		got, err := findGroup(cats, tc.t)
		if err != nil || got != tc.want {
			t.Errorf("findGroup(%+v) = %q, %v; want %q", tc.t, got, err, tc.want)
		}
	}
	if _, err := findGroup(cats, target{Category: "basic", Group: "公共運輸-軌道", Version: "v2"}); err == nil {
		t.Error("want error for a missing group")
	}
}

func TestSpecPath(t *testing.T) {
	for in, want := range map[string]string{
		"basic/bus/v2":        filepath.Join("basic", "bus.v2.json"),
		"advanced/rail/v2":    filepath.Join("advanced", "rail.v2.json"),
		"tourism/opendata/v2": filepath.Join("tourism", "opendata.v2.json"),
	} {
		if got := specPath(in); got != want {
			t.Errorf("specPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTargetsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, tg := range targets {
		p := specPath(tg.Out)
		if seen[p] {
			t.Errorf("duplicate output %s", p)
		}
		seen[p] = true
	}
}

func TestRun(t *testing.T) {
	var cats []map[string]any
	for _, tg := range targets {
		cats = append(cats, map[string]any{"code": tg.Category, "groups": []map[string]any{
			{"id": strings.ReplaceAll(tg.Out, "/", "-"), "name": tg.Group, "version": tg.Version},
		}})
	}
	spec := `{"openapi": "3.0.4", "paths": {}, "components": {"schemas": {"S": {"description": "<a href=\"x\">link</a>", "type": "string", "format": "date-time"}}}}`
	itemsSpec := encode(t, shipDoc(t))
	mux := http.NewServeMux()
	mux.HandleFunc("/webapi/serviceCategory/ForSwagger", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(cats)
	})
	mux.HandleFunc("/webapi/File/Swagger/V3/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "basic-ship-v3") || strings.HasSuffix(r.URL.Path, "basic-bus-v3") {
			_, _ = w.Write([]byte(itemsSpec))
			return
		}
		_, _ = w.Write([]byte(spec))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	out := t.TempDir()
	if err := run(context.Background(), srv.Client(), srv.URL, out, io.Discard); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "basic", "bus.v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "date-time") {
		t.Error("fixes were not applied")
	}
	if !strings.Contains(got, `<a href=\"x\">link</a>`) {
		t.Errorf("HTML in descriptions must not be escaped:\n%s", got)
	}
	if !strings.HasPrefix(got, "{\n  \"components\"") {
		t.Errorf("want indented output with sorted keys:\n%s", got)
	}
}

func TestRun_rejectsNonOAS3(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/webapi/serviceCategory/ForSwagger", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"code": "basic", "groups": [{"id": "x", "name": "公共運輸-公車", "version": "v2"}]}]`))
	})
	mux.HandleFunc("/webapi/File/Swagger/V3/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"swagger": "2.0"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	err := run(context.Background(), srv.Client(), srv.URL, t.TempDir(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "unexpected openapi version") {
		t.Fatalf("want openapi version error, got %v", err)
	}
}

func TestRun_httpError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := run(context.Background(), srv.Client(), srv.URL, t.TempDir(), io.Discard); err == nil {
		t.Fatal("want error")
	}
}
