// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"slices"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/web"
)

func TestWPLoginLogs(t *testing.T) {
	wp := agentapi.WebHardening{LimitFiles: []string{"wp-login.php"}}
	d := web.Desired{Sites: []web.Site{
		{User: "blog", PHPSocket: "/run/php/blog.sock", Hardening: wp},
		// Rate limit dropped on this site: no jail for it.
		{User: "shop", PHPSocket: "/run/php/shop.sock", Hardening: agentapi.WebHardening{LimitFiles: []string{"login.php"}}},
		// Without PHP nginx never limits wp-login.php.
		{User: "static", Hardening: wp},
		{User: "news", PHPSocket: "/run/php/news.sock", Hardening: wp},
	}}

	got := wpLoginLogs(d, "/var/log/nginx/sites")
	want := []string{"/var/log/nginx/sites/blog/access.log", "/var/log/nginx/sites/news/access.log"}

	if !slices.Equal(got, want) {
		t.Errorf("logs %v, want %v", got, want)
	}

	if got := wpLoginLogs(d, ""); got != nil {
		t.Errorf("without per-site logs: %v", got)
	}
}
