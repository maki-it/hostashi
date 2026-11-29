// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const redisDropIn = "<?php\n/**\n * Plugin Name: Redis Object Cache Drop-In\n * Plugin URI: https://wordpress.org/plugins/redis-cache/\n */\n"

func objectCacheJob(t *testing.T) (TaskJob, string) {
	t.Helper()

	home := t.TempDir()
	path := filepath.Join(home, "htdocs")

	if err := os.MkdirAll(filepath.Join(path, "wp-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	return TaskJob{Kind: TaskObjectCacheOn, PHP: "8.4", Path: path, Home: home, Socket: "/run/hostashi-valkey/blog/valkey.sock", Prefix: "blog"}, path
}

func joined(c call) string { return strings.Join(c.args, " ") }

func TestDropInName(t *testing.T) {
	_, path := objectCacheJob(t)
	file := filepath.Join(path, DropInFile)

	name := func() string {
		t.Helper()

		root, err := os.OpenRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		n, err := DropInName(root)
		if err != nil {
			t.Fatal(err)
		}

		return n
	}

	if n := name(); n != "" {
		t.Fatalf("none: %q", n)
	}

	for content, want := range map[string]string{
		redisDropIn: agentapi.WPRedisDropIn,
		"<?php\n// Plugin Name: W3 Total Cache Object Cache\u0007\n": "W3 Total Cache Object Cache",
		"<?php\n// nothing here\n":                                   agentapi.WPDropInUnknown,
		"<?php\n/* Plugin Name: " + strings.Repeat("x", 200) + " */": "", // checked by length below
	} {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		got := name()
		if want == "" {
			if len(got) != 80 {
				t.Fatalf("long name kept %d characters", len(got))
			}

			continue
		}

		if got != want {
			t.Fatalf("%q: got %q, want %q", content, got, want)
		}
	}

	// A link is not followed.
	_ = os.Remove(file)
	if err := os.Symlink("/etc/hostname", file); err != nil {
		t.Fatal(err)
	}

	if n := name(); n != agentapi.WPDropInUnknown {
		t.Fatalf("link: %q", n)
	}
}

func TestRunTaskObjectCacheOn(t *testing.T) {
	var calls []call

	j, _ := objectCacheJob(t)

	// is-installed fails: install, activate, three constants, enable,
	// then the overview.
	outs := []string{"", "Success.\n", "Success.\n", "", "", "", "Success: Object cache enabled.\n", "7.1.4\n", "[]", plugins, themes}
	if err := taskRunner(&calls, outs, 1).RunTask(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 11 {
		t.Fatalf("%d calls", len(calls))
	}

	for i, want := range []string{
		"plugin is-installed redis-cache --path=",
		"plugin install redis-cache --path=",
		"plugin activate redis-cache --path=",
		"config set WP_REDIS_SCHEME unix --type=constant",
		"config set WP_REDIS_PATH /run/hostashi-valkey/blog/valkey.sock --type=constant",
		"config set WP_REDIS_PREFIX blog --type=constant",
		"redis enable --path=",
	} {
		if !strings.Contains(joined(calls[i]), want) {
			t.Fatalf("call %d: %s, want %s", i, joined(calls[i]), want)
		}
	}

	// The plugin's command needs the plugins.
	if strings.Contains(joined(calls[6]), "--skip-plugins") || !strings.Contains(joined(calls[6]), "--skip-themes") {
		t.Fatalf("enable: %s", joined(calls[6]))
	}
}

func TestRunTaskObjectCacheOnKeepsOtherDropIns(t *testing.T) {
	var calls []call

	j, path := objectCacheJob(t)

	// Its own drop-in is brought up to date instead of enabled.
	if err := os.WriteFile(filepath.Join(path, DropInFile), []byte(redisDropIn), 0o644); err != nil {
		t.Fatal(err)
	}

	inspected := []string{"7.1.4\n", "[]", plugins, themes}
	if err := taskRunner(&calls, append([]string{"", "", "", "", "", ""}, inspected...), 0).RunTask(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 10 || strings.Contains(joined(calls[1]), "install") || !strings.Contains(joined(calls[5]), "redis update-dropin") {
		t.Fatalf("own drop-in: %d calls, %s", len(calls), joined(calls[min(5, len(calls)-1)]))
	}

	// Another plugin's drop-in: nothing runs.
	calls = nil

	if err := os.WriteFile(filepath.Join(path, DropInFile), []byte("<?php\n// Plugin Name: Other Cache\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := taskRunner(&calls, nil, 0).RunTask(t.Context(), j)
	if err == nil || !strings.Contains(err.Error(), `"Other Cache"`) || len(calls) != 0 {
		t.Fatalf("other drop-in: %v, %d calls", err, len(calls))
	}

	j.Kind, j.Socket, j.Prefix = TaskObjectCacheOff, "", ""
	if err := taskRunner(&calls, nil, 0).RunTask(t.Context(), j); err == nil || len(calls) != 0 {
		t.Fatalf("off with another drop-in: %v, %d calls", err, len(calls))
	}

	if _, err := os.Stat(filepath.Join(path, DropInFile)); err != nil {
		t.Fatalf("another drop-in removed: %v", err)
	}
}

func TestRunTaskObjectCacheOff(t *testing.T) {
	var calls []call

	j, path := objectCacheJob(t)
	j.Kind, j.Socket, j.Prefix = TaskObjectCacheOff, "", ""
	file := filepath.Join(path, DropInFile)

	if err := os.WriteFile(file, []byte(redisDropIn), 0o644); err != nil {
		t.Fatal(err)
	}

	// is-active succeeds: deactivate, then the overview.
	if err := taskRunner(&calls, []string{"", "", "7.1.4\n", "[]", plugins, themes}, 0).RunTask(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatalf("drop-in left: %v", err)
	}

	if len(calls) != 6 || !strings.Contains(joined(calls[0]), "plugin is-active redis-cache") || !strings.Contains(joined(calls[1]), "plugin deactivate redis-cache") {
		t.Fatalf("%d calls: %s", len(calls), joined(calls[0]))
	}

	// Inactive: nothing to deactivate.
	calls = nil

	if err := taskRunner(&calls, []string{"", "7.1.4\n", "[]", plugins, themes}, 1).RunTask(t.Context(), j); err != nil || len(calls) != 5 {
		t.Fatalf("inactive: %v %d", err, len(calls))
	}
}

func TestTaskJobValidateObjectCache(t *testing.T) {
	ok := TaskJob{Kind: TaskObjectCacheOn, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Socket: "/run/hostashi-valkey/blog/valkey.sock", Prefix: "blog"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}

	for name, j := range map[string]TaskJob{
		"no prefix":     {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Socket: ok.Socket},
		"bad prefix":    {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Socket: ok.Socket, Prefix: "a'b"},
		"no socket":     {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Prefix: "blog"},
		"quote":         {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Prefix: "blog", Socket: "/run/x'/valkey.sock"},
		"other file":    {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Prefix: "blog", Socket: "/run/x/redis.sock"},
		"off socket":    {Kind: TaskObjectCacheOff, PHP: "8.4", Path: ok.Path, Home: ok.Home, Socket: ok.Socket},
		"inspect":       {Kind: TaskInspect, PHP: "8.4", Path: ok.Path, Home: ok.Home, Prefix: "blog"},
		"with a plugin": {Kind: TaskObjectCacheOn, PHP: "8.4", Path: ok.Path, Home: ok.Home, Socket: ok.Socket, Prefix: "blog", Plugins: []string{"x"}},
	} {
		if j.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
