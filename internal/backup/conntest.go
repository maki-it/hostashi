// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/resticctl"
	"github.com/maki-it/hostashi/internal/statefile"
)

// The connection test (ADR-0081, recommendation 6) runs in
// hostashi-backup-test.service with the backup's sandbox. A target that is
// not saved yet (S3 only) is handed over in TestDir inside the status
// directory, which the unit may write, so it removes the secret when done.
const (
	TestFile = "test.json"
	TestDir  = "test"
	testLock = "test.lock"
	// testTarget holds the target under test, without its secret.
	testTarget = "target.json"
	// TestTimeout bounds one test; the unit's own limit is a little longer.
	TestTimeout = 60 * time.Second
	// testStale is when a test that never reported counts as failed.
	testStale  = 2 * time.Minute
	maxMessage = 300
)

// ErrTestRunning means a connection test is still in progress.
var ErrTestRunning = errors.New("backup: a connection test is in progress")

// StartTest starts a connection test of t, or of the saved target when t
// is nil, and returns the running state at once.
func (a *Agent) StartTest(ctx context.Context, t *Target) (agentapi.BackupTest, error) {
	if t != nil {
		if err := (agentapi.BackupTestRequest{Target: t}).Validate(); err != nil {
			return agentapi.BackupTest{}, err
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if held(filepath.Join(a.statusDir(), testLock)) {
		return agentapi.BackupTest{}, ErrTestRunning
	}

	saved, err := ReadSettings(a.configDir(), owner())
	if err != nil {
		return agentapi.BackupTest{}, err
	}

	dir := filepath.Join(a.statusDir(), TestDir)
	if err := os.RemoveAll(dir); err != nil {
		return agentapi.BackupTest{}, fmt.Errorf("backup: test directory: %w", err)
	}

	repo := ""

	switch {
	case t != nil:
		if err := a.writeTestTarget(dir, saved, *t); err != nil {
			return agentapi.BackupTest{}, err
		}

		repo = t.Repository()
	case saved.Target == nil:
		return agentapi.BackupTest{}, ErrNotReady
	default:
		info, err := a.info()
		if err != nil {
			return agentapi.BackupTest{}, err
		}

		if !info.Ready {
			return agentapi.BackupTest{}, ErrNotReady
		}

		repo = saved.Target.Repository()
	}

	if _, err := os.Stat(filepath.Join(a.configDir(), PasswordFile)); err != nil {
		// The test opens the repository with the server's password, which
		// the first saved target creates.
		if err := ensureDir(a.configDir()); err != nil {
			return agentapi.BackupTest{}, err
		}

		if err := a.ensureSecrets(); err != nil {
			return agentapi.BackupTest{}, err
		}
	}

	st := agentapi.BackupTest{Running: true, Started: time.Now().UTC(), Repository: repo}
	if err := writeJSON(a.statusDir(), TestFile, st); err != nil {
		return agentapi.BackupTest{}, err
	}

	if a.Units != nil {
		if err := a.Units.StartTest(ctx); err != nil {
			return agentapi.BackupTest{}, err
		}
	}

	return st, nil
}

// writeTestTarget puts an unsaved S3 target into dir. Without a new
// secret, the stored one of the same access key ID is used.
func (a *Agent) writeTestTarget(dir string, saved Settings, t Target) error {
	s3 := *t.S3
	secret := s3.SecretAccessKey
	s3.SecretAccessKey = ""
	t.S3 = &s3

	if secret == "" {
		if saved.Target == nil || !saved.Target.IsS3() || saved.Target.S3.AccessKeyID != s3.AccessKeyID {
			return fmt.Errorf("%w: the secret access key is required", ErrInvalid)
		}

		raw, err := statefile.Read(a.configDir(), S3SecretFile, owner(), agentapi.MaxBackupS3Secret+1)
		if err != nil {
			return fmt.Errorf("%w: the secret access key is required", ErrInvalid)
		}

		secret = string(raw)
	}

	if err := ensureDir(dir); err != nil {
		return err
	}

	if err := writeJSON(dir, testTarget, t); err != nil {
		return err
	}

	if err := statefile.Write(dir, S3SecretFile, []byte(secret)); err != nil {
		return err
	}

	if s3.CACert != "" {
		return statefile.Write(dir, S3CAFile, []byte(s3.CACert))
	}

	return nil
}

// TestResult returns the last connection test. A test that never reported
// back within testStale counts as failed.
func (a *Agent) TestResult() (agentapi.BackupTest, error) {
	raw, err := statefile.Read(a.statusDir(), TestFile, owner(), maxFileSize)
	if errors.Is(err, os.ErrNotExist) {
		return agentapi.BackupTest{}, nil
	}

	if err != nil {
		return agentapi.BackupTest{}, err
	}

	var st agentapi.BackupTest
	if err := decodeStrict(raw, &st); err != nil {
		return agentapi.BackupTest{}, fmt.Errorf("backup: test file: %w", err)
	}

	if st.Running && !held(filepath.Join(a.statusDir(), testLock)) && time.Since(st.Started) > testStale {
		st.Running = false
		st.Result = agentapi.BackupTestError
		st.Message = "the test did not finish; see journalctl -u " + resticctl.TestUnit
	}

	return st, nil
}

// TestOnce is hostashi backup test: one connection test as root, started
// by hostashi-backup-test.service. It always writes the result file once
// the lock is taken, and removes the handed-over secret.
func TestOnce(ctx context.Context, cfg RunConfig) error {
	if os.Geteuid() != 0 {
		return errors.New("backup: must run as root")
	}

	cfg = cfg.withDefaults()

	if err := statefile.CheckDir(cfg.StatusDir, 0); err != nil {
		return fmt.Errorf("status directory: %w", err)
	}

	unlock, err := lock(filepath.Join(cfg.StatusDir, testLock))
	if err != nil {
		return err
	}
	defer unlock()

	st := testRun(ctx, cfg)

	return writeJSON(cfg.StatusDir, TestFile, st)
}

func testRun(ctx context.Context, cfg RunConfig) agentapi.BackupTest {
	st := agentapi.BackupTest{Started: time.Now().UTC()}

	finish := func(result, msg string) agentapi.BackupTest {
		st.Finished, st.Result, st.Message = time.Now().UTC(), result, msg

		return st
	}

	dir := filepath.Join(cfg.StatusDir, TestDir)
	defer func() { _ = os.RemoveAll(dir) }()

	settings, err := ReadSettings(cfg.ConfigDir, 0)
	if err != nil {
		return finish(agentapi.BackupTestError, "settings: "+err.Error())
	}

	repo, err := testRepo(settings, cfg, dir)
	if err != nil {
		return finish(agentapi.BackupTestError, err.Error())
	}

	st.Repository = repo.Repository
	repo.Log = cfg.Log
	repo.Timeout = TestTimeout

	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()

	result, msg := ClassifyTest(repo.CatConfig(ctx))

	return finish(result, msg)
}

// testRepo opens the handed-over target in dir, or else the saved one.
func testRepo(saved Settings, cfg RunConfig, dir string) (*resticctl.Repo, error) {
	// The unit runs as root; owner() is root there.
	raw, err := statefile.Read(dir, testTarget, owner(), maxFileSize)

	switch {
	case errors.Is(err, os.ErrNotExist):
		if saved.Target == nil {
			return nil, ErrNotReady
		}

		return NewRepo(saved, cfg.ConfigDir, cfg.CacheDir, cfg.Host)
	case err != nil:
		return nil, err
	}

	var t Target
	if err := decodeStrict(raw, &t); err != nil {
		return nil, fmt.Errorf("test target: %w", err)
	}

	if err := (agentapi.BackupTestRequest{Target: &t}).Validate(); err != nil {
		return nil, err
	}

	s := saved
	s.Target = &t

	r, err := NewRepo(s, cfg.ConfigDir, cfg.CacheDir, cfg.Host)
	if err != nil {
		return nil, err
	}

	r.S3SecretFile = filepath.Join(dir, S3SecretFile)
	if t.S3.CACert != "" {
		r.CACert = filepath.Join(dir, S3CAFile)
	}

	// A test of an unsaved target must not fill the real cache.
	r.CacheDir = filepath.Join(dir, "cache")

	return r, nil
}

// ClassifyTest turns the error of restic cat config into a result and a
// short message for the panel. restic's messages are matched loosely; an
// unknown one is shown as it is.
func ClassifyTest(err error) (string, string) {
	if err == nil {
		return agentapi.BackupTestReady, ""
	}

	switch {
	case errors.Is(err, resticctl.ErrNoRepository):
		return agentapi.BackupTestEmpty, ""
	case errors.Is(err, resticctl.ErrWrongPassword):
		return agentapi.BackupTestWrongPassword, ""
	}

	msg := err.Error()
	low := strings.ToLower(msg)

	result := agentapi.BackupTestError

	switch {
	case containsAny(low, "host key verification failed", "remote host identification has changed", "no matching host key"):
		result = agentapi.BackupTestHostKey
	case containsAny(low, "x509:", "certificate", "tls: "):
		result = agentapi.BackupTestTLS
	case containsAny(low, "nosuchbucket", "bucket does not exist", "no such file or directory"):
		result = agentapi.BackupTestNotFound
	case containsAny(low, "access denied", "accessdenied", "invalidaccesskeyid", "signaturedoesnotmatch",
		"forbidden", "permission denied", "authentication failed", "403"):
		result = agentapi.BackupTestAuth
	case containsAny(low, "no such host", "connection refused", "network is unreachable", "i/o timeout",
		"timeout", "connection reset", "connection closed", "no route to host"):
		result = agentapi.BackupTestNetwork
	case errors.Is(err, context.DeadlineExceeded):
		// restic kept retrying without a message we know.
		result = agentapi.BackupTestNetwork
	}

	msg = strings.TrimPrefix(msg, "resticctl: ")
	if len(msg) > maxMessage {
		msg = msg[:maxMessage] + "…"
	}

	return result, msg
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}

	return false
}
