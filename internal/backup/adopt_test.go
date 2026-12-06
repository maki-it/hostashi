// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdopt(t *testing.T) {
	ctx := t.Context()

	// The old server: a target with a pinned host key.
	old, _ := newAgent(t)
	s := DefaultSettings()
	s.Target = storageBox()

	if _, err := old.Set(ctx, s); err != nil {
		t.Fatal(err)
	}

	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	oldInfo, err := old.SetHostKey(ctx, authorized(t, pub))
	if err != nil {
		t.Fatal(err)
	}

	// What the import job fetched: the moving files only.
	fetched := filepath.Join(t.TempDir(), "backup")
	if err := os.Mkdir(fetched, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, name := range MovingFiles {
		b, err := os.ReadFile(filepath.Join(old.ConfigDir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(fetched, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	a, units := newAgent(t)

	info, err := a.Adopt(ctx, fetched)
	if err != nil {
		t.Fatal(err)
	}

	if !info.Ready || info.PublicKey != oldInfo.PublicKey || info.HostKey != oldInfo.HostKey {
		t.Fatalf("adopted %+v, old %+v", info, oldInfo)
	}

	pwOld, _ := os.ReadFile(filepath.Join(old.ConfigDir, PasswordFile))
	if pw, _ := os.ReadFile(filepath.Join(a.ConfigDir, PasswordFile)); string(pw) != string(pwOld) {
		t.Fatal("password differs: the old snapshots would not open")
	}

	if got := strings.Join(units.calls, ","); got != "reload,enable" {
		t.Fatalf("units %s", got)
	}

	// A target of its own stays.
	if _, err := a.Adopt(ctx, fetched); !errors.Is(err, ErrConfigured) {
		t.Fatalf("second: %v", err)
	}

	// Settings that do not pass the checks are refused before anything
	// is written.
	b, _ := newAgent(t)

	if err := os.WriteFile(filepath.Join(fetched, SettingsFile), []byte(`{"unknown":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := b.Adopt(ctx, fetched); err == nil {
		t.Fatal("bad settings adopted")
	}

	if _, err := os.Stat(filepath.Join(b.ConfigDir, PasswordFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("password written for refused settings: %v", err)
	}
}
