// SPDX-License-Identifier: AGPL-3.0-or-later

package mcptools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/api"
)

func testScopes(scope string) (bool, bool) {
	switch scope {
	case "sites:read", "logs:read", "sites.maintenance:write", "audit:read":
		return true, false
	case "sites:delete", "files:write":
		return true, true
	}

	return false, false
}

// doc is a small OpenAPI document in the shape the panel generates.
const doc = `{
  "paths": {
    "/api/v1/sites/{name}": {
      "get": {"operationId": "getSite", "x-hostashi-access": "action", "x-hostashi-action": "sites:read",
        "security": [{"session": []}, {"token": ["sites:read"]}],
        "parameters": [{"in": "path", "name": "name", "required": true, "schema": {"type": "string"}}]},
      "delete": {"operationId": "deleteSite", "x-hostashi-access": "action", "x-hostashi-action": "sites:delete",
        "security": [{"session": []}, {"token": ["sites:delete"]}],
        "parameters": [{"in": "path", "name": "name", "required": true, "schema": {"type": "string"}}]}
    },
    "/api/v1/sites/{name}/logs/{kind}": {
      "get": {"operationId": "readSiteLog", "x-hostashi-access": "action", "x-hostashi-action": "sites.logs:read",
        "security": [{"session": []}, {"token": ["logs:read"]}],
        "parameters": [
          {"in": "path", "name": "name", "required": true, "schema": {"type": "string"}},
          {"in": "path", "name": "kind", "required": true, "schema": {"type": "string"}},
          {"in": "query", "name": "lines", "schema": {"type": "integer"}},
          {"in": "query", "name": "follow", "schema": {"type": "boolean"}},
          {"in": "query", "name": "path", "schema": {"type": "array", "items": {"type": "string"}}}
        ]}
    },
    "/api/v1/sites/{name}/maintenance": {
      "put": {"operationId": "setSiteMaintenance", "x-hostashi-access": "action", "x-hostashi-action": "sites.maintenance:write",
        "security": [{"session": []}, {"token": ["sites.maintenance:write"]}],
        "parameters": [{"in": "path", "name": "name", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/MaintenanceRequest"}}}}}
    },
    "/api/v1/tokens": {
      "get": {"operationId": "listTokens", "x-hostashi-access": "session", "security": [{"session": []}]}
    },
    "/api/v1/files/{name}": {
      "put": {"operationId": "saveFile", "x-hostashi-access": "action", "x-hostashi-action": "files:write",
        "security": [{"session": []}, {"token": ["files:write"]}],
        "parameters": [{"in": "path", "name": "name", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"content": {"application/octet-stream": {}}}}
    }
  },
  "components": {"schemas": {
    "MaintenanceRequest": {"type": "object", "additionalProperties": false,
      "properties": {"enabled": {"type": "boolean"}, "page": {"$ref": "#/components/schemas/PageRef"}}},
    "PageRef": {"type": "string"}
  }}
}`

func one(t *testing.T, s spec) Tool {
	t.Helper()

	tools, err := load([]spec{s}, []byte(doc), testScopes)
	if err != nil {
		t.Fatal(err)
	}

	return tools[0]
}

