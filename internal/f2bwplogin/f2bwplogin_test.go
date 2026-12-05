// SPDX-License-Identifier: AGPL-3.0-or-later

package f2bwplogin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	if Render(nil) != nil {
		t.Error("a jail without log files")
	}

	got := string(Render([]string{"/var/log/nginx/sites/b/access.log", "/var/log/nginx/sites/a/access.log", "/var/log/nginx/sites/b/access.log"}))
	want := "[hostashi-wp-login]\nenabled = true\nbackend = auto\nfilter = hostashi-wp-login\nport = http,https\nfindtime = 10m\nmaxretry = 10\n" +
		"logpath = /var/log/nginx/sites/a/access.log\n          /var/log/nginx/sites/b/access.log\n"

	if !strings.HasSuffix(got, want) || !strings.HasPrefix(got, "# Managed by Hostashi") {
		t.Errorf("file:\n%s", got)
	}

	// The order of the input does not change the file.
	if string(Render([]string{"/var/log/nginx/sites/a/access.log", "/var/log/nginx/sites/b/access.log"})) != got {
		t.Error("the file depends on the order")
	}
}

func TestRenderSkipsUnsafePaths(t *testing.T) {
	// A relative path or one that could add a setting or a second path is
	// left out; only bad paths means no jail.
	for _, p := range []string{"", "relative/access.log", "/a b/access.log", "/a\nbantime = 0", "/a/%(x)s", "/a#b", "/a;b"} {
		if got := Render([]string{p}); got != nil {
			t.Errorf("%q rendered:\n%s", p, got)
		}
	}

	got := string(Render([]string{"/ok/access.log", "/a\nmaxretry = 1000"}))
	if strings.Count(got, "maxretry") != 1 || !strings.Contains(got, "logpath = /ok/access.log\n") {
		t.Errorf("file:\n%s", got)
	}
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hostashi-wp-login.local")
	reloads := 0
	f := &File{Path: path, Reload: func(context.Context) error { reloads++; return nil }}
	logs := []string{"/var/log/nginx/sites/a/access.log"}

	// Nothing to do without a file and without sites.
	if changed, err := f.Sync(ctx, nil); err != nil || changed || reloads != 0 {
		t.Fatalf("empty: changed %v, err %v, reloads %d", changed, err, reloads)
	}

	if changed, err := f.Sync(ctx, logs); err != nil || !changed || reloads != 1 {
		t.Fatalf("write: changed %v, err %v, reloads %d", changed, err, reloads)
	}

	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("file: %v %v", fi, err)
	}

	// The same set again changes nothing and does not reload.
	if changed, err := f.Sync(ctx, logs); err != nil || changed || reloads != 1 {
		t.Fatalf("again: changed %v, err %v, reloads %d", changed, err, reloads)
	}

	// The last site gone removes the file.
	if changed, err := f.Sync(ctx, nil); err != nil || !changed || reloads != 2 {
		t.Fatalf("remove: changed %v, err %v, reloads %d", changed, err, reloads)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file still there: %v", err)
	}
}

func TestSyncReloadError(t *testing.T) {
	f := &File{Path: filepath.Join(t.TempDir(), "j.local"), Reload: func(context.Context) error { return errors.New("down") }}

	changed, err := f.Sync(context.Background(), []string{"/x/access.log"})
	if !changed || err == nil || !strings.Contains(err.Error(), "reload") {
		t.Errorf("changed %v, err %v", changed, err)
	}
}
