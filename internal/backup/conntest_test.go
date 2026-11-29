// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/resticctl"
)

// restic is an error as resticctl returns it, with restic's own words.
func restic(stderr string) error { return fmt.Errorf("resticctl: cat exited 1: %s", stderr) }

func TestClassifyTest(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"ok":             {nil, agentapi.BackupTestReady},
		"empty":          {resticctl.ErrNoRepository, agentapi.BackupTestEmpty},
		"wrong password": {resticctl.ErrWrongPassword, agentapi.BackupTestWrongPassword},
		"timeout":        {fmt.Errorf("resticctl: cat: %w", context.DeadlineExceeded), agentapi.BackupTestNetwork},
		"retrying tls":   {fmt.Errorf("resticctl: cat: %w: Load(<config/0>) returned error, retrying after 4s: x509: certificate signed by unknown authority", context.DeadlineExceeded), agentapi.BackupTestTLS},
		"s3 key":         {errors.New("resticctl: cat exited 1: The Access Key Id you provided does not exist in our records. (InvalidAccessKeyId)"), agentapi.BackupTestAuth},
		"s3 signature":   {errors.New("resticctl: cat exited 1: SignatureDoesNotMatch"), agentapi.BackupTestAuth},
		"s3 forbidden":   {restic("Access Denied."), agentapi.BackupTestAuth},
		"bucket":         {errors.New("resticctl: cat exited 1: The specified bucket does not exist"), agentapi.BackupTestNotFound},
		"tls":            {errors.New(`resticctl: cat exited 1: Get "https://s3.test/": tls: failed to verify certificate: x509: certificate signed by unknown authority`), agentapi.BackupTestTLS},
		"dns":            {errors.New("resticctl: cat exited 1: dial tcp: lookup s3.example.com: no such host"), agentapi.BackupTestNetwork},
		"refused":        {errors.New("resticctl: cat exited 1: dial tcp 192.0.2.1:443: connect: connection refused"), agentapi.BackupTestNetwork},
		"ssh login":      {restic("u1@host: Permission denied (publickey)."), agentapi.BackupTestAuth},
		"host key":       {restic("Host key verification failed."), agentapi.BackupTestHostKey},
		"other":          {errors.New("resticctl: cat exited 1: something new"), agentapi.BackupTestError},
	}

	for name, c := range cases {
		got, msg := ClassifyTest(c.err)
		if got != c.want {
			t.Errorf("%s: got %s, want %s (%s)", name, got, c.want, msg)
		}

		if strings.HasPrefix(msg, "resticctl: ") {
			t.Errorf("%s: message keeps the package prefix: %s", name, msg)
		}
	}

	if _, msg := ClassifyTest(errors.New(strings.Repeat("x", 1000))); len(msg) > maxMessage+4 {
		t.Errorf("message not cut: %d", len(msg))
	}
}

func TestStartTest(t *testing.T) {
	ctx := context.Background()
	a, units := newAgent(t)

	if _, err := a.StartTest(ctx, nil); !errors.Is(err, ErrNotReady) {
		t.Fatalf("test without a target: %v", err)
	}

	// An SFTP target is tested only as saved.
	if _, err := a.StartTest(ctx, storageBox()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unsaved SFTP target: %v", err)
	}

	// An unsaved S3 target without a secret and nothing stored.
	noSecret := s3Target()
	noSecret.S3.SecretAccessKey = ""

	if _, err := a.StartTest(ctx, noSecret); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unsaved S3 target without a secret: %v", err)
	}

	cand := s3Target()
	cand.S3.CACert = testCA(t)

	st, err := a.StartTest(ctx, cand)
	if err != nil || !st.Running || st.Repository != "s3:https://fsn1.your-objectstorage.com/maki-backups/web3" || units.calls[len(units.calls)-1] != "test" {
		t.Fatalf("start: %+v, %v, %v", st, err, units.calls)
	}

	dir := filepath.Join(a.StatusDir, TestDir)

	raw, _ := os.ReadFile(filepath.Join(dir, testTarget))
	if strings.Contains(string(raw), "s3cr3t") || !strings.Contains(string(raw), "maki-backups") {
		t.Fatalf("handed-over target %s", raw)
	}

	if sec, _ := os.ReadFile(filepath.Join(dir, S3SecretFile)); string(sec) != "s3cr3t/Key+value" {
		t.Fatalf("handed-over secret %q", sec)
	}

	if _, err := os.Stat(filepath.Join(a.ConfigDir, PasswordFile)); err != nil {
		t.Fatalf("no password for the test: %v", err)
	}

	// Nothing is saved by a test.
	if info, _ := a.Get(); info.Settings.Target != nil {
		t.Fatalf("test saved the target: %+v", info.Settings.Target)
	}

	// The unit reads the handed-over target, with the secret and CA from
	// the test directory and its own cache.
	saved, _ := ReadSettings(a.ConfigDir, owner())
	cfg := RunConfig{ConfigDir: a.ConfigDir, StatusDir: a.StatusDir, CacheDir: "/var/cache/hostashi-backup", Host: "web3.example.com"}.withDefaults()

	repo, err := testRepo(saved, cfg, dir)
	if err != nil || repo.S3SecretFile != filepath.Join(dir, S3SecretFile) || repo.CACert != filepath.Join(dir, S3CAFile) ||
		repo.CacheDir != filepath.Join(dir, "cache") || repo.S3KeyID != "AKIAEXAMPLE01" {
		t.Fatalf("test repo %+v, %v", repo, err)
	}

	// A test that never reports back counts as failed after a while.
	old := agentapi.BackupTest{Running: true, Started: time.Now().Add(-time.Hour)}
	if err := writeJSON(a.StatusDir, TestFile, old); err != nil {
		t.Fatal(err)
	}

	if got, err := a.TestResult(); err != nil || got.Running || got.Result != agentapi.BackupTestError {
		t.Fatalf("stale test: %+v, %v", got, err)
	}

	// A saved S3 target: no new secret needed for the same key ID.
	s := DefaultSettings()
	s.Target = s3Target()

	if _, err := a.Set(ctx, s); err != nil {
		t.Fatal(err)
	}

	again := s3Target()
	again.S3.SecretAccessKey = ""

	if _, err := a.StartTest(ctx, again); err != nil {
		t.Fatalf("candidate with the stored secret: %v", err)
	}

	if sec, _ := os.ReadFile(filepath.Join(dir, S3SecretFile)); string(sec) != "s3cr3t/Key+value" {
		t.Fatalf("stored secret not handed over: %q", sec)
	}

	// The saved target leaves no candidate behind.
	if _, err := a.StartTest(ctx, nil); err != nil {
		t.Fatalf("saved target: %v", err)
	}

	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("candidate kept for a test of the saved target: %v", err)
	}

	if repo, err := testRepo(mustRead(t, a), cfg, dir); err != nil || repo.S3SecretFile != filepath.Join(a.ConfigDir, S3SecretFile) {
		t.Fatalf("saved test repo %+v, %v", repo, err)
	}
}