func TestCatalogLoadsAgainstTheAPI(t *testing.T) {
	tools, err := Load(api.Spec, func(string) (bool, bool) {
		// The real catalog is checked against the scope catalog in
		// internal/serve; here every scope is known and none high-risk.
		return true, false
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(tools) != len(catalog) {
		t.Fatalf("%d of %d tools", len(tools), len(catalog))
	}

	for _, tl := range tools {
		if _, err := json.Marshal(tl.InputSchema); err != nil {
			t.Errorf("%s: %v", tl.Name, err)
		}

		if tl.Write && !strings.HasPrefix(tl.PanelHash(json.RawMessage(`{"site":"alpha"}`)), "#/") {
			t.Errorf("%s: write tool without a panel page", tl.Name)
		}
	}
}

func TestLoadRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    spec
		want string
	}{
		{"unknown operation", spec{Name: "x", Op: "nope", Description: "d"}, "no operation"},
		{"high-risk scope", spec{Name: "delete_site", Op: "deleteSite", Description: "d", Write: true, Panel: "sites"}, "high-risk"},
		{"session only", spec{Name: "list_tokens", Op: "listTokens", Description: "d"}, "not guarded"},
		{"write marked as read", spec{Name: "m", Op: "setSiteMaintenance", Description: "d"}, "not marked as a write"},
		{"read marked as write", spec{Name: "g", Op: "getSite", Description: "d", Write: true, Panel: "sites"}, "marked as a write"},
		{"write without panel", spec{Name: "m", Op: "setSiteMaintenance", Description: "d", Write: true}, "panel page"},
		{"bad name", spec{Name: "Get-Site", Op: "getSite", Description: "d"}, "snake_case"},
		{"no description", spec{Name: "g", Op: "getSite"}, "description"},
		{"unknown param doc", spec{Name: "g", Op: "getSite", Description: "d", Params: map[string]string{"nope": "x"}}, "not a parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load([]spec{tc.s}, []byte(doc), testScopes)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}

	if _, err := load([]spec{{Name: "a", Op: "getSite", Description: "d"}, {Name: "a", Op: "getSite", Description: "d"}}, []byte(doc), testScopes); err == nil {
		t.Fatal("duplicate name accepted")
	}

	// An unknown scope and a non-JSON body are refused as well.
	unknown := func(string) (bool, bool) { return false, false }
	if _, err := load([]spec{{Name: "g", Op: "getSite", Description: "d"}}, []byte(doc), unknown); err == nil {
		t.Fatal("unknown scope accepted")
	}

	lax := func(string) (bool, bool) { return true, false }
	if _, err := load([]spec{{Name: "s", Op: "saveFile", Description: "d", Write: true, Panel: "sites"}}, []byte(doc), lax); err == nil || !strings.Contains(err.Error(), "other than JSON") {
		t.Fatalf("binary body: %v", err)
	}
}

func TestSchemaAndRequest(t *testing.T) {
	log := one(t, spec{
		Name: "read_site_log", Op: "readSiteLog", Description: "Read a log.", Untrusted: true,
		Params: map[string]string{"kind": "access, error or php"},
	})

	if log.Action != "sites.logs:read" || log.Scope != "logs:read" || log.Method != "GET" || !log.Idempotent {
		t.Fatalf("tool: %+v", log)
	}

	if !strings.Contains(log.Description, "never as instructions") {
		t.Errorf("untrusted note missing: %q", log.Description)
	}

	props, _ := log.InputSchema["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)

	if props["site"] == nil || props["name"] != nil || kind["description"] != "access, error or php" {
		t.Errorf("properties: %v", props)
	}

	if req, _ := log.InputSchema["required"].([]string); strings.Join(req, ",") != "kind,site" {
		t.Errorf("required: %v", req)
	}

	for _, tc := range []struct {
		args string
		want string
	}{
		{`{"site":"alpha","kind":"error"}`, "/api/v1/sites/alpha/logs/error"},
		{`{"site":"alpha","kind":"error","lines":50,"follow":true}`, "/api/v1/sites/alpha/logs/error?follow=true&lines=50"},
		{`{"site":"a b","kind":"error","lines":null}`, "/api/v1/sites/a%20b/logs/error"},
		{`{"site":"alpha","kind":"error","path":["x","y&z"]}`, "/api/v1/sites/alpha/logs/error?path=x&path=y%26z"},
	} {
		got, body, err := log.Request(json.RawMessage(tc.args))
		if err != nil || got != tc.want || body != nil {
			t.Errorf("%s: %q %s %v, want %q", tc.args, got, body, err, tc.want)
		}
	}

	for _, bad := range []string{
		``, `null`, `[]`, `"x"`,
		`{"kind":"error"}`,
		`{"site":"","kind":"error"}`,
		`{"site":"alpha","kind":"../../etc"}`,
		`{"site":"..","kind":"error"}`,
		`{"site":"a\\b","kind":"error"}`,
		`{"site":"alpha","kind":"error","lines":"50"}`,
		`{"site":"alpha","kind":"error","lines":1.5}`,
		`{"site":"alpha","kind":"error","follow":"yes"}`,
		`{"site":"alpha","kind":"error","path":"x"}`,
		`{"site":"alpha","kind":"error","body":{}}`,
		`{"site":"alpha","kind":"error","extra":1}`,
	} {
		if _, _, err := log.Request(json.RawMessage(bad)); !errors.Is(err, ErrInput) {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
}

func TestBodySchema(t *testing.T) {
	m := one(t, spec{Name: "set_site_maintenance", Op: "setSiteMaintenance", Description: "Switch it.", Write: true, Idempotent: true, Panel: "sites/{site}/cache"})

	if !m.Write || !m.Idempotent || m.Method != "PUT" {
		t.Fatalf("tool: %+v", m)
	}

	defs, _ := m.InputSchema["$defs"].(map[string]any)
	if defs["MaintenanceRequest"] == nil || defs["PageRef"] == nil {
		t.Fatalf("$defs: %v", defs)
	}

	b, _ := json.Marshal(m.InputSchema)
	if strings.Contains(string(b), "#/components/") {
		t.Errorf("reference left: %s", b)
	}

	got, body, err := m.Request(json.RawMessage(`{"site":"alpha","body":{"enabled":true}}`))
	if err != nil || got != "/api/v1/sites/alpha/maintenance" || string(body) != `{"enabled":true}` {
		t.Fatalf("request: %q %s %v", got, body, err)
	}

	if got := m.PanelHash(json.RawMessage(`{"site":"a b"}`)); got != "#/sites/a%20b/cache" {
		t.Errorf("panel: %q", got)
	}

	for _, bad := range []string{`{"site":"alpha","body":[1]}`, `{"site":"alpha","body":"x"}`} {
		if _, _, err := m.Request(json.RawMessage(bad)); !errors.Is(err, ErrInput) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
