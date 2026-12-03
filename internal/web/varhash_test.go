// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Every per-site variable carries the site name in hex. nginx's default
// variables hash bucket of 64 bytes rejected the asset cache of sites with
// names from about 20 characters on, such as imported CloudPanel sites.
func TestVariablesHashFitsLongNames(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	e.r.Driver.AuthDir = filepath.Join(e.dir, "auth")

	long := "a" + strings.Repeat("b", 31) // the longest site name
	s := e.site(t, long, "hello long", "long.example.com")
	s.AssetCache = true
	s.Maintenance = e.page(t, map[string]string{"index.html": "<h1>Back soon</h1>"})
	s.Maintenance.AllowIPs = []string{"127.0.0.1/32"}
	s.Access = agentapi.WebAccess{Auth: &agentapi.WebAuth{Paths: []string{"/admin"}, Bypass: []string{"203.0.113.0/24"}, Users: accessUsers(t)}}

	sites := []Site{s}

	for i := range 600 {
		o := e.site(t, fmt.Sprintf("site%028d", i), "x", fmt.Sprintf("s%d.example.com", i))
		o.AssetCache = true
		o.Maintenance = s.Maintenance
		sites = append(sites, o)
	}

	if _, err := e.r.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := e.r.Apply(ctx, Desired{Sites: sites}); err != nil {
		t.Fatal(err)
	}

	if code, h, _ := e.fetchFull(t, "long.example.com", "/"); code != 200 || h.Get("Cache-Control") != "no-cache" {
		t.Errorf("long name: %d %v", code, h)
	}
}
