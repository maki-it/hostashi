// SPDX-License-Identifier: AGPL-3.0-or-later

package migratekey

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func newKey(t *testing.T) string {
	t.Helper()

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newKeys(t *testing.T) (*Keys, *clock) {
	t.Helper()

	base := t.TempDir()
	hostKey := filepath.Join(base, "ssh_host_ed25519_key.pub")

	if err := os.WriteFile(hostKey, []byte(newKey(t)+" root@old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &clock{t: time.Date(2026, 12, 6, 9, 30, 42, 0, time.UTC)}

	return &Keys{Dir: filepath.Join(base, "migrate"), HostKey: hostKey, Now: c.now}, c
}

func TestLine(t *testing.T) {
	got := Line("ssh-ed25519 AAAA", "203.0.113.7", time.Date(2026, 12, 13, 9, 30, 0, 0, time.FixedZone("CET", 3600)))
	want := `from="203.0.113.7",expiry-time="202612130830Z",restrict,port-forwarding,permitopen="127.0.0.1:3306",permitlisten="127.0.0.1:1",command="/usr/lib/openssh/sftp-server -R" ssh-ed25519 AAAA hostashi-migrate`

	if got != want {
		t.Fatalf("line\n got %s\nwant %s", got, want)
	}
}

func TestAllowGetRevoke(t *testing.T) {
	k, c := newKeys(t)
	key := newKey(t)

	g, err := k.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if g.Active || g.HostKey == "" || strings.Contains(g.HostKey, "root@old") {
		t.Fatalf("before: %+v", g)
	}

	g, err = k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: key + " some comment", From: "::ffff:203.0.113.7"})
	if err != nil {
		t.Fatal(err)
	}

	wantExp := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	if !g.Active || g.From != "203.0.113.7" || !g.Expires.Equal(wantExp) || !strings.HasPrefix(g.Fingerprint, "SHA256:") {
		t.Fatalf("allow: %+v", g)
	}

	for name, mode := range map[string]os.FileMode{"": os.ModeDir | 0o700, KeyFile: 0o600, GrantFile: 0o600} {
		fi, err := os.Lstat(filepath.Join(k.Dir, name))
		if err != nil {
			t.Fatal(err)
		}

		if fi.Mode() != mode {
			t.Fatalf("%q mode %v, want %v", name, fi.Mode(), mode)
		}
	}

	raw, err := os.ReadFile(filepath.Join(k.Dir, KeyFile))
	if err != nil {
		t.Fatal(err)
	}

	if want := Line(key, "203.0.113.7", wantExp) + "\n"; string(raw) != want {
		t.Fatalf("key file\n got %q\nwant %q", raw, want)
	}

	if strings.Contains(string(raw), "some comment") {
		t.Fatal("the comment of the request reached the key file")
	}

	got, err := k.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got != g {
		t.Fatalf("get %+v, want %+v", got, g)
	}

	// A second grant replaces the first.
	c.t = c.t.Add(time.Hour)

	g2, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: newKey(t), From: "2001:db8::7", Days: 1})
	if err != nil {
		t.Fatal(err)
	}

	if g2.From != "2001:db8::7" || g2.Fingerprint == g.Fingerprint || !g2.Expires.Equal(c.t.Add(24*time.Hour).Truncate(time.Minute)) {
		t.Fatalf("second grant %+v", g2)
	}

	g, err = k.Revoke(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if g.Active || g.From != "" {
		t.Fatalf("after revoke %+v", g)
	}

	for _, name := range []string{KeyFile, GrantFile} {
		if _, err := os.Lstat(filepath.Join(k.Dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still there: %v", name, err)
		}
	}

	// Revoking twice is fine.
	if _, err := k.Revoke(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGetRemovesExpired(t *testing.T) {
	k, c := newKeys(t)

	if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: newKey(t), From: "203.0.113.7", Days: 1}); err != nil {
		t.Fatal(err)
	}

	c.t = c.t.Add(24 * time.Hour)

	g, err := k.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if g.Active {
		t.Fatalf("expired grant still active: %+v", g)
	}

	if _, err := os.Lstat(filepath.Join(k.Dir, KeyFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired key still there: %v", err)
	}
}

func TestAllowRefuses(t *testing.T) {
	k, _ := newKeys(t)
	key := newKey(t)

	for name, req := range map[string]agentapi.InstanceMigrationAllowRequest{
		"options":       {PublicKey: `command="sh" ` + key, From: "203.0.113.7"},
		"two keys":      {PublicKey: key + "\n" + key, From: "203.0.113.7"},
		"rsa":           {PublicKey: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ", From: "203.0.113.7"},
		"no key":        {From: "203.0.113.7"},
		"cidr":          {PublicKey: key, From: "203.0.113.0/24"},
		"name":          {PublicKey: key, From: "new.example.com"},
		"unspecified":   {PublicKey: key, From: "0.0.0.0"},
		"multicast":     {PublicKey: key, From: "ff02::1"},
		"zone":          {PublicKey: key, From: "fe80::1%eth0"},
		"quote in from": {PublicKey: key, From: `1.2.3.4",command="sh`},
		"too long":      {PublicKey: key, From: "203.0.113.7", Days: 31},
		"negative":      {PublicKey: key, From: "203.0.113.7", Days: -1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := k.Allow(t.Context(), req); !errors.Is(err, agentapi.ErrMigrationRejected) {
				t.Fatalf("err = %v", err)
			}

			if _, err := os.Lstat(filepath.Join(k.Dir, KeyFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("key file written for a refused request")
			}
		})
	}
}

func TestAllowRefusesUnsafeDir(t *testing.T) {
	k, _ := newKeys(t)

	if err := os.Mkdir(k.Dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: newKey(t), From: "203.0.113.7"}); err == nil {
		t.Fatal("no error for a directory others can read")
	}
}

func TestHostKeyMissing(t *testing.T) {
	k, _ := newKeys(t)
	k.HostKey = filepath.Join(t.TempDir(), "missing.pub")

	g, err := k.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if g.HostKey != "" {
		t.Fatalf("host key %q", g.HostKey)
	}
}
