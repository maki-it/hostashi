// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchAndAdoptBackup(t *testing.T) {
	ctx := t.Context()
	old := filepath.Join(t.TempDir(), "backup")
	a := &ImportAgent{Dir: t.TempDir()}
	dir := filepath.Join(a.Dir, backupDir)

	c, closer, err := pipeSFTP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()

	// No configuration on the old server: nothing kept.
	if got, err := fetchBackup(ctx, c, old, dir); err != nil || got {
		t.Fatalf("none: %v %v", got, err)
	}

	if err := a.AdoptBackup(func(string) error { t.Fatal("adopted nothing"); return nil }); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("adopt none: %v", err)
	}

	writeOld(t, filepath.Dir(old), "backup", map[string][]byte{
		"settings.json": []byte(`{"target":null}`), "password": []byte("secret\n"), "id_ed25519": []byte("key"),
		"status.json": []byte("{}"), // the old machine's, stays
	})

	if got, err := fetchBackup(ctx, c, old, dir); err != nil || !got {
		t.Fatalf("fetch: %v %v", got, err)
	}

	for name, mode := range map[string]os.FileMode{"settings.json": 0o600, "password": 0o600, "id_ed25519": 0o600} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", name, fi, err)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "status.json")); !os.IsNotExist(err) {
		t.Fatalf("status fetched: %v", err)
	}

	// A refused adoption keeps the files for another try.
	if err := a.AdoptBackup(func(string) error { return errors.New("own target") }); err == nil {
		t.Fatal("refusal ignored")
	}

	var seen string

	if err := a.AdoptBackup(func(d string) error {
		b, err := os.ReadFile(filepath.Join(d, "password"))
		seen = string(b)

		return err
	}); err != nil || seen != "secret\n" {
		t.Fatalf("adopt: %v %q", err, seen)
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("kept after adoption: %v", err)
	}

	// A special file stops the fetch.
	if err := os.Remove(filepath.Join(old, "password")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("/etc/shadow", filepath.Join(old, "password")); err != nil {
		t.Fatal(err)
	}

	if _, err := fetchBackup(ctx, c, old, dir); err == nil || !strings.Contains(err.Error(), "not a plain file") {
		t.Fatalf("symlink: %v", err)
	}
}
