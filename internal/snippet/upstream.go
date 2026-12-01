// SPDX-License-Identifier: AGPL-3.0-or-later

package snippet

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/maki-it/hostashi/internal/nginxconf"
)

// upstreamRe is the form of Site.Upstream: scheme and host with an
// optional port, nothing else.
var upstreamRe = regexp.MustCompile(`^https?://[A-Za-z0-9.\-\[\]:]+$`)

// fileDirectives serve or read files below a root. A reverse proxy site
// has none (ADR-0086); basic auth comes from its typed access protection
// (ADR-0066).
var fileDirectives = map[string]bool{
	"root": true, "alias": true, "auth_basic_user_file": true, "try_files": true,
	"index": true, "autoindex": true, "fastcgi_pass": true,
}

// ownedHeaders are the request headers that Hostashi sets on every
// proxy_pass to the site's own upstream. A second proxy_set_header for one
// of them passes nginx -t but sends the header twice [V: nginx 1.24].
var ownedHeaders = map[string]bool{
	"host": true, "upgrade": true, "connection": true, "x-real-ip": true,
	"x-forwarded-for": true, "x-forwarded-proto": true, "x-forwarded-host": true,
}

// Own reports whether arg, the argument of a proxy_pass, points at the
// site's own upstream, and returns the path after it ("" or "/...").
func Own(arg string, site Site) (string, bool) {
	if site.Upstream == "" || len(arg) < len(site.Upstream) || !strings.EqualFold(arg[:len(site.Upstream)], site.Upstream) {
		return "", false
	}

	p := arg[len(site.Upstream):]
	if p != "" && (!uriPathRe.MatchString(p) || strings.Contains(p, "$")) {
		return "", false
	}

	return p, true
}

func checkSiteProxyPass(args []string, site Site) string {
	if len(args) == 1 {
		if _, ok := Own(args[0], site); ok {
			return ""
		}
	}

	return checkProxyPass(args, site)
}

// context checks what depends on where a directive stands: Hostashi's own
// lines in its "location /" of a proxy or app site, and the lines that
// Hostashi adds next to a proxy_pass to the site's own target (ADR-0086).
func (c *checker) context(ds []nginxconf.Directive, slot Slot) {
	if c.site.Upstream == "" {
		return
	}

	if slot == SlotServer {
		c.walk(ds, "")

		return
	}

	// The root slot stands inside Hostashi's "location /", which has its
	// own proxy_pass already.
	c.owned(ds, `Hostashi sets %s in "location /" itself`, true)

	for _, d := range ds {
		if d.IsBlock() {
			c.walk(d.Block, d.Name)
		}
	}
}

// walk looks at each block with its parent's name ("" at the top).
func (c *checker) walk(ds []nginxconf.Directive, parent string) {
	own := false

	for _, d := range ds {
		if d.Name != "proxy_pass" || len(d.Args) != 1 {
			continue
		}

		if _, ok := Own(d.Args[0], c.site); !ok {
			continue
		}

		if parent != "location" {
			c.add(d.Line, "proxy_pass: the site's own target only works directly inside a location")

			continue
		}

		own = true
	}

	if own {
		c.owned(ds, "Hostashi sets %s for the site's own target", false)
	}

	for _, d := range ds {
		if d.IsBlock() {
			c.walk(d.Block, d.Name)
		}
	}
}

// Owned reports whether d is a line that Hostashi renders itself next to
// a proxy_pass to the site's upstream: proxy_http_version or one of the
// forwarded headers, and with pass also proxy_pass. It returns what the
// line sets, for a message. The CloudPanel importer drops such lines from
// a draft instead of refusing it.
func Owned(d nginxconf.Directive, pass bool) (string, bool) {
	switch {
	case d.Name == "proxy_pass" && pass, d.Name == "proxy_http_version":
		return d.Name, true
	case d.Name == "proxy_set_header" && len(d.Args) > 0 && ownedHeaders[strings.ToLower(d.Args[0])]:
		return "the " + d.Args[0] + " header", true
	}

	return "", false
}

// owned refuses Hostashi's own proxy lines in ds; pass also refuses
// proxy_pass itself.
func (c *checker) owned(ds []nginxconf.Directive, format string, pass bool) {
	for _, d := range ds {
		if what, ok := Owned(d, pass); ok {
			c.add(d.Line, d.Name+": "+fmt.Sprintf(format, what))
		}
	}
}
