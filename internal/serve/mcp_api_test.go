// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/store"
)

// mcpDo sends one JSON-RPC message to the MCP endpoint.
func (e *apiEnv) mcpDo(t *testing.T, header map[string]string, method string, params any) *httptest.ResponseRecorder {
	t.Helper()

	msg := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		msg["params"] = params
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}

	h := map[string]string{"Accept": "application/json, text/event-stream"}
	for k, v := range header {
		h[k] = v
	}

	return e.do(t, reqOpts{method: "POST", path: MCPPath, body: string(b), header: h})
}

type mcpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func mcpResult(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()

	if rec.Code != http.StatusOK {
		t.Fatalf("mcp: %d %s", rec.Code, rec.Body)
	}

	var r mcpReply
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || r.Error != nil {
		t.Fatalf("mcp reply: %v %s", err, rec.Body)
	}

	if err := json.Unmarshal(r.Result, v); err != nil {
		t.Fatalf("mcp result: %v %s", err, r.Result)
	}
}

type mcpToolsList struct {
	Tools []struct {
		Name        string         `json:"name"`
		InputSchema map[string]any `json:"inputSchema"`
		Annotations struct {
			ReadOnly bool `json:"readOnlyHint"`
		} `json:"annotations"`
	} `json:"tools"`
}

func (l mcpToolsList) names() []string {
	out := make([]string, 0, len(l.Tools))
	for _, x := range l.Tools {
		out = append(out, x.Name)
	}

	slices.Sort(out)

	return out
}

type mcpCallResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Structured *mcpResultJSON `json:"structuredContent"`
}

func (e *apiEnv) mcpTools(t *testing.T, tok string) mcpToolsList {
	t.Helper()

	var l mcpToolsList
	mcpResult(t, e.mcpDo(t, bearerHeader(tok), "tools/list", nil), &l)

	return l
}

func (e *apiEnv) mcpCall(t *testing.T, tok, tool string, args any) mcpCallResult {
	t.Helper()

	var r mcpCallResult
	mcpResult(t, e.mcpDo(t, bearerHeader(tok), "tools/call", map[string]any{"name": tool, "arguments": args}), &r)

	return r
}

func mcpTokenBody(scopes ...string) string {
	return tokenBody(scopes)
}

func TestMCPToolsLoad(t *testing.T) {
	tools := mcpToolList()
	if len(tools) < 10 {
		t.Fatalf("only %d tools", len(tools))
	}

	risk := map[string]bool{}
	for _, s := range auth.Scopes() {
		risk[s.Name] = s.HighRisk
	}

	for _, tl := range tools {
		// Each tool's route is in the route matrix with the same action,
		// so the action the tool list is filtered by is the one the route
		// checks.
		if got := routeAccess[tl.Method+" "+tl.Path]; string(got) != tl.Action {
			t.Errorf("%s: route %s %s has action %q in the matrix, the document says %q", tl.Name, tl.Method, tl.Path, got, tl.Action)
		}

		if authz.SessionOnly(authz.Action(tl.Action)) || risk[tl.Scope] || authz.ScopeOf(authz.Action(tl.Action)) != tl.Scope {
			t.Errorf("%s: action %s, scope %s may not be a tool", tl.Name, tl.Action, tl.Scope)
		}

		// No tool may read a secret. These routes return values that are.
		for _, secret := range []string{"getSiteAppEnv", "getSiteGit", "getMailSettings", "listTokens", "downloadFile", "downloadZip", "exportAudit"} {
			if tl.OperationID == secret {
				t.Errorf("%s maps to %s, which returns secrets or files", tl.Name, secret)
			}
		}
	}
}

