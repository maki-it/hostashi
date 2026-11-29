// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The must-use plugin of ADR-0080 part 4: it writes the purge signal file
// in the site's home when content changes. The file is licensed
// GPL-2.0-or-later, like WordPress (Kim, 2026-11-29).
//
//go:embed muplugin/hostashi.php
var muPluginTmpl []byte

const (
	// MUPluginDir and MUPluginFile are where the plugin goes, below the
	// document root.
	MUPluginDir  = "wp-content/mu-plugins"
	MUPluginFile = MUPluginDir + "/hostashi.php"
	// SignalFile is the file below the home the plugin writes; the agent's
	// purge unit watches it (purgeunit.SignalName).
	SignalFile = ".hostashi/purge"
)

// MUPlugin is the plugin for a site with the given home. The home is the
// only value in it, written as a PHP string in single quotes.
func MUPlugin(home string) ([]byte, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || strings.ContainsAny(home, "'\\\n\x00") {
		return nil, fmt.Errorf("wpcli: invalid home %q", home)
	}

	return bytes.Replace(muPluginTmpl, []byte("%%SIGNAL%%"), []byte(filepath.Join(home, SignalFile)), 1), nil
}

// MUPluginState compares the plugin in a document root with the one for
// home: "" when there is none, "current", or "changed".
func MUPluginState(root *os.Root, home string) (string, error) {
	want, err := MUPlugin(home)
	if err != nil {
		return "", err
	}

	f, err := root.OpenFile(MUPluginFile, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "changed", nil
	}

	defer f.Close()

	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != int64(len(want)) {
		return "changed", nil
	}

	got := make([]byte, len(want))
	if _, err := io.ReadFull(f, got); err != nil || !bytes.Equal(got, want) {
		return "changed", nil
	}

	return "current", nil
}

// purgePlugin puts the plugin into the document root (TaskPurgeOn) or
// removes it, as the site user and inside the document root only.
func purgePlugin(j TaskJob) error {
	root, err := os.OpenRoot(j.Path)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	defer root.Close()

	if j.Kind == TaskPurgeOff {
		if err := root.Remove(MUPluginFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("wpcli: remove the plugin: %w", err)
		}

		return nil
	}

	content, err := MUPlugin(j.Home)
	if err != nil {
		return err
	}

	if err := root.MkdirAll(MUPluginDir, 0o755); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	// A link or a directory in its place goes first; the new file comes
	// in whole through a rename.
	tmp := MUPluginFile + ".hostashi-tmp"
	_ = root.Remove(tmp)

	if err := root.WriteFile(tmp, content, 0o644); err != nil {
		return fmt.Errorf("wpcli: write the plugin: %w", err)
	}

	if fi, err := root.Lstat(MUPluginFile); err == nil && fi.IsDir() {
		if err := root.RemoveAll(MUPluginFile); err != nil {
			return fmt.Errorf("wpcli: %w", err)
		}
	}

	if err := root.Rename(tmp, MUPluginFile); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	// The directory of the signal file, private to the site user.
	home, err := os.OpenRoot(j.Home)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	defer home.Close()

	if err := home.Mkdir(filepath.Dir(SignalFile), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("wpcli: %w", err)
	}

	return nil
}
