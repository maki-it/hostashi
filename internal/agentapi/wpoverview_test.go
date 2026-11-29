// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseWPOverview(t *testing.T) {
	o, err := ParseWPOverview([]byte("7.1.5\n"), []byte("[]"), nil, []byte(""))
	if err != nil {
		t.Fatal(err)
	}

	if o.Version != "7.1.5" || o.CoreUpdate != "" || o.Plugins == nil || o.Themes == nil || o.Updates() != 0 {
		t.Fatalf("%+v", o)
	}

	for name, in := range map[string][4]string{
		"no version":     {"", "[]", "[]", "[]"},
		"bad version":    {"7.1.5; id", "[]", "[]", "[]"},
		"broken plugins": {"7.1.5", "[]", "[{", "[]"},
		"broken core":    {"7.1.5", "{", "[]", "[]"},
	} {
		if _, err := ParseWPOverview([]byte(in[0]), []byte(in[1]), []byte(in[2]), []byte(in[3])); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestParseWPOverviewBounds(t *testing.T) {
	var b strings.Builder

	b.WriteString("[")

	for i := range MaxWPPlugins + 3 {
		if i > 0 {
			b.WriteString(",")
		}

		fmt.Fprintf(&b, `{"name":"p%d","title":"%s","status":"active","version":"1.0","update":"available","update_version":"1.1"}`, i, strings.Repeat("é", 300))
	}

	b.WriteString("]")

	o, err := ParseWPOverview([]byte("7.1.5"), nil, []byte(b.String()), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(o.Plugins) != MaxWPPlugins || o.Skipped != 3 || o.Updates() != MaxWPPlugins {
		t.Fatalf("%d plugins, %d skipped", len(o.Plugins), o.Skipped)
	}

	if n := len([]rune(o.Plugins[0].Title)); n != maxWPItem+1 {
		t.Fatalf("title has %d characters", n)
	}
}

func TestValidateWPSlug(t *testing.T) {
	for _, s := range []string{"akismet", "hello", "woocommerce-gateway-stripe", "My_Plugin.v2"} {
		if err := ValidateWPSlug(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}

	for _, s := range []string{"", "-x", "--exec=id", "../x", "a/b", "a..b", "a b", strings.Repeat("a", 101)} {
		if err := ValidateWPSlug(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

// WP-CLI lists a drop-in with false where a string goes; it must not
// break the overview (seen with the drop-in of Redis Object Cache).
func TestParseWPOverviewDropIn(t *testing.T) {
	plugins := `[{"name":"redis-cache","title":"Redis Object Cache","status":"active","version":"3.0.2","update":"none","update_version":"","auto_update":"off"},` +
		`{"name":"object-cache.php","title":"Redis Object Cache Drop-In","status":"dropin","version":"3.0.2","update":false,"update_version":null,"auto_update":false}]`

	o, err := ParseWPOverview([]byte("7.1.5\n"), []byte("[]"), []byte(plugins), []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}

	if len(o.Plugins) == 0 || o.Plugins[0].Name != "redis-cache" || o.Plugins[0].Version != "3.0.2" || o.Updates() != 0 {
		t.Fatalf("%+v", o.Plugins)
	}
}