func TestMCPEndpoint(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)

	for _, s := range []string{"alpha", "beta"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"` + s + `","php":"8.4","domains":["` + s + `.example"]}`}); rec.Code >= 300 {
			t.Fatalf("create %s: %d %s", s, rec.Code, rec.Body)
		}
	}

	// A session is refused: no web page can make a browser an MCP client.
	if rec := e.do(t, reqOpts{
		method: "POST", path: MCPPath, cookie: c, body: `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		header: map[string]string{"Accept": "application/json, text/event-stream"},
	}); rec.Code != http.StatusForbidden || errCode(t, rec) != "token_required" {
		t.Fatalf("session: %d %s", rec.Code, rec.Body)
	}

	// A token without mcp:use cannot use the endpoint, whatever else it has.
	plain := e.createToken(t, c, mcpTokenBody("sites:read", "services:read"))
	if rec := e.mcpDo(t, bearerHeader(plain.Token), "tools/list", nil); rec.Code != http.StatusForbidden || errCode(t, rec) != "insufficient_scope" {
		t.Fatalf("token without mcp:use: %d %s", rec.Code, rec.Body)
	}

	// A cross-site request is refused before the token is looked at.
	tok := e.createToken(t, c, mcpTokenBody("mcp:use", "sites:read"))
	h := bearerHeader(tok.Token)
	h["Origin"] = "https://evil.example"

	if rec := e.mcpDo(t, h, "tools/list", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site: %d %s", rec.Code, rec.Body)
	}

	// A client that does not accept JSON gets the panel's JSON error.
	if rec := e.do(t, reqOpts{method: "POST", path: MCPPath, body: `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, header: bearerHeader(tok.Token)}); rec.Code != http.StatusBadRequest || errCode(t, rec) != "mcp_bad_request" {
		t.Fatalf("no Accept: %d %s", rec.Code, rec.Body)
	}

	// GET and DELETE do not exist: the endpoint is stateless.
	for _, m := range []string{"GET", "DELETE"} {
		if rec := e.do(t, reqOpts{method: m, path: MCPPath, header: bearerHeader(tok.Token)}); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d %s", m, rec.Code, rec.Body)
		}
	}

	var init struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}

	mcpResult(t, e.mcpDo(t, bearerHeader(tok.Token), "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "1"},
	}), &init)

	if init.ServerInfo.Name != "hostashi" || !strings.Contains(init.Instructions, "list_sites") {
		t.Fatalf("initialize: %+v", init)
	}

	// The tool list follows the token's scopes: sites:read gives the site
	// reads and nothing of the server.
	l := e.mcpTools(t, tok.Token)
	names := l.names()

	for _, want := range []string{"get_site", "get_site_certificate", "get_panel_certificate", "list_parked_domains", "list_site_deploys", "list_sites"} {
		if !slices.Contains(names, want) {
			t.Errorf("tool %s missing from %v", want, names)
		}
	}

	for _, not := range []string{"list_services", "run_doctor", "list_audit_log", "read_site_log", "get_backup_status"} {
		if slices.Contains(names, not) {
			t.Errorf("tool %s offered without its scope: %v", not, names)
		}
	}

	for _, x := range l.Tools {
		if !x.Annotations.ReadOnly {
			t.Errorf("%s is not marked read-only", x.Name)
		}

		if x.Name == "get_site" {
			props, _ := x.InputSchema["properties"].(map[string]any)
			if _, ok := props["site"]; !ok || x.InputSchema["additionalProperties"] != false {
				t.Errorf("get_site schema: %v", x.InputSchema)
			}
		}
	}

	// A call is served by the route, with its answer as data.
	r := e.mcpCall(t, tok.Token, "get_site", map[string]any{"site": "alpha"})
	if r.IsError || r.Structured == nil || r.Structured.Status != http.StatusOK || !strings.Contains(string(r.Structured.Data), `"alpha"`) {
		t.Fatalf("get_site: %+v", r)
	}

	// The panel's and the parked domains' certificates are readable too.
	for _, tool := range []string{"get_panel_certificate", "list_parked_domains"} {
		if r := e.mcpCall(t, tok.Token, tool, nil); r.IsError || r.Structured == nil || r.Structured.Status != http.StatusOK {
			t.Errorf("%s: %+v", tool, r)
		}
	}

	r = e.mcpCall(t, tok.Token, "list_sites", nil)
	if r.IsError || !strings.Contains(r.Content[0].Text, "beta") {
		t.Fatalf("list_sites: %+v", r)
	}

	// Errors of the route come back as a tool error the model can read.
	r = e.mcpCall(t, tok.Token, "get_site", map[string]any{"site": "nosuch"})
	if !r.IsError || r.Structured == nil || r.Structured.Status != http.StatusNotFound {
		t.Fatalf("missing site: %+v", r)
	}

	// Bad arguments never reach a route.
	for _, args := range []map[string]any{
		{},
		{"site": ""},
		{"site": "../alpha"},
		{"site": "alpha/../beta"},
		{"site": "alpha", "extra": 1},
		{"site": 7},
	} {
		if r := e.mcpCall(t, tok.Token, "get_site", args); !r.IsError || r.Structured != nil {
			t.Errorf("%v: %+v", args, r)
		}
	}

	// A tool the token cannot see cannot be called either.
	var rep mcpReply

	rec := e.mcpDo(t, bearerHeader(tok.Token), "tools/call", map[string]any{"name": "list_services", "arguments": map[string]any{}})
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}

	if rep.Error == nil {
		var cr mcpCallResult
		if json.Unmarshal(rep.Result, &cr) != nil || !cr.IsError {
			t.Fatalf("hidden tool called: %s", rec.Body)
		}
	}

	// A token limited to one site sees only that site, and no tool that
	// spans the server.
	limited := e.createToken(t, c, `{"name":"one","scopes":["mcp:use","sites:read","services:read"],"sites":["alpha"],"expiresInDays":1}`)
	ln := e.mcpTools(t, limited.Token).names()

	if slices.Contains(ln, "list_services") || slices.Contains(ln, "get_dashboard") || slices.Contains(ln, "get_panel_certificate") || slices.Contains(ln, "list_parked_domains") || !slices.Contains(ln, "get_site") {
		t.Fatalf("site token tools: %v", ln)
	}

	if r := e.mcpCall(t, limited.Token, "get_site", map[string]any{"site": "beta"}); !r.IsError || r.Structured == nil || r.Structured.Status != http.StatusNotFound {
		t.Fatalf("other site: %+v", r)
	}

	if r := e.mcpCall(t, limited.Token, "list_sites", nil); r.IsError || strings.Contains(r.Content[0].Text, "beta") {
		t.Fatalf("site list of a limited token: %+v", r)
	}

	// The role still applies: a user's token with every read scope gets no
	// server tools, and only granted sites.
	gina, uid := matrixLogin(t, e, c, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: c, body: `{"sites":["alpha"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	gt := e.createToken(t, gina, mcpTokenBody("mcp:use", "sites:read", "logs:read"))
	gn := e.mcpTools(t, gt.Token).names()

	if slices.Contains(gn, "list_services") || slices.Contains(gn, "run_doctor") || slices.Contains(gn, "get_panel_certificate") || slices.Contains(gn, "list_parked_domains") || !slices.Contains(gn, "read_site_log") {
		t.Fatalf("user tools: %v", gn)
	}

	if r := e.mcpCall(t, gt.Token, "get_site", map[string]any{"site": "beta"}); !r.IsError || r.Structured.Status != http.StatusNotFound {
		t.Fatalf("user, other site: %+v", r)
	}
}

func TestMCPAuditMarksTheTool(t *testing.T) {
	e := newAPI(t)
	ctx := store.WithMCPTool(t.Context(), "set_site_maintenance")

	if err := e.st.Audit(ctx, nil, "test.action", "alpha", map[string]string{"a": "b"}); err != nil {
		t.Fatal(err)
	}

	got, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "test.action"}, 0, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("entries: %v %v", got, err)
	}

	var d map[string]string
	if err := json.Unmarshal(got[0].Detail, &d); err != nil || d["via"] != "mcp" || d["mcpTool"] != "set_site_maintenance" || d["a"] != "b" {
		t.Fatalf("detail: %s", got[0].Detail)
	}
}

func TestMCPRateLimit(t *testing.T) {
	l := newMCPLimiters()
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	for i := range mcpBurst {
		if !l.allow(1) {
			t.Fatalf("call %d refused", i)
		}
	}

	if l.allow(1) {
		t.Fatal("burst not limited")
	}

	// Another token has its own budget.
	if !l.allow(2) {
		t.Fatal("token 2 refused")
	}

	// One call per second comes back.
	now = now.Add(time.Second)

	if !l.allow(1) || l.allow(1) {
		t.Fatal("refill")
	}

	// Idle limiters are dropped.
	now = now.Add(mcpLimiterIdle + time.Minute)

	l.allow(3)

	if len(l.byID) != 1 {
		t.Fatalf("limiters kept: %d", len(l.byID))
	}
}

func TestMCPRecorderLimit(t *testing.T) {
	rec := &mcpRecorder{header: http.Header{}, limit: 4}

	if n, err := rec.Write([]byte("1234")); n != 4 || err != nil {
		t.Fatal(n, err)
	}

	if _, err := rec.Write([]byte("5")); err == nil || !rec.over {
		t.Fatal("limit not enforced")
	}
}

func TestMCPWriteTools(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"alpha","php":"8.4","domains":["alpha.example"]}`}); rec.Code >= 300 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	// Read scopes alone offer no write tool.
	ro := e.createToken(t, c, mcpTokenBody("mcp:use", "sites:read"))
	if n := e.mcpTools(t, ro.Token).names(); slices.Contains(n, "set_site_maintenance") || slices.Contains(n, "purge_site_page_cache") {
		t.Fatalf("write tool without its scope: %v", n)
	}

	tok := e.createToken(t, c, mcpTokenBody("mcp:use", "sites:read", "sites.maintenance:write", "pagecache:purge", "audit:read"))
	l := e.mcpTools(t, tok.Token)

	for _, x := range l.Tools {
		if x.Name == "set_site_maintenance" && x.Annotations.ReadOnly {
			t.Error("set_site_maintenance is marked read-only")
		}
	}

	r := e.mcpCall(t, tok.Token, "set_site_maintenance", map[string]any{"site": "alpha", "body": map[string]any{"enabled": true}})
	if r.IsError || r.Structured == nil || r.Structured.Panel != testPublicURL+"/#/sites/alpha" {
		t.Fatalf("maintenance on: %+v", r)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha", cookie: c}); !strings.Contains(rec.Body.String(), `"maintenance":{"enabled":true`) {
		t.Fatalf("site after the call: %s", rec.Body)
	}

	// The body is checked by the route as for any API call.
	if r := e.mcpCall(t, tok.Token, "set_site_maintenance", map[string]any{"site": "alpha", "body": map[string]any{"enabled": true, "nope": 1}}); !r.IsError || r.Structured == nil || r.Structured.Panel != "" {
		t.Fatalf("bad body: %+v", r)
	}

	// A route's refusal reaches the model: the page cache is off.
	if r := e.mcpCall(t, tok.Token, "purge_site_page_cache", map[string]any{"site": "alpha"}); !r.IsError || r.Structured.Status != http.StatusUnprocessableEntity {
		t.Fatalf("purge while off: %+v", r)
	}

	// The change is in the audit log, marked as made through MCP, and the
	// filter finds it.
	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/audit?via=mcp", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mcpTool":"set_site_maintenance"`) || !strings.Contains(rec.Body.String(), `"via":"mcp"`) {
		t.Fatalf("audit via=mcp: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/audit?via=panel", cookie: c}); rec.Code != http.StatusBadRequest {
		t.Fatalf("via=panel: %d %s", rec.Code, rec.Body)
	}

	// The model can read the audit log through MCP as well.
	if r := e.mcpCall(t, tok.Token, "list_audit_log", map[string]any{"action": "site"}); r.IsError || !strings.Contains(r.Content[0].Text, "set_site_maintenance") {
		t.Fatalf("audit through mcp: %+v", r)
	}

	if r := e.mcpCall(t, tok.Token, "set_site_maintenance", map[string]any{"site": "alpha", "body": map[string]any{"enabled": false}}); r.IsError {
		t.Fatalf("maintenance off: %+v", r)
	}
}
