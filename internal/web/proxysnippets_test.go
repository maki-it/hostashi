// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestProxySnippetsRender(t *testing.T) {
	n := &Nginx{Ctl: &testCtl{}, Listen: []string{"80"}, ControlSocket: "/run/x.sock", PIDFile: "/run/x.pid", ErrorLog: "/var/log/x", MimeTypes: "/etc/x"}

	snips := Snippets{
		Server: "location /ws/ {\n    proxy_pass https://backend.example.net/socket/;\n    proxy_read_timeout 1h;\n}\nclient_max_body_size 50m;\n",
		Root:   "proxy_read_timeout 300s;\nlocation /live/ { proxy_pass https://backend.example.net; }\n",
	}

	f, err := n.Render(Desired{Sites: []Site{
		{
			User: "app", Domains: []string{"app.example.com"}, Proxy: &agentapi.WebProxy{Target: "https://backend.example.net/base"},
			ProxyAddrs: []string{"10.0.0.5:443"}, Headers: agentapi.WebHeaders{NoSniff: true}, Snippets: snips,
		},
		{User: "gone", Domains: []string{"gone.example.com"}, Proxy: &agentapi.WebProxy{Target: "https://backend.example.net"}, Snippets: snips},
		{
			User: "node", Domains: []string{"node.example.com"}, Root: "/home/node/htdocs", Home: "/home/node", App: &agentapi.WebApp{Port: 20001},
			Snippets: Snippets{Server: "location /ws/ { proxy_pass http://127.0.0.1:20001/ws/; proxy_read_timeout 1h; }\nclient_max_body_size 10m;\n"},
		},
	}}, 1)
	if err != nil {
		t.Fatal(err)
	}

	conf := string(f.Content["sites/app.conf"])
	for _, want := range []string{"root /nonexistent;", "include snippets/app-server.conf;", "include snippets/app-root.conf;\n        proxy_pass https://hostashi_proxy_617070/base/;"} {
		if !strings.Contains(conf, want) {
			t.Errorf("app.conf lacks %q:\n%s", want, conf)
		}
	}

	if strings.Contains(conf, "client_max_body_size 0;") {
		t.Errorf("app.conf keeps its own upload limit next to the snippet's:\n%s", conf)
	}

	server := string(f.Content["snippets/app-server.conf"])
	for _, want := range []string{
		"proxy_pass https://hostashi_proxy_617070/socket/;", "proxy_http_version 1.1;", "proxy_set_header Host $host;",
		"proxy_set_header Connection $hostashi_connection_upgrade;", "proxy_ssl_name backend.example.net;", "proxy_ssl_verify on;",
		"proxy_ssl_trusted_certificate /etc/ssl/certs/ca-certificates.crt;", "proxy_hide_header X-Content-Type-Options;",
		"proxy_read_timeout 1h;", "client_max_body_size 50m;",
	} {
		if strings.Count(server, want) != 1 {
			t.Errorf("server snippet: %q not exactly once:\n%s", want, server)
		}
	}

	if strings.Contains(server, "backend.example.net/") {
		t.Errorf("server snippet passes to the name, not the checked upstream:\n%s", server)
	}

	if root := string(f.Content["snippets/app-root.conf"]); !strings.Contains(root, "proxy_pass https://hostashi_proxy_617070;") {
		t.Errorf("root snippet:\n%s", root)
	}

	// Without an address the own target answers 502, as "location /" does.
	if gone := string(f.Content["snippets/gone-server.conf"]); !strings.Contains(gone, "return 502;") || strings.Contains(gone, "proxy_pass") {
		t.Errorf("gone server snippet:\n%s", gone)
	}

	// App sites render their server snippet too (it was left out before
	// ADR-0086), and the own port gets the app's lines.
	node := string(f.Content["sites/node.conf"])
	if !strings.Contains(node, "include snippets/node-server.conf;") || strings.Contains(node, "client_max_body_size 0;") {
		t.Errorf("node.conf:\n%s", node)
	}

	if s := string(f.Content["snippets/node-server.conf"]); !strings.Contains(s, "proxy_pass http://127.0.0.1:20001/ws/;") || !strings.Contains(s, "proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;") {
		t.Errorf("node server snippet:\n%s", s)
	}
}

