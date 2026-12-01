// SPDX-License-Identifier: AGPL-3.0-or-later

package snippet

import (
	"errors"
	"strings"
	"testing"
)

var proxySite = Site{NoFiles: true, Upstream: "https://app.internal:8443"}

var appSite = Site{Home: "/home/node", Upstream: "http://127.0.0.1:20001"}

func TestProxySiteAccepts(t *testing.T) {
	cases := map[Slot]map[string]string{
		SlotServer: {
			"websocket": `location /ws/ {
    proxy_pass https://app.internal:8443;
    proxy_read_timeout 1h;
    proxy_send_timeout 1h;
}`,
			"own target with path": `location /socket/ { proxy_pass https://APP.internal:8443/socket/; }`,
			"other host":           `location /api/ { proxy_pass https://api.example.com/; proxy_set_header Host api.example.com; }`,
			"own extra header":     `location /x/ { proxy_pass https://app.internal:8443; proxy_set_header X-Tenant shop; }`,
			"headers":              `add_header X-Robots-Tag noindex always;`,
			"return":               `location = /old { return 301 /new; }`,
			"basic auth switch":    `location /admin/ { auth_basic off; }`,
			// Another port or scheme is not the own target: the ADR-0029
			// rule applies, and the snippet sets its own headers.
			"other port":   `location /x/ { proxy_pass https://app.internal:9443; proxy_set_header Host app.internal; }`,
			"other scheme": `location /x/ { proxy_pass http://app.internal:8443; proxy_http_version 1.1; }`,
		},
		SlotRoot: {
			"timeout":      `proxy_read_timeout 300s;`,
			"extra header": `proxy_set_header X-Tenant shop;`,
			"buffering":    `proxy_buffering off;`,
			"nested own":   `location /ws/ { proxy_pass https://app.internal:8443; proxy_read_timeout 1h; }`,
		},
	}

	for slot, srcs := range cases {
		for name, src := range srcs {
			t.Run(string(slot)+"/"+name, func(t *testing.T) {
				if _, err := Check(src, slot, proxySite); err != nil {
					t.Fatalf("Check: %v", err)
				}
			})
		}
	}
}

func TestProxySiteRejects(t *testing.T) {
	cases := map[string]struct {
		slot      Slot
		src, want string
	}{
		"root":           {SlotServer, `location /x/ { root /home/shop; }`, "has no files"},
		"alias":          {SlotServer, `location /x/ { alias /var/www/; }`, "has no files"},
		"try files":      {SlotServer, `location /x/ { try_files $uri =404; }`, "has no files"},
		"index":          {SlotServer, `index index.html;`, "has no files"},
		"autoindex":      {SlotServer, `location /x/ { autoindex on; }`, "has no files"},
		"auth file":      {SlotServer, `auth_basic_user_file /etc/shadow;`, "has no files"},
		"fastcgi":        {SlotServer, `location ~ \.php$ { fastcgi_pass unix:/run/php.sock; }`, "has no files"},
		"own in if":      {SlotServer, `location /x/ { if ($arg_a) { proxy_pass https://app.internal:8443; } }`, "directly inside a location"},
		"own at server":  {SlotServer, `proxy_pass https://app.internal:8443;`, "directly inside a location"},
		"own in except":  {SlotServer, `location /x/ { limit_except GET { proxy_pass https://app.internal:8443; } }`, "directly inside a location"},
		"own host twice": {SlotServer, `location /x/ { proxy_pass https://app.internal:8443; proxy_set_header host other; }`, "Hostashi sets the host header"},
		"own version":    {SlotServer, `location /x/ { proxy_pass https://app.internal:8443; proxy_http_version 1.0; }`, "Hostashi sets proxy_http_version"},
		"own forwarded":  {SlotServer, `location /x/ { proxy_pass https://app.internal:8443; proxy_set_header X-Forwarded-For 1.2.3.4; }`, "X-Forwarded-For header"},
		"own variable":   {SlotServer, `location /x/ { proxy_pass https://app.internal:8443/$arg_p; }`, "variables are not allowed"},
		"prefix trick":   {SlotServer, `location /x/ { proxy_pass https://app.internal:84430; }`, "invalid port"},
		"userinfo trick": {SlotServer, `location /x/ { proxy_pass https://app.internal:8443@evil.example; }`, "invalid port"},
		"root pass":      {SlotRoot, `proxy_pass https://api.example.com;`, `Hostashi sets proxy_pass in "location /" itself`},
		"root version":   {SlotRoot, `proxy_http_version 1.0;`, `Hostashi sets proxy_http_version`},
		"root host":      {SlotRoot, `proxy_set_header Host example.com;`, `Hostashi sets the Host header`},
		"root upgrade":   {SlotRoot, `proxy_set_header Upgrade $http_upgrade;`, `the Upgrade header`},
		"panel socket":   {SlotServer, `location /x { proxy_pass http://unix:/run/hostashi-panel.sock:; }`, "unix sockets"},
		"include":        {SlotServer, `include /etc/shadow;`, `"include" is not allowed`},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Check(c.src, c.slot, proxySite)

			var se *Error
			if !errors.As(err, &se) {
				t.Fatalf("Check = %v, want *Error", err)
			}

			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check = %v, want %q", err, c.want)
			}
		})
	}
}

