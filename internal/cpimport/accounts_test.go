// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func localSFTP(t *testing.T) *sftp.Client {
	t.Helper()

	srvConn, cliConn := net.Pipe()

	srv, err := sftp.NewServer(srvConn, sftp.ReadOnly())
	if err != nil {
		t.Fatal(err)
	}

	go func() { _ = srv.Serve() }()

	c, err := sftp.NewClientPipe(cliConn, cliConn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = c.Close(); _ = srv.Close() })

	return c
}

func TestRemotePassword(t *testing.T) {
	c := localSFTP(t)
	dir := t.TempDir()
	pw := agentapi.GenerateDBPassword()

	good := filepath.Join(dir, "db_password")
	must(t, os.WriteFile(good, []byte(pw+"\n"), 0o600))

	if got, err := remotePassword(c, good); err != nil || got != pw {
		t.Fatalf("password %q %v", got, err)
	}

	for name, body := range map[string]string{
		"quote": "it's\n",
		"long":  strings.Repeat("a", 300),
		"empty": "\n",
	} {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o600))

		if _, err := remotePassword(c, p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if _, err := remotePassword(c, filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "dump user") {
		t.Fatalf("missing: %v", err)
	}
}

const testHash = "*6BB4837EB74329105EE4568DDA7DC67ED2CA2AD9"

func TestAdoptAccounts(t *testing.T) {
	a, _ := newAgent(t, true)
	must(t, ensureDir(a.Dir))

	now := time.Now()
	for _, r := range []Import{
		{ID: "000000000000000a", Site: "blog", Home: true, State: agentapi.ImportDone, Created: now.Add(-2 * time.Minute)},
		{ID: "000000000000000b", Site: "blog", Home: true, State: agentapi.ImportFailed, Created: now.Add(-time.Minute)},
		{ID: "000000000000000c", Site: "shop", Home: true, State: agentapi.ImportDone, Created: now},
	} {
		must(t, writeRecord(a.Dir, r))
	}

	accounts := []agentapi.InstanceDBAccount{
		{User: "blog_wp", Database: "blog_db", Plugin: agentapi.DBPluginNative, Hash: testHash},
		{User: "blog_ro", Database: "blog_db", Plugin: agentapi.DBPluginEd25519, Hash: strings.Repeat("A", 43)},
	}
	must(t, writeAccounts(a.Dir, "000000000000000a", accounts))

	if fi, err := os.Stat(filepath.Join(a.Dir, accountsFile("000000000000000a"))); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("accounts file %v %v", fi, err)
	}

	var got []string

	users, err := a.AdoptAccounts("blog", func(acc agentapi.InstanceDBAccount) error {
		got = append(got, acc.User+"="+acc.Hash)

		return nil
	})
	if err != nil || !slices.Equal(users, []string{"blog_wp", "blog_ro"}) || got[0] != "blog_wp="+testHash {
		t.Fatalf("adopt %v %v %v", users, got, err)
	}

	// Taken: the hashes are gone.
	if _, err := a.AdoptAccounts("blog", func(agentapi.InstanceDBAccount) error { return nil }); !errors.Is(err, ErrNoAccounts) {
		t.Fatalf("second: %v", err)
	}

	// The newest finished copy of shop read none.
	if _, err := a.AdoptAccounts("shop", func(agentapi.InstanceDBAccount) error { return nil }); !errors.Is(err, ErrNoAccounts) {
		t.Fatalf("shop: %v", err)
	}

	if _, err := a.AdoptAccounts("../x", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad site: %v", err)
	}

	// A failure keeps the hashes for another try; a hash the agent does
	// not take is refused before anything happens.
	must(t, writeAccounts(a.Dir, "000000000000000c", accounts[:1]))

	if _, err := a.AdoptAccounts("shop", func(agentapi.InstanceDBAccount) error { return errors.New("server down") }); err == nil || !strings.Contains(err.Error(), "blog_wp") {
		t.Fatalf("failure: %v", err)
	}

	bad := []agentapi.InstanceDBAccount{{User: "shop_wp", Database: "shop_db", Plugin: "unix_socket"}}
	must(t, writeAccounts(a.Dir, "000000000000000c", bad))

	called := false
	if _, err := a.AdoptAccounts("shop", func(agentapi.InstanceDBAccount) error { called = true; return nil }); err == nil || called {
		t.Fatalf("bad plugin: %v (called %v)", err, called)
	}
}