func TestProxySnippetsValidate(t *testing.T) {
	p := func(sn Snippets) Site {
		return Site{User: "ab", Domains: []string{"a.example.com"}, Proxy: &agentapi.WebProxy{Target: "http://backend.example.net"}, ProxyAddrs: []string{"10.0.0.5:80"}, Snippets: sn}
	}

	if err := (Desired{Sites: []Site{p(Snippets{Server: "add_header X-A b;"})}}).Validate(); err != nil {
		t.Errorf("proxy site with a snippet: %v", err)
	}

	for name, s := range map[string]Site{
		"redirect": {
			User: "ab", Domains: []string{"a.example.com"}, Redirect: &agentapi.WebRedirect{Target: "https://b.example.com", Status: 301},
			Snippets: Snippets{Server: "add_header X-A b;"},
		},
		"file":       p(Snippets{Server: "location /x/ { alias /etc/; }"}),
		"own header": p(Snippets{Root: "proxy_set_header Host evil.example;"}),
		"own pass":   p(Snippets{Root: "proxy_pass http://backend.example.net;"}),
		"with home":  {User: "ab", Domains: []string{"a.example.com"}, Home: "/home/a", Proxy: &agentapi.WebProxy{Target: "http://backend.example.net"}},
	} {
		want := map[string]string{
			"redirect": "redirect site has no snippets", "file": "has no files", "own header": "Hostashi sets the Host header",
			"own pass": "Hostashi sets proxy_pass", "with home": "has no root",
		}[name]

		if err := (Desired{Sites: []Site{s}}).Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}

// TestProxySnippetsServed passes a snippet location of a reverse proxy
// site through the real nginx to the site's own target.
func TestProxySnippetsServed(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	ln, err := net.Listen("tcp", outsideAddr(t)+":0")
	if err != nil {
		t.Skip(err)
	}

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s %s %s", r.Host, r.URL.RequestURI(), r.Header.Get("X-Forwarded-Host"))
	})}

	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })

	addr := ln.Addr().String()

	if _, err := e.r.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	app := Site{
		User: "app", Domains: []string{"app.example.com"}, Proxy: &agentapi.WebProxy{Target: "http://backend.example.net/base"}, ProxyAddrs: []string{addr},
		Snippets: Snippets{
			Server: "location /ws/ {\n    proxy_pass http://backend.example.net/socket/;\n    proxy_read_timeout 1h;\n    add_header X-Snippet ws;\n}\nlocation /nofile/ { add_header X-B b; }\nclient_max_body_size 1m;\n",
			Root:   "proxy_read_timeout 120s;\nadd_header X-Root yes;\n",
		},
	}

	if _, err := e.r.Apply(ctx, Desired{Sites: []Site{app}}); err != nil {
		t.Fatal(err)
	}

	code, h, body := e.fetchFull(t, "app.example.com", "/ws/chat?x=1")
	if code != http.StatusOK || body != "app.example.com /socket/chat?x=1 app.example.com" || h.Get("X-Snippet") != "ws" {
		t.Errorf("own target: %d %q %v", code, body, h)
	}

	code, h, body = e.fetchFull(t, "app.example.com", "/a")
	if code != http.StatusOK || body != "app.example.com /base/a app.example.com" || h.Get("X-Root") != "yes" {
		t.Errorf("location /: %d %q %v", code, body, h)
	}

	// No root: a location without proxy_pass serves nothing.
	if code, _, _ := e.fetchFull(t, "app.example.com", "/nofile/index.html"); code != http.StatusNotFound {
		t.Errorf("location without proxy_pass: %d", code)
	}
}
