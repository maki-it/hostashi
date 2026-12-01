// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"strconv"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/nginxconf"
	"github.com/maki-it/hostashi/internal/snippet"
)

// SnippetSite is what the snippet check needs to know about a site: its
// home and PHP socket (ADR-0029), and for a reverse proxy or app site the
// upstream of its "location /" (ADR-0086). A reverse proxy site has no
// files, so home is not used there. The panel's check (agent operation
// site.snippets.check) and the check before rendering both use it.
func SnippetSite(home, phpSocket string, proxy *agentapi.WebProxy, domains []string, app *agentapi.WebApp) (snippet.Site, error) {
	switch {
	case proxy != nil:
		u, err := agentapi.ParseProxyTarget(proxy.Target, domains)
		if err != nil {
			return snippet.Site{}, err
		}

		return snippet.Site{NoFiles: true, Upstream: u.Scheme + "://" + u.Host}, nil
	case app != nil:
		return snippet.Site{Home: home, Upstream: "http://127.0.0.1:" + strconv.Itoa(app.Port)}, nil
	default:
		return snippet.Site{Home: home, PHPSocket: phpSocket}, nil
	}
}

// expandOwn replaces each proxy_pass to the site's own target with the
// lines conn returns for the path after the target (ADR-0086). The check
// allows such a proxy_pass only directly inside a location and refuses
// the lines that conn adds, so nginx sees no duplicate.
func expandOwn(ds []nginxconf.Directive, site snippet.Site, conn func(path string) []nginxconf.Directive) []nginxconf.Directive {
	if site.Upstream == "" || len(ds) == 0 {
		return ds
	}

	out := make([]nginxconf.Directive, 0, len(ds))

	for _, d := range ds {
		if d.Name == "proxy_pass" && len(d.Args) == 1 {
			if p, ok := snippet.Own(d.Args[0], site); ok {
				out = append(out, conn(p)...)

				continue
			}
		}

		if d.IsBlock() {
			d.Block = expandOwn(d.Block, site, conn)
		}

		out = append(out, d)
	}

	return out
}

func directive(name string, args ...string) nginxconf.Directive {
	return nginxconf.Directive{Name: name, Args: args}
}

// connLines are the lines of a proxy_pass to the site's own target, the
// same as in its "location /": the checked upstream of a reverse proxy
// site or the app's loopback port, the forwarded headers, TLS
// verification and the hidden copies of Hostashi's headers.
func (n *Nginx) connLines(s Site, pv *proxyView, av *accessView) func(string) []nginxconf.Directive {
	return func(path string) []nginxconf.Directive {
		host, hide := "$host", proxyHideLines(s)

		var ds []nginxconf.Directive

		switch {
		case s.Proxy != nil && pv == nil:
			// The target has no address the proxy may reach.
			return []nginxconf.Directive{directive("return", "502")}
		case s.Proxy != nil:
			host = pv.Host
			ds = append(ds, directive("proxy_pass", pv.Scheme+"://"+pv.Upstream+path))
		default:
			ds = append(ds, directive("proxy_pass", "http://127.0.0.1:"+strconv.Itoa(s.App.Port)+path))
		}

		ds = append(ds,
			directive("proxy_http_version", "1.1"),
			directive("proxy_request_buffering", "off"),
			directive("proxy_set_header", "Host", host),
			directive("proxy_set_header", "Upgrade", "$http_upgrade"),
			directive("proxy_set_header", "Connection", "$hostashi_connection_upgrade"),
			directive("proxy_set_header", "X-Real-IP", "$remote_addr"),
			directive("proxy_set_header", "X-Forwarded-For", "$proxy_add_x_forwarded_for"),
			directive("proxy_set_header", "X-Forwarded-Proto", "$scheme"),
			directive("proxy_set_header", "X-Forwarded-Host", "$host"),
		)

		if av != nil && av.Fwd != "" {
			ds = append(ds, directive("proxy_set_header", "Authorization", "$"+av.Fwd))
		}

		if pv != nil && pv.TLS {
			ds = append(ds, directive("proxy_ssl_server_name", "on"), directive("proxy_ssl_name", pv.SNI))
			if pv.Insecure {
				ds = append(ds, directive("proxy_ssl_verify", "off"))
			} else {
				ds = append(ds, directive("proxy_ssl_verify", "on"), directive("proxy_ssl_verify_depth", "4"),
					directive("proxy_ssl_trusted_certificate", pv.CAFile))
			}
		}

		for _, h := range hide {
			// proxyHideLines writes "proxy_hide_header <Name>;".
			name := strings.TrimSuffix(strings.TrimPrefix(h, "proxy_hide_header "), ";")
			ds = append(ds, directive("proxy_hide_header", name))
		}

		return ds
	}
}
