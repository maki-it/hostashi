// SPDX-License-Identifier: AGPL-3.0-or-later

package migratekey

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
)

// TestGrantAgainstOpenSSH checks ADR-0094 against a real sshd with the
// installer's drop-in (packaging/ssh/11-hostashi-migrate.conf): a key that
// Allow writes into DefaultDir lets root in over a read-only SFTP session,
// only from the granted address and only before the expiry time. It runs
// as root in the CI container (see .github/workflows/go.yml), where sshd
// listens on HOSTASHI_TEST_SSHD_PORT and root has no other keys.
func TestGrantAgainstOpenSSH(t *testing.T) {
	port := os.Getenv("HOSTASHI_TEST_SSHD_PORT")
	if port == "" {
		t.Skip("HOSTASHI_TEST_SSHD_PORT not set (container test)")
	}

	hostRaw, err := os.ReadFile(DefaultHostKey)
	if err != nil {
		t.Fatal(err)
	}

	hostKey, _, _, _, err := ssh.ParseAuthorizedKey(hostRaw)
	if err != nil {
		t.Fatal(err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}

	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	addr := net.JoinHostPort("127.0.0.1", port)
	cfg := &ssh.ClientConfig{
		User: "root", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.FixedHostKey(hostKey), HostKeyAlgorithms: []string{hostKey.Type()},
		Timeout: 10 * time.Second,
	}

	dial := func() (*ssh.Client, error) { return ssh.Dial("tcp", addr, cfg) }

	// refused checks that the server turned the key down, not that the
	// connection failed for another reason such as the host key.
	refused := func(t *testing.T, what string) {
		t.Helper()

		c, err := dial()
		if err == nil {
			_ = c.Close()

			t.Fatal(what)
		}

		if !strings.Contains(err.Error(), "unable to authenticate") {
			t.Fatalf("%s: failed for another reason: %v", what, err)
		}
	}

	t.Run("no grant, no login", func(t *testing.T) {
		k := &Keys{Dir: DefaultDir}
		if _, err := k.Revoke(t.Context()); err != nil {
			t.Fatal(err)
		}

		refused(t, "logged in without a grant")
	})

	t.Run("granted address reads, read-only", func(t *testing.T) {
		k := &Keys{Dir: DefaultDir}
		if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: pub, From: "127.0.0.1", Days: 1}); err != nil {
			t.Fatal(err)
		}

		conn, err := dial()
		if err != nil {
			t.Fatal(err)
		}

		defer conn.Close()

		c, err := sftp.NewClient(conn)
		if err != nil {
			t.Fatal(err)
		}

		defer c.Close()

		if _, err := c.Stat("/etc/hostname"); err != nil {
			t.Fatalf("cannot read: %v", err)
		}

		if f, err := c.Create("/root/written"); err == nil {
			_ = f.Close()

			t.Fatal("created a file")
		}

		if _, err := c.Stat(DefaultDir + "/" + KeyFile); err != nil {
			t.Fatalf("key file: %v", err)
		}
	})

	t.Run("paired like the panels do", func(t *testing.T) {
		// New server: its own source with a key and the migration code.
		src := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "instance-source"), Comment: "hostashi-migrate"}

		p, err := strconv.Atoi(port)
		if err != nil {
			t.Fatal(err)
		}

		info, err := src.Set(agentapi.CloudPanelSource{Host: "127.0.0.1", Port: p})
		if err != nil {
			t.Fatal(err)
		}

		code, err := agentapi.EncodeMigrationCode(info.PublicKey)
		if err != nil {
			t.Fatal(err)
		}

		// Old server: the code goes in, the host key comes out.
		key, err := agentapi.DecodeMigrationCode(code)
		if err != nil {
			t.Fatal(err)
		}

		k := &Keys{Dir: DefaultDir}

		g, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: "127.0.0.1", Days: 1})
		if err != nil {
			t.Fatal(err)
		}

		if g.HostKey == "" {
			t.Fatal("no host key in the grant")
		}

		// New server: pin it and connect.
		if _, err := src.SetHostKey(g.HostKey); err != nil {
			t.Fatal(err)
		}

		conn, err := src.Dial(context.Background())
		if err != nil {
			t.Fatal(err)
		}

		defer conn.Close()

		c, err := sftp.NewClient(conn)
		if err != nil {
			t.Fatal(err)
		}

		defer c.Close()

		if _, err := c.Stat("/etc/hostname"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("other address refused", func(t *testing.T) {
		k := &Keys{Dir: DefaultDir}
		if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: pub, From: "192.0.2.1", Days: 1}); err != nil {
			t.Fatal(err)
		}

		refused(t, "logged in from an address that is not granted")
	})

	t.Run("expired refused", func(t *testing.T) {
		k := &Keys{Dir: DefaultDir, Now: func() time.Time { return time.Now().Add(-48 * time.Hour) }}
		if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: pub, From: "127.0.0.1", Days: 1}); err != nil {
			t.Fatal(err)
		}

		refused(t, "logged in after the expiry time")
	})

	t.Run("revoked refused", func(t *testing.T) {
		k := &Keys{Dir: DefaultDir}
		if _, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: pub, From: "127.0.0.1", Days: 1}); err != nil {
			t.Fatal(err)
		}

		if _, err := k.Revoke(t.Context()); err != nil {
			t.Fatal(err)
		}

		refused(t, "logged in after revoke")
	})
}
