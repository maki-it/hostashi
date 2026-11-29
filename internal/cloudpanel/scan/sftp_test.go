// SPDX-License-Identifier: AGPL-3.0-or-later

package scan_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/cloudpanel/scan"
)

// sftpClient serves the local file system read-only over an in-process
// SFTP session, like sftp-server -R on the old server.
func sftpClient(t *testing.T) *sftp.Client {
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

	t.Cleanup(func() {
		_ = c.Close()
		_ = srv.Close()
	})

	return c
}

func runSFTP(t *testing.T, dir string) *scan.Report {
	t.Helper()

	rep, err := scan.RunSFTP(sftpClient(t), scan.Options{Root: dir, RequireRootOwned: os.Geteuid() == 0, Now: now})
	if err != nil {
		t.Fatal(err)
	}

	return rep
}

// comparableJSON drops what SFTP cannot measure the same way: the bytes of a
// home (sizes instead of blocks) and the estimate flag, and the messages of
// findings, which quote the reader's own error text. Codes, sources and
// lines must match.
func comparableJSON(t *testing.T, rep *scan.Report) string {
	t.Helper()

	noMsg := func(fs []scan.Finding) {
		for i := range fs {
			fs[i].Msg = ""
		}
	}

	for i := range rep.Sites {
		if u := rep.Sites[i].Usage; u != nil {
			c := *u
			c.Bytes, c.Apparent = 0, false
			rep.Sites[i].Usage = &c
		}

		noMsg(rep.Sites[i].Findings)
	}

	noMsg(rep.Ignored)
	noMsg(rep.Orphans)
	noMsg(rep.Global)

	b, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func sameAsLocal(t *testing.T, dir string) (*scan.Report, *scan.Report) {
	t.Helper()

	local, remote := run(t, dir), runSFTP(t, dir)

	l, r := comparableJSON(t, local), comparableJSON(t, remote)
	if l != r {
		t.Fatalf("SFTP scan differs from the local scan\nlocal:\n%s\nsftp:\n%s", l, r)
	}

	return local, remote
}

func TestSFTPMatchesLocalOnFixture(t *testing.T) {
	dir, _ := build(t)

	local := run(t, dir)
	remote := runSFTP(t, dir)

	if len(remote.Sites) == 0 || len(remote.Sites) != len(local.Sites) {
		t.Fatalf("sites: local %d, sftp %d", len(local.Sites), len(remote.Sites))
	}

	measured := 0

	for _, s := range remote.Sites {
		if s.Usage == nil {
			continue
		}

		measured++

		if !s.Usage.Apparent || s.Usage.Bytes <= 0 || s.Usage.Inodes <= 0 {
			t.Errorf("%s: usage over SFTP must be a marked estimate, got %+v", s.Name, *s.Usage)
		}
	}

	if measured == 0 {
		t.Fatal("no home measured over SFTP")
	}

	if l, r := comparableJSON(t, local), comparableJSON(t, remote); l != r {
		t.Fatalf("SFTP scan differs from the local scan\nlocal:\n%s\nsftp:\n%s", l, r)
	}
}

func TestSFTPHostileTrees(t *testing.T) {
	t.Run("relative symlink, FIFO and directory in sites-enabled", func(t *testing.T) {
		dir, _ := build(t)
		en := filepath.Join(dir, "etc/nginx/sites-enabled")

		av := filepath.Join(dir, "etc/nginx/sites-available")
		must(t, os.MkdirAll(av, 0o755))
		must(t, os.Rename(filepath.Join(en, "iota-landing.de.conf"), filepath.Join(av, "iota-landing.de.conf")))
		must(t, os.Symlink("../sites-available/iota-landing.de.conf", filepath.Join(en, "iota-landing.de.conf")))
		must(t, syscall.Mkfifo(filepath.Join(en, "fifo.conf"), 0o644))
		must(t, os.Mkdir(filepath.Join(en, "dir.conf"), 0o755))

		done := make(chan *scan.Report, 1)

		go func() { _, r := sameAsLocal(t, dir); done <- r }()

		select {
		case rep := <-done:
			got := byVhost(rep)
			for _, n := range []string{"fifo.conf", "dir.conf"} {
				if got[n].Status != scan.StatusBlocked {
					t.Errorf("%s: want blocked, got %+v", n, got[n])
				}
			}

			if _, ok := got["iota-landing.de.conf"]; !ok {
				t.Error("relative symlink in sites-enabled must be followed")
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the SFTP scan hangs on a FIFO")
		}
	})

	t.Run("authorized_keys: owner and symlink", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("ownership checks need root")
		}

		dir, _ := build(t)
		home := filepath.Join(dir, "home/alpha")

		st, err := os.Stat(home)
		must(t, err)

		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			t.Fatal("no stat_t")
		}

		uid := int(sys.Uid)

		must(t, os.Mkdir(filepath.Join(home, ".ssh"), 0o700))
		must(t, os.Lchown(filepath.Join(home, ".ssh"), uid, uid))

		pub, _, err := ed25519.GenerateKey(rand.Reader)
		must(t, err)

		pk, err := ssh.NewPublicKey(pub)
		must(t, err)

		line := strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pk)), "\n")
		keys := filepath.Join(home, ".ssh/authorized_keys")
		must(t, os.WriteFile(keys, []byte(line+" kim@laptop\n"), 0o600))
		must(t, os.Lchown(keys, uid, uid))

		_, rep := sameAsLocal(t, dir)
		if s := byVhost(rep)["alpha-shop.de.conf"]; len(s.SSHKeys) != 1 || s.SSHKeys[0].Public != line {
			t.Fatalf("owned key: %+v %+v", s.SSHKeys, s.Findings)
		}

		must(t, os.Lchown(keys, 0, 0))

		_, rep = sameAsLocal(t, dir)
		if s := byVhost(rep)["alpha-shop.de.conf"]; len(s.SSHKeys) != 0 || !hasCode(s, "ssh_keys_unreadable") {
			t.Fatalf("root-owned: %+v %+v", s.SSHKeys, s.Findings)
		}

		// A symlink to a file the user owns elsewhere is still refused,
		// as O_NOFOLLOW refuses it locally.
		other := filepath.Join(home, "keys")
		must(t, os.Rename(keys, other))
		must(t, os.Lchown(other, uid, uid))
		must(t, os.Symlink(other, keys))

		_, rep = sameAsLocal(t, dir)
		if s := byVhost(rep)["alpha-shop.de.conf"]; len(s.SSHKeys) != 0 || !hasCode(s, "ssh_keys_unreadable") {
			t.Fatalf("symlink: %+v %+v", s.SSHKeys, s.Findings)
		}
	})

	t.Run("config file writable by others", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("the root-owned check runs only as root")
		}

		dir, _ := build(t)
		must(t, os.Chmod(filepath.Join(dir, "etc/nginx/sites-enabled/alpha-shop.de.conf"), 0o666))

		_, rep := sameAsLocal(t, dir)
		if s := byVhost(rep)["alpha-shop.de.conf"]; s.Status != scan.StatusBlocked {
			t.Fatalf("world-writable vhost must be refused: %+v", s.Findings)
		}
	})
}

