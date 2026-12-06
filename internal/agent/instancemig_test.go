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
	"github.com/maki-it/hostashi/internal/cpsource"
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

func TestInstanceSourceOps(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "instance-source")
	c, _ := startSiteAgentCfg(t, Config{InstanceSource: &cpsource.Source{Dir: dir, Comment: "hostashi-migrate"}})
	ctx := context.Background()

	got, err := agentapi.InstanceSourceGet.Call(ctx, c, agentapi.InstanceSourceGetRequest{})
	if err != nil || got != (agentapi.InstanceSourceInfo{}) {
		t.Fatalf("empty get %+v %v", got, err)
	}

	_, err = agentapi.InstanceSourceHostKey.Call(ctx, c, agentapi.InstanceSourceHostKeyRequest{Key: "x"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	info, err := agentapi.InstanceSourceSet.Call(ctx, c, agentapi.InstanceSourceSetRequest{Host: "203.0.113.5", Port: 22})
	if err != nil || info.Host != "203.0.113.5" || info.Ready || info.HostKey != "" {
		t.Fatalf("set %+v %v", info, err)
	}

	key, err := agentapi.DecodeMigrationCode(info.Code)
	if err != nil {
		t.Fatalf("code %q: %v", info.Code, err)
	}

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	hk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	info, err = agentapi.InstanceSourceHostKey.Call(ctx, c, agentapi.InstanceSourceHostKeyRequest{Key: string(ssh.MarshalAuthorizedKey(hk))})
	if err != nil || !info.Ready || info.HostKey != ssh.FingerprintSHA256(hk) {
		t.Fatalf("host key %+v %v", info, err)
	}

	// Another port of the same host keeps the key but drops the pin.
	info, err = agentapi.InstanceSourceSet.Call(ctx, c, agentapi.InstanceSourceSetRequest{Host: "203.0.113.5", Port: 2222})
	if err != nil || info.Ready {
		t.Fatalf("new port %+v %v", info, err)
	}

	if k2, _ := agentapi.DecodeMigrationCode(info.Code); k2 != key {
		t.Fatal("the key changed with the address")
	}

	info, err = agentapi.InstanceSourceDelete.Call(ctx, c, agentapi.InstanceSourceDeleteRequest{})
	if err != nil || info != (agentapi.InstanceSourceInfo{}) {
		t.Fatalf("delete %+v %v", info, err)
	}
}
