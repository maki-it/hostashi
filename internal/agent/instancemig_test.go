// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/migratekey"
)

func TestInstanceMigrationOps(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
	dir := filepath.Join(t.TempDir(), "migrate")
	c, _ := startSiteAgentCfg(t, Config{InstanceMigration: &migratekey.Keys{Dir: dir, HostKey: filepath.Join(dir, "none.pub")}})
	ctx := context.Background()

	_, err = agentapi.InstanceMigrationAllow.Call(ctx, c, agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: "203.0.113.0/24"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	g, err := agentapi.InstanceMigrationAllow.Call(ctx, c, agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: "203.0.113.7"})
	if err != nil || !g.Active || g.Fingerprint != ssh.FingerprintSHA256(pk) {
		t.Fatalf("allow %+v %v", g, err)
	}

	g, err = agentapi.InstanceMigrationGet.Call(ctx, c, agentapi.InstanceMigrationGetRequest{})
	if err != nil || !g.Active || g.From != "203.0.113.7" {
		t.Fatalf("get %+v %v", g, err)
	}

	g, err = agentapi.InstanceMigrationRevoke.Call(ctx, c, agentapi.InstanceMigrationRevokeRequest{})
	if err != nil || g.Active {
		t.Fatalf("revoke %+v %v", g, err)
	}
}