func TestSFTPRootMustBeAbsolute(t *testing.T) {
	for _, root := range []string{"srv", "./srv", "/srv\x00x"} {
		if _, err := scan.RunSFTP(sftpClient(t), scan.Options{Root: root}); err == nil {
			t.Errorf("root %q: want an error", root)
		}
	}
}

func TestSFTPUsageDoesNotFollowSymlinks(t *testing.T) {
	dir, _ := build(t)
	home := filepath.Join(dir, "home/alpha")

	// A big tree outside the home, linked from inside it, must not count.
	outside := filepath.Join(filepath.Dir(dir), "outside")
	must(t, os.MkdirAll(outside, 0o755))
	must(t, os.WriteFile(filepath.Join(outside, "big"), make([]byte, 1<<20), 0o644))
	must(t, os.Symlink(outside, filepath.Join(home, "link")))
	must(t, os.WriteFile(filepath.Join(home, "file"), make([]byte, 4096), 0o644))

	rep := runSFTP(t, dir)

	s := byVhost(rep)["alpha-shop.de.conf"]
	if s.Usage == nil || !s.Usage.Apparent {
		t.Fatalf("usage: %+v", s.Usage)
	}

	if s.Usage.Bytes < 4096 || s.Usage.Bytes >= 1<<20 {
		t.Fatalf("bytes %d: want the file, not the linked tree", s.Usage.Bytes)
	}
}

func TestSFTPProgress(t *testing.T) {
	dir, _ := build(t)

	var got []scan.Progress

	rep, err := scan.RunSFTP(sftpClient(t), scan.Options{Root: dir, RequireRootOwned: os.Geteuid() == 0, Now: now, Progress: func(p scan.Progress) { got = append(got, p) }})
	if err != nil {
		t.Fatal(err)
	}

	checkProgress(t, got, homesOf(rep))
}
