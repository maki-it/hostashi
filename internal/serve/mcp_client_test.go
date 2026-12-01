// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// bearerTransport adds the token to every request of the MCP client.
type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)

	return http.DefaultTransport.RoundTrip(r)
}

// TestMCPWithTheSDKClient talks to the endpoint with the official client,
// as an assistant would: connect, list the tools, call one.
func TestMCPWithTheSDKClient(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"alpha","php":"8.4","domains":["alpha.example"]}`}); rec.Code >= 300 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	tok := e.createToken(t, c, mcpTokenBody("mcp:use", "sites:read"))

	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)

	sess, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   srv.URL + MCPPath,
		HTTPClient: &http.Client{Transport: bearerTransport{token: tok.Token}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = sess.Close() })

	tools, err := sess.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) == 0 {
		t.Fatalf("list: %v %v", tools, err)
	}

	res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_site", Arguments: map[string]any{"site": "alpha"}})
	if err != nil || res.IsError {
		t.Fatalf("call: %+v %v", res, err)
	}

	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "alpha.example") {
		t.Fatalf("content: %+v", res.Content)
	}
}