func TestAppSiteOwnTarget(t *testing.T) {
	if _, err := Check(`location /ws/ { proxy_pass http://127.0.0.1:20001; proxy_read_timeout 1h; }`, SlotServer, appSite); err != nil {
		t.Fatalf("own app port: %v", err)
	}

	// Files stay allowed on an app site.
	if _, err := Check(`location /static/ { alias /home/node/htdocs/static/; }`, SlotServer, appSite); err != nil {
		t.Fatalf("alias: %v", err)
	}

	for src, want := range map[string]string{
		`proxy_pass http://127.0.0.1:20001;`: `Hostashi sets proxy_pass`,
		`proxy_set_header Connection close;`: `the Connection header`,
		`location /ws/ { proxy_pass http://127.0.0.1:20001; proxy_set_header X-Real-IP 1.1.1.1; }`: `the X-Real-IP header`,
	} {
		slot := SlotRoot
		if strings.HasPrefix(src, "location") {
			slot = SlotServer
		}

		if _, err := Check(src, slot, appSite); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check(%q) = %v, want %q", src, err, want)
		}
	}
}

func TestPHPSiteHasNoOwnTarget(t *testing.T) {
	// Without an upstream, Hostashi's own lines are the snippet's business,
	// as before ADR-0086.
	if _, err := Check(`proxy_set_header Host example.com;`, SlotRoot, site); err != nil {
		t.Fatalf("Check: %v", err)
	}
}

func TestOwn(t *testing.T) {
	for arg, want := range map[string]string{
		"https://app.internal:8443":        "",
		"https://app.internal:8443/":       "/",
		"HTTPS://App.Internal:8443/a/b/":   "/a/b/",
		"https://app.internal:8443/a?b":    "-",
		"https://app.internal:8443x":       "-",
		"https://app.internal:8443/$x":     "-",
		"https://app.internal":             "-",
		"https://app.internal:8443.evil.x": "-",
	} {
		p, ok := Own(arg, proxySite)
		if got := map[bool]string{true: p, false: "-"}[ok]; got != want {
			t.Errorf("Own(%q) = %q, want %q", arg, got, want)
		}
	}

	if _, ok := Own("https://app.internal:8443", site); ok {
		t.Error("Own without an upstream")
	}
}

func TestInvalidUpstream(t *testing.T) {
	for _, u := range []string{"unix:/run/x.sock", "https://a.example/path", "https://a.example:1/$x", "ftp://a.example"} {
		if _, err := Check("", SlotServer, Site{NoFiles: true, Upstream: u}); !errors.Is(err, ErrInvalidSite) {
			t.Errorf("upstream %q: %v", u, err)
		}
	}
}
