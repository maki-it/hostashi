// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMUPlugin(t *testing.T) {
	got, err := MUPlugin("/home/blog")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(got, []byte("const SIGNAL = '/home/blog/.hostashi/purge';")) || bytes.Contains(got, []byte("%%")) {
		t.Fatalf("signal not rendered:\n%s", got)
	}

	if !bytes.Contains(got, []byte("SPDX-"+"License-Identifier: GPL-2.0-or-later")) {
		t.Fatal("license header missing")
	}

	// Kim (2026-12-04): plugin and theme changes empty the cache too.
	for _, hook := range []string{
		"transition_post_status", "switch_theme", "customize_save_after", "upgrader_process_complete",
		"activated_plugin", "deactivated_plugin", "deleted_plugin", "deleted_theme",
		"wp_ajax_edit-theme-plugin-file", "load-plugin-editor.php", "load-theme-editor.php",
		"load-options.php", "load-options-permalink.php",
	} {
		if !bytes.Contains(got, []byte("add_action( '"+hook+"',")) {
			t.Errorf("hook %s missing", hook)
		}
	}

	for _, h := range []string{"", "home/blog", "/home/blog/", "/home/it's", `/home/a\b`, "/home/a\nb"} {
		if _, err := MUPlugin(h); err == nil {
			t.Errorf("home %q accepted", h)
		}
	}
}

func TestPurgePluginTask(t *testing.T) {
	home := t.TempDir()
	doc := filepath.Join(home, "htdocs")

	if err := os.MkdirAll(filepath.Join(doc, "wp-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	j := TaskJob{Kind: TaskPurgeOn, PHP: "8.4", Path: doc, Home: home}
	if err := j.Validate(); err != nil {
		t.Fatal(err)
	}

	state := func() string {
		t.Helper()

		r, err := os.OpenRoot(doc)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()

		s, err := MUPluginState(r, home)
		if err != nil {
			t.Fatal(err)
		}

		return s
	}

	if s := state(); s != "" {
		t.Fatalf("before: %q", s)
	}

	// A directory where the file goes is replaced.
	file := filepath.Join(doc, MUPluginFile)
	if err := os.MkdirAll(file, 0o755); err != nil {
		t.Fatal(err)
	}

	if s := state(); s != "changed" {
		t.Fatalf("directory: %q", s)
	}

	if err := purgePlugin(j); err != nil {
		t.Fatal(err)
	}

	if s := state(); s != "current" {
		t.Fatalf("after: %q", s)
	}

	if fi, err := os.Stat(filepath.Join(home, ".hostashi")); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("signal directory: %v %v", fi, err)
	}

	// A changed file is seen and replaced; a link counts as changed.
	if err := os.WriteFile(file, []byte("<?php // mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if s := state(); s != "changed" {
		t.Fatalf("edited: %q", s)
	}

	if err := purgePlugin(j); err != nil || state() != "current" {
		t.Fatalf("replace: %v %q", err, state())
	}

	good, _ := MUPlugin(home)
	if err := os.WriteFile(filepath.Join(home, "copy.php"), good, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(home, "copy.php"), file); err != nil {
		t.Fatal(err)
	}

	if s := state(); s != "changed" {
		t.Fatalf("link: %q", s)
	}

	j.Kind = TaskPurgeOff
	if err := purgePlugin(j); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatalf("plugin left: %v", err)
	}

	// Removing twice is fine; the link's target stays.
	if err := purgePlugin(j); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(home, "copy.php")); err != nil {
		t.Fatal(err)
	}

	bad := TaskJob{Kind: TaskPurgeOn, PHP: "8.4", Path: doc, Home: home, Plugins: []string{"x"}}
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "names nothing else") {
		t.Fatalf("extra fields: %v", err)
	}
}
