// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"unicode"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// The object cache of a WordPress site (ADR-0080 part 5) goes through the
// plugin "Redis Object Cache" from wordpress.org: its drop-in in
// wp-content talks to the site's Valkey socket.

const (
	// RedisPlugin is the slug of "Redis Object Cache".
	RedisPlugin = "redis-cache"
	// DropInFile is WordPress's object cache drop-in below the document
	// root.
	DropInFile = "wp-content/object-cache.php"
	// dropInHead is how much of a drop-in is read for its name.
	dropInHead = 8 << 10
)

// DropInName reads the "Plugin Name:" of the object cache drop-in in a
// document root: "" when there is none, agentapi.WPDropInUnknown when it
// has no name or is not a plain file.
func DropInName(root *os.Root) (string, error) {
	f, err := root.OpenFile(DropInFile, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return agentapi.WPDropInUnknown, nil
	}

	defer f.Close()

	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return agentapi.WPDropInUnknown, nil
	}

	sc := bufio.NewScanner(io.LimitReader(f, dropInHead))
	for sc.Scan() {
		line := strings.TrimLeft(sc.Text(), " \t/*#")
		if v, ok := strings.CutPrefix(line, "Plugin Name:"); ok {
			if n := cleanName(v); n != "" {
				return n, nil
			}
		}
	}

	return agentapi.WPDropInUnknown, nil
}

// cleanName keeps a name short and printable; the site user writes it.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return -1
	}, strings.TrimSpace(s))

	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}

	return s
}

// objectCache connects WordPress to the site's cache or disconnects it.
// On: install and activate the plugin, set its constants, then let it
// put its drop-in in place. A drop-in of another plugin is never
// replaced. Off: remove the plugin's drop-in and deactivate it; the
// plugin and the constants stay.
func objectCache(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	name, err := dropIn(j.Path)
	if err != nil {
		return err
	}

	if name != "" && name != agentapi.WPRedisDropIn {
		return fmt.Errorf("wpcli: %s belongs to %q; Hostashi does not replace it", DropInFile, name)
	}

	if j.Kind == TaskObjectCacheOff {
		return objectCacheOff(ctx, run, j, name, out)
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "plugin", "is-installed", RedisPlugin), Quiet: true}); err != nil {
		if _, err := run(ctx, Step{Args: wp(j.Path, "plugin", "install", RedisPlugin)}); err != nil {
			return err
		}
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "plugin", "activate", RedisPlugin)}); err != nil {
		return err
	}

	for _, c := range [][2]string{{"WP_REDIS_SCHEME", "unix"}, {"WP_REDIS_PATH", j.Socket}, {"WP_REDIS_PREFIX", j.Prefix}} {
		if _, err := run(ctx, Step{Args: wp(j.Path, "config", "set", c[0], c[1], "--type=constant")}); err != nil {
			return err
		}
	}

	// The plugin's own command; it needs the plugins loaded.
	verb := "enable"
	if name == agentapi.WPRedisDropIn {
		verb = "update-dropin"
	}

	if _, err := run(ctx, Step{Args: []string{"redis", verb, "--path=" + j.Path, "--skip-themes"}}); err != nil {
		return err
	}

	return inspect(ctx, run, j.Path, out)
}

func objectCacheOff(ctx context.Context, run stepFunc, j TaskJob, name string, out io.Writer) error {
	if name == agentapi.WPRedisDropIn {
		root, err := os.OpenRoot(j.Path)
		if err != nil {
			return fmt.Errorf("wpcli: document root: %w", err)
		}

		err = root.Remove(DropInFile)
		_ = root.Close()

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("wpcli: remove %s: %w", DropInFile, err)
		}

		fmt.Fprintf(out, "Removed %s\n", DropInFile)
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "plugin", "is-active", RedisPlugin), Quiet: true}); err == nil {
		if _, err := run(ctx, Step{Args: wp(j.Path, "plugin", "deactivate", RedisPlugin)}); err != nil {
			return err
		}
	}

	return inspect(ctx, run, j.Path, out)
}

func dropIn(path string) (string, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return "", fmt.Errorf("wpcli: document root: %w", err)
	}
	defer root.Close()

	return DropInName(root)
}
