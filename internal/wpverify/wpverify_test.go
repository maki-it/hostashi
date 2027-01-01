// SPDX-License-Identifier: AGPL-3.0-or-later

package wpverify

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const (
	versionPHP = "<?php\n/** x */\n$wp_version = '7.2';\n$wp_local_package = 'de_DE';\n"
	formPHP    = "<?php\n/*\nPlugin Name: Form\nVersion: 1.2.3\n*/\n"
)

// site writes files (relative to the home) and returns the home.
func site(t *testing.T, files map[string]string) string {
	t.Helper()

	home := t.TempDir()
	for name, body := range files {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return home
}

func md5Of(s string) string {
	h := md5.Sum([]byte(s))

	return hex.EncodeToString(h[:])
}

func shaOf(s string) string {
	h := sha256.Sum256([]byte(s))

	return hex.EncodeToString(h[:])
}

func TestFind(t *testing.T) {
	home := site(t, map[string]string{
		"htdocs/web/wp-includes/version.php":                  versionPHP,
		"htdocs/web/wp-content/plugins/index.php":             "<?php // Silence is golden.",
		"htdocs/web/wp-content/plugins/hello.php":             "<?php\n/* Plugin Name: Hello */",
		"htdocs/web/wp-content/plugins/single.php":            "<?php\n/* Plugin Name: Single\nVersion: 1 */",
		"htdocs/web/wp-content/plugins/form/a.php":            "<?php\n/*\nPlugin Name: Add-on\nVersion: 9\n*/",
		"htdocs/web/wp-content/plugins/form/form.php":         formPHP,
		"htdocs/web/wp-content/plugins/paid/main.php":         "<?php\n/**\n * Plugin Name: Paid\n * Version: 2.0 */\n * Update URI: https://example.com/paid\n",
		"htdocs/web/wp-content/plugins/own/main.php":          "<?php /* Plugin Name: Own\n * Version: 3\n * Update URI: https://wordpress.org/plugins/own/\n */",
		"htdocs/web/wp-content/plugins/bad/bad.php":           "<?php\n/* Plugin Name: Bad\nVersion: 1/../2\n*/",
		"htdocs/web/wp-content/plugins/nohead/shell.php":      "<?php evil();",
		"htdocs/web/wp-content/plugins/we ird/x.php":          formPHP,
		"htdocs/web/wp-content/plugins/.hidden/x.php":         formPHP,
		"htdocs/web/wp-content/plugins/form/sub/ignored.php":  formPHP,
		"outside/plugin.php":                                  formPHP,
		"htdocs/web/wp-content/plugins/form/big/readme.txt":   "x",
		"htdocs/web/wp-content/plugins/nohead/sub/plugin.php": formPHP,
	})

	if err := os.Symlink("../../../../outside", filepath.Join(home, "htdocs/web/wp-content/plugins/linked")); err != nil {
		t.Fatal(err)
	}

	got := Find(home, "web")
	want := agentapi.ScanInventory{
		Dir: "htdocs/web", Version: "7.2", Locale: "de_DE",
		Plugins: []agentapi.ScanPlugin{
			{Slug: "bad"},
			{Slug: "form", Version: "1.2.3"},
			{Slug: "linked"},
			{Slug: "nohead"},
			{Slug: "own", Version: "3"},
			{Slug: "paid", Version: "2.0", Elsewhere: true},
			{Slug: "single.php"},
			{Slug: "we ird"},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	if got := Find(home, ""); got.Dir != "" {
		t.Errorf("WordPress found in htdocs: %+v", got)
	}

	if got := Find(filepath.Join(home, "nope"), ""); got.Dir != "" {
		t.Errorf("WordPress found without a home: %+v", got)
	}

	// A version file that is a link or names no valid version.
	odd := site(t, map[string]string{"htdocs/wp-includes/version.php": "<?php $wp_version = '7.2; rm';"})
	if got := Find(odd, ""); got.Dir != "htdocs" || got.Version != "" {
		t.Errorf("odd version: %+v", got)
	}
}

// originals is the file the agent stores.
func originals(t *testing.T, recs ...Originals) *bytes.Buffer {
	t.Helper()

	var b bytes.Buffer

	enc := json.NewEncoder(&b)
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}

	return &b
}

func file(p string, sums ...string) agentapi.OriginalFile {
	return agentapi.OriginalFile{Path: p, Sums: sums}
}

func compare(t *testing.T, home string, in *bytes.Buffer) (map[string]bool, *agentapi.ScanCompared) {
	t.Helper()

	var out bytes.Buffer

	// Other lines of the scan log are around it.
	out.WriteString("LibClamAV Warning: x\n")

	if err := Compare(home, in, &out); err != nil {
		t.Fatal(err)
	}

	out.WriteString("/home/x/a.php: OK\n")

	found, done := ReadResult(&out)
	if done == nil {
		t.Fatalf("no result in %q", out.String())
	}

	m := map[string]bool{}
	for _, f := range found {
		m[f.Path] = f.Added
	}

	return m, done
}

func TestCompare(t *testing.T) {
	home := site(t, map[string]string{
		"htdocs/wp-includes/version.php":                 versionPHP,
		"htdocs/wp-includes/load.php":                    "<?php evil(); load();",
		"htdocs/wp-includes/wp-cache.php":                "<?php shell();",
		"htdocs/wp-includes/index.php":                   "<?php // Silence is golden.",
		"htdocs/wp-includes/js/x.js":                     "changed",
		"htdocs/wp-admin/css/deep/er.phtml":              "<?php shell();",
		"htdocs/wp-admin/added.js":                       "not PHP",
		"htdocs/wp-login.php":                            "<?php login();",
		"htdocs/wp-config.php":                           "<?php config();",
		"htdocs/wp-tmp.php":                              "<?php shell();",
		"htdocs/other.php":                               "<?php own();",
		"htdocs/wp-content/plugins/hello.php":            "<?php evil();",
		"htdocs/wp-content/themes/twenty/index.php":      "<?php updated();",
		"htdocs/wp-content/plugins/form/form.php":        formPHP,
		"htdocs/wp-content/plugins/form/readme.txt":      "changed",
		"htdocs/wp-content/plugins/form/lib/two.php":     "<?php two();",
		"htdocs/wp-content/plugins/form/lib/changed.php": "<?php evil();",
		"htdocs/wp-content/plugins/form/lib/new.php":     "<?php shell();",
	})

	// PHP runs what a link points to, so a link is that file; one out of
	// the home cannot be read.
	for name, to := range map[string]string{"wp-link.php": "other.php", "wp-includes/linked.php": "../wp-login.php", "wp-out.php": "/etc/passwd", "wp-includes/out.php": "/etc/passwd"} {
		if err := os.Symlink(to, filepath.Join(home, "htdocs", name)); err != nil {
			t.Fatal(err)
		}
	}

	core := Originals{Dir: "htdocs", Version: "7.2", Files: []agentapi.OriginalFile{
		file("wp-includes/version.php", md5Of(versionPHP)), file("wp-includes/load.php", md5Of("<?php load();")),
		file("wp-includes/js/x.js", md5Of("original")), file("wp-login.php", md5Of("<?php login();")),
		file("wp-includes/gone.php", md5Of("x")), file("wp-includes/linked.php", md5Of("x")), file("wp-includes/out.php", md5Of("x")),
		file("wp-content/plugins/hello.php", md5Of("<?php hello();")), file("wp-content/themes/twenty/index.php", md5Of("<?php old();")),
	}}
	// One plugin in two records, a file with two published forms, and one
	// with both kinds of checksums.
	form1 := Originals{Dir: "htdocs", Slug: "form", Version: "1.2.3", Files: []agentapi.OriginalFile{
		file("form.php", md5Of("wrong"), shaOf(formPHP)), file("readme.txt", md5Of("original")),
	}}
	form2 := Originals{Dir: "htdocs", Slug: "form", Version: "1.2.3", Files: []agentapi.OriginalFile{
		file("lib/two.php", shaOf("<?php one();"), shaOf("<?php two();")), file("lib/changed.php", shaOf("<?php ok();")),
	}}

	got, done := compare(t, home, originals(t, core, form1, form2))
	want := map[string]bool{
		"htdocs/wp-includes/load.php": false, "htdocs/wp-includes/js/x.js": false, "htdocs/wp-content/plugins/hello.php": false,
		"htdocs/wp-includes/wp-cache.php": true, "htdocs/wp-admin/css/deep/er.phtml": true, "htdocs/wp-tmp.php": true,
		"htdocs/wp-link.php": true, "htdocs/wp-includes/linked.php": false,
		"htdocs/wp-content/plugins/form/lib/changed.php": false, "htdocs/wp-content/plugins/form/lib/new.php": true,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}

	if want := []agentapi.ComparedComponent{{Version: "7.2", Result: "compared"}, {Slug: "form", Version: "1.2.3", Result: "compared"}}; !reflect.DeepEqual(done.Components, want) {
		t.Errorf("components %+v", done.Components)
	}

	// The two links out of the home.
	if done.Skipped != 2 {
		t.Errorf("skipped %d", done.Skipped)
	}
}

func TestCompareDockerConfig(t *testing.T) {
	const config = "<?php eval(getenv('WORDPRESS_CONFIG_EXTRA'));"

	for _, v := range dockerConfigSums {
		if b, err := hex.DecodeString(v); err != nil || len(b) != sha256.Size {
			t.Errorf("not a SHA-256: %q", v)
		}
	}

	known := dockerConfigSums
	dockerConfigSums = append([]string{shaOf(config)}, known...)

	t.Cleanup(func() { dockerConfigSums = known })

	core := Originals{Dir: "htdocs", Version: "7.2", Files: []agentapi.OriginalFile{file("wp-includes/version.php", md5Of(versionPHP))}}

	for name, tc := range map[string]struct {
		path, body string
		found      bool
	}{
		"unchanged":          {"htdocs/wp-config-docker.php", config, false},
		"changed":            {"htdocs/wp-config-docker.php", config + " shell();", true},
		"under another name": {"htdocs/wp-tmp.php", config, true},
		"in another folder":  {"htdocs/wp-admin/wp-config-docker.php", config, true},
	} {
		t.Run(name, func(t *testing.T) {
			home := site(t, map[string]string{"htdocs/wp-includes/version.php": versionPHP, tc.path: tc.body})

			got, done := compare(t, home, originals(t, core))
			if _, ok := got[tc.path]; ok != tc.found || done.Skipped != 0 {
				t.Errorf("got %v, skipped %d", got, done.Skipped)
			}
		})
	}
}

func TestCompareOtherPlugin(t *testing.T) {
	files := map[string]string{
		"htdocs/wp-includes/version.php":          versionPHP,
		"htdocs/wp-content/plugins/form/form.php": formPHP,
	}
	rec := Originals{Dir: "htdocs", Slug: "form", Version: "1.2.3"}

	for i := range 20 {
		name := "f" + strconv.Itoa(i) + ".php"
		files["htdocs/wp-content/plugins/form/"+name] = "<?php mine();"
		rec.Files = append(rec.Files, file(name, shaOf("theirs")))
	}

	got, done := compare(t, site(t, files), originals(t, rec))
	if len(got) != 0 || done.Components[0].Result != agentapi.CompareDiffers {
		t.Errorf("another plugin of the same name: %v %+v", got, done)
	}

	// The only file of a small plugin is changed: that is a finding.
	rec.Files = []agentapi.OriginalFile{file("form.php", shaOf("<?php"))}

	got, done = compare(t, site(t, map[string]string{"htdocs/wp-includes/version.php": versionPHP, "htdocs/wp-content/plugins/form/form.php": formPHP}), originals(t, rec))
	if len(got) != 1 || done.Components[0].Result != agentapi.CompareDone {
		t.Errorf("small plugin: %v %+v", got, done)
	}
}

func TestCompareUpdatedMeanwhile(t *testing.T) {
	home := site(t, map[string]string{
		"htdocs/wp-includes/version.php":          versionPHP,
		"htdocs/wp-content/plugins/form/form.php": formPHP,
	})

	got, done := compare(t, home, originals(t,
		Originals{Dir: "htdocs", Version: "7.1", Files: []agentapi.OriginalFile{file("wp-includes/version.php", md5Of("old"))}},
		Originals{Dir: "htdocs", Slug: "form", Version: "1.2.2", Files: []agentapi.OriginalFile{file("form.php", shaOf("old"))}},
		Originals{Dir: "htdocs", Slug: "removed", Version: "1", Files: []agentapi.OriginalFile{file("removed.php", shaOf("old"))}},
	))

	if len(got) != 0 || len(done.Components) != 3 {
		t.Fatalf("got %v %+v", got, done)
	}

	for _, c := range done.Components {
		if c.Result != agentapi.CompareChanged {
			t.Errorf("%+v", c)
		}
	}
}

func TestCompareErrors(t *testing.T) {
	if err := Main([]string{"/", "/x"}, 0, &bytes.Buffer{}); err == nil {
		t.Error("runs as root")
	}

	if err := Main([]string{"/"}, 1000, &bytes.Buffer{}); err == nil {
		t.Error("runs without the originals")
	}

	if err := Main([]string{t.TempDir(), "/does/not/exist"}, 1000, &bytes.Buffer{}); err == nil {
		t.Error("a missing file is no error")
	}

	var out bytes.Buffer
	if err := Compare(t.TempDir(), strings.NewReader(`{"dir":"htdocs","files":[{"p":`), &out); err == nil || out.Len() != 0 {
		t.Errorf("cut originals: %v %q", err, out.String())
	}

	// Without its last line a comparison has no result.
	if f, done := ReadResult(strings.NewReader(Prefix + `{"path":"htdocs/x.php"}` + "\n/home/a: OK\n")); f != nil || done != nil {
		t.Errorf("unfinished: %v %v", f, done)
	}

	// A file name cannot pass for a line.
	if f, done := ReadResult(strings.NewReader("/home/b/" + Prefix + `{"done":{}}: OK` + "\n")); f != nil || done != nil {
		t.Errorf("forged: %v %v", f, done)
	}
}
