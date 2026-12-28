// SPDX-License-Identifier: AGPL-3.0-or-later

package scanunit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestUploadPHP(t *testing.T) {
	for p, want := range map[string]bool{
		"htdocs/wp-content/uploads/2026/12/a.php":     true,
		"htdocs/wp-content/uploads/a.PHTML":           true,
		"htdocs/wp-content/uploads/a.jpg.php7":        true,
		"wp-content/uploads/a.phar":                   true,
		"htdocs/wp-content/uploads/a.php.jpg":         false,
		"htdocs/wp-content/uploads/a.phpx":            false,
		"htdocs/wp-content/uploads/php":               false,
		"htdocs/wp-content/plugins/x/a.php":           false,
		"htdocs/my-wp-content/uploads/a.php":          false,
		"htdocs/wp-content/uploads-old/a.php":         false,
		".deploy/releases/3/wp-content/uploads/a.php": true,
	} {
		if got := uploadPHP(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
}

func TestAddUploads(t *testing.T) {
	home := t.TempDir()
	up := filepath.Join(home, "htdocs/wp-content/uploads")

	files := map[string]string{
		"index.php": "<?php // Silence is golden.", "shell.php": "<?php eval($_POST[1]);", "known.php": "<?php evil();",
		"photo.jpg": "<?php evil();",
		// WPForms puts this file into its cache folder.
		"wpforms.php": "<?php\nheader( $_SERVER['SERVER_PROTOCOL'] . ' 404 Not Found' );\nheader( 'Status: 404 Not Found' );\n",
		// WP-Optimize left this one in wpo/server-signature/on.
		"wpo.php": "<?php\nif (isset($_SERVER['SERVER_SIGNATURE']) && ($_SERVER['SERVER_SIGNATURE'] != '')) {\n    echo 1;\n} else {\n    echo 0;\n}",
		"big.php": strings.Repeat("x", maxUploadPHP+1), "late.php": strings.Repeat("x", maxUploadPHP-20) + "<?php evil();",
	}

	if err := os.MkdirAll(up, 0o750); err != nil {
		t.Fatal(err)
	}

	var list strings.Builder

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(up, name), []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}

		list.WriteString(filepath.Join(up, name) + "\n")
	}

	// Links out of the home, missing files and foreign lines are skipped.
	outside := filepath.Join(t.TempDir(), "out.php")
	if err := os.WriteFile(outside, []byte("<?php f();"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(up, "link.php")); err != nil {
		t.Fatal(err)
	}

	list.WriteString(up + "/link.php\n" + up + "/gone.php\n" + outside + "\n" + home + "/../x/wp-content/uploads/a.php\n" + up + "/shell.php\n")

	known := agentapi.ScanFinding{Path: "htdocs/wp-content/uploads/known.php", Signature: "Php.X", SHA256: sum("<?php evil();"), Size: 13}

	got, dropped := addUploads(strings.NewReader(list.String()), home, []agentapi.ScanFinding{known})
	if dropped != 0 || len(got) != 4 || got[0] != known {
		t.Fatalf("dropped %d, findings %+v", dropped, got)
	}

	names := map[string]bool{}

	for _, f := range got[1:] {
		names[filepath.Base(f.Path)] = true

		if f.Signature != agentapi.SignatureUploadPHP || agentapi.ValidateSignature(f.Signature) != nil || f.SHA256 != sum(files[filepath.Base(f.Path)]) {
			t.Fatalf("finding %+v", f)
		}
	}

	if !names["shell.php"] || !names["big.php"] || !names["late.php"] {
		t.Fatalf("findings %v", names)
	}

	full := make([]agentapi.ScanFinding, agentapi.MaxScanFindings)
	if got, dropped := addUploads(strings.NewReader(up+"/shell.php\n"), home, full); len(got) != len(full) || dropped != 1 {
		t.Fatalf("full: %d, dropped %d", len(got), dropped)
	}
}

// A run of ClamAV that finds nothing still reports PHP in the uploads.
func TestStatusUploads(t *testing.T) {
	ctx := context.Background()
	m, ctl, home := newManager(t)
	up := filepath.Join(home, "wp-content/uploads")

	if err := os.MkdirAll(up, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(up, "a.php"), []byte("<?php f();"), 0o640); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Start(ctx, agentapi.ScanStartRequest{Site: "blog", ID: 1}); err != nil {
		t.Fatal(err)
	}

	m.WaitLists()

	if err := os.WriteFile(m.LogFile("blog"), []byte(up+"/a.php: OK\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctl.props["ActiveState"], ctl.props["ExecMainStatus"] = "active", "0"

	st, err := m.Status(ctx, agentapi.ScanStatusRequest{Site: "blog", ID: 1})
	if err != nil || st.State != agentapi.ScanSucceeded || len(st.Findings) != 1 || st.Findings[0].Path != "wp-content/uploads/a.php" {
		t.Fatalf("status %+v %v", st, err)
	}
}
