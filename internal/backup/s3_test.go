// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func s3Target() *Target {
	return &Target{Kind: agentapi.BackupKindS3, S3: &agentapi.BackupS3{
		Endpoint: "fsn1.your-objectstorage.com", Bucket: "maki-backups", Prefix: "web3",
		Region: "fsn1", AccessKeyID: "AKIAEXAMPLE01", SecretAccessKey: "s3cr3t/Key+value",
	}}
}

func testCA(t *testing.T) string {
	t.Helper()

	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestS3TargetValidate(t *testing.T) {
	ok := s3Target()
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid S3 target refused: %v", err)
	}

	if got := ok.Repository(); got != "s3:https://fsn1.your-objectstorage.com/maki-backups/web3" {
		t.Errorf("repository %q", got)
	}

	if ok.KnownHostsName() != "" {
		t.Error("an S3 target has a known_hosts name")
	}

	good := map[string]func(s *agentapi.BackupS3){
		"port":            func(s *agentapi.BackupS3) { s.Endpoint = "minio.example.lan:9000" },
		"ipv4":            func(s *agentapi.BackupS3) { s.Endpoint = "192.0.2.10:9000" },
		"ipv6 with port":  func(s *agentapi.BackupS3) { s.Endpoint = "[2001:db8::10]:9000" },
		"ipv6 bare":       func(s *agentapi.BackupS3) { s.Endpoint = "[2001:db8::10]" },
		"no prefix":       func(s *agentapi.BackupS3) { s.Prefix = "" },
		"deep prefix":     func(s *agentapi.BackupS3) { s.Prefix = "servers/web3/restic" },
		"no region":       func(s *agentapi.BackupS3) { s.Region = "" },
		"path lookup":     func(s *agentapi.BackupS3) { s.BucketLookup = agentapi.BackupS3LookupPath },
		"keep secret":     func(s *agentapi.BackupS3) { s.SecretAccessKey = "" },
		"bucket with dot": func(s *agentapi.BackupS3) { s.Bucket = "backups.maki-it" },
		"own CA":          func(s *agentapi.BackupS3) { s.CACert = testCA(t) },
	}

	for name, mutate := range good {
		tg := s3Target()
		mutate(tg.S3)

		if err := tg.Validate(); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	bad := map[string]func(tg *Target){
		"no s3 block":         func(tg *Target) { tg.S3 = nil },
		"sftp fields":         func(tg *Target) { tg.Host = "example.com" },
		"sftp port":           func(tg *Target) { tg.Port = 22 },
		"unknown kind":        func(tg *Target) { tg.Kind = "rclone" },
		"s3 block on sftp":    func(tg *Target) { tg.Kind = agentapi.BackupKindSFTP },
		"url as endpoint":     func(tg *Target) { tg.S3.Endpoint = "https://s3.example.com" },
		"path in endpoint":    func(tg *Target) { tg.S3.Endpoint = "s3.example.com/x" },
		"uppercase endpoint":  func(tg *Target) { tg.S3.Endpoint = "S3.example.com" },
		"loopback endpoint":   func(tg *Target) { tg.S3.Endpoint = "127.0.0.1:9000" },
		"ipv6 no brackets":    func(tg *Target) { tg.S3.Endpoint = "2001:db8::10" },
		"ipv4 in brackets":    func(tg *Target) { tg.S3.Endpoint = "[192.0.2.1]:9000" },
		"port zero":           func(tg *Target) { tg.S3.Endpoint = "s3.example.com:0" },
		"port too large":      func(tg *Target) { tg.S3.Endpoint = "s3.example.com:70000" },
		"port leading zero":   func(tg *Target) { tg.S3.Endpoint = "s3.example.com:09000" },
		"empty endpoint":      func(tg *Target) { tg.S3.Endpoint = "" },
		"short bucket":        func(tg *Target) { tg.S3.Bucket = "ab" },
		"uppercase bucket":    func(tg *Target) { tg.S3.Bucket = "Backups" },
		"bucket with slash":   func(tg *Target) { tg.S3.Bucket = "a/b" },
		"bucket dotdot":       func(tg *Target) { tg.S3.Bucket = "a..b" },
		"bucket dash end":     func(tg *Target) { tg.S3.Bucket = "backups-" },
		"prefix dotdot":       func(tg *Target) { tg.S3.Prefix = "a/../b" },
		"prefix absolute":     func(tg *Target) { tg.S3.Prefix = "/web3" },
		"prefix with space":   func(tg *Target) { tg.S3.Prefix = "web 3" },
		"region with space":   func(tg *Target) { tg.S3.Region = "eu central" },
		"region option":       func(tg *Target) { tg.S3.Region = "-x" },
		"bad lookup":          func(tg *Target) { tg.S3.BucketLookup = "virtual" },
		"empty key id":        func(tg *Target) { tg.S3.AccessKeyID = "" },
		"key id with equals":  func(tg *Target) { tg.S3.AccessKeyID = "a=b" },
		"secret with space":   func(tg *Target) { tg.S3.SecretAccessKey = "a b" },
		"secret with newline": func(tg *Target) { tg.S3.SecretAccessKey = "a\nAWS_X=1" },
		"secret too long":     func(tg *Target) { tg.S3.SecretAccessKey = strings.Repeat("a", 257) },
		"CA not PEM":          func(tg *Target) { tg.S3.CACert = "not a certificate" },
	}

	for name, mutate := range bad {
		tg := s3Target()
		mutate(tg)

		if err := tg.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestAgentSetupS3(t *testing.T) {
	ctx := context.Background()
	a, units := newAgent(t)

	s := DefaultSettings()
	s.Target = s3Target()
	s.Target.S3.SecretAccessKey = ""

	if _, err := a.Set(ctx, s); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S3 target without a secret: %v", err)
	}

	s.Target = s3Target()

	info, err := a.Set(ctx, s)
	if err != nil {
		t.Fatal(err)
	}

	if !info.Ready || !info.S3SecretSet || info.Settings.Target.S3.SecretAccessKey != "" || info.HostKey != "" {
		t.Fatalf("after set: %+v", info)
	}

	if got := strings.Join(units.calls, ","); got != "reload,enable" {
		t.Errorf("units: %s", got)
	}

	raw, _ := os.ReadFile(filepath.Join(a.ConfigDir, SettingsFile))
	if strings.Contains(string(raw), "s3cr3t") {
		t.Fatalf("secret in the settings file: %s", raw)
	}

	sec, err := os.ReadFile(filepath.Join(a.ConfigDir, S3SecretFile))
	if st, _ := os.Stat(filepath.Join(a.ConfigDir, S3SecretFile)); err != nil || string(sec) != "s3cr3t/Key+value" || st.Mode().Perm() != 0o600 {
		t.Fatalf("secret file %q %v", sec, err)
	}

	got, _ := a.Get()
	if got.Settings.Target.S3.SecretAccessKey != "" || !got.S3SecretSet {
		t.Fatalf("get: %+v", got.Settings.Target.S3)
	}

	// Without a new secret the stored one stays, for the same key ID.
	s.Target.S3.SecretAccessKey = ""
	s.Target.S3.Prefix = "web3-new"

	if info, err = a.Set(ctx, s); err != nil || !info.Ready {
		t.Fatalf("keep secret: %+v, %v", info, err)
	}

	// Another key ID needs its own secret.
	s.Target.S3.AccessKeyID = "AKIAOTHER02"
	if _, err := a.Set(ctx, s); !errors.Is(err, ErrInvalid) {
		t.Fatalf("new key ID without a secret: %v", err)
	}

	// The CA is written next to the secret and removed again.
	s.Target.S3.AccessKeyID = "AKIAEXAMPLE01"
	s.Target.S3.CACert = testCA(t)

	if _, err := a.Set(ctx, s); err != nil {
		t.Fatal(err)
	}

	if ca, err := os.ReadFile(filepath.Join(a.ConfigDir, S3CAFile)); err != nil || string(ca) != s.Target.S3.CACert {
		t.Fatalf("CA file: %v", err)
	}

	repo, err := NewRepo(mustRead(t, a), a.ConfigDir, "/var/cache/hostashi-backup", "web3.example.com")
	if err != nil || repo.S3KeyID != "AKIAEXAMPLE01" || repo.S3SecretFile != filepath.Join(a.ConfigDir, S3SecretFile) ||
		repo.CACert != filepath.Join(a.ConfigDir, S3CAFile) || repo.S3Region != "fsn1" || repo.SSHKey != "" {
		t.Fatalf("repo %+v, %v", repo, err)
	}

	s.Target.S3.CACert = ""
	if _, err := a.Set(ctx, s); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(a.ConfigDir, S3CAFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CA file kept: %v", err)
	}

	// An S3 target takes no host key.
	if _, err := a.SetHostKey(ctx, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"); !errors.Is(err, ErrNotReady) {
		t.Errorf("host key for S3: %v", err)
	}

	exp, err := ExportKeys(a.ConfigDir, filepath.Join(a.ConfigDir, "missing"))
	if err != nil || exp.AccessKeyID != "AKIAEXAMPLE01" || !strings.HasPrefix(exp.Repository, "s3:https://") || strings.Contains(exp.Repository, "s3cr3t") {
		t.Fatalf("export %+v, %v", exp, err)
	}

	// Back to SFTP removes the secret.
	s.Target = storageBox()
	if info, err = a.Set(ctx, s); err != nil || info.Ready || info.S3SecretSet {
		t.Fatalf("back to sftp: %+v, %v", info, err)
	}

	if _, err := os.Stat(filepath.Join(a.ConfigDir, S3SecretFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("secret kept after leaving S3: %v", err)
	}
}

func mustRead(t *testing.T, a *Agent) Settings {
	t.Helper()

	s, err := ReadSettings(a.ConfigDir, owner())
	if err != nil {
		t.Fatal(err)
	}

	return s
}
