// SPDX-License-Identifier: AGPL-3.0-or-later

package resticctl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func validS3Repo() *Repo {
	return &Repo{
		Repository:   "s3:https://fsn1.your-objectstorage.com/maki-backups/web3",
		PasswordFile: "/etc/hostashi-agent/backup/password",
		CacheDir:     "/var/cache/hostashi-backup",
		S3KeyID:      "AKIAEXAMPLE01",
		S3SecretFile: "/etc/hostashi-agent/backup/s3-secret",
		Host:         "web3.example.com",
	}
}

func TestValidateS3(t *testing.T) {
	if err := validS3Repo().validate(); err != nil {
		t.Fatalf("valid S3 repo refused: %v", err)
	}

	for _, repo := range []string{
		"s3:https://minio.example.lan:9000/backups",
		"s3:https://192.0.2.10:9000/backups/a/b",
		"s3:https://[2001:db8::10]:9000/backups",
		"s3:https://[2001:db8::10]/backups.maki",
	} {
		r := validS3Repo()
		r.Repository = repo

		if err := r.validate(); err != nil {
			t.Errorf("%s refused: %v", repo, err)
		}
	}

	bad := map[string]func(r *Repo){
		"plain http":        func(r *Repo) { r.Repository = "s3:http://s3.example.com/backups" },
		"no scheme":         func(r *Repo) { r.Repository = "s3:s3.example.com/backups" },
		"no bucket":         func(r *Repo) { r.Repository = "s3:https://s3.example.com" },
		"user info":         func(r *Repo) { r.Repository = "s3:https://key:secret@s3.example.com/backups" },
		"query":             func(r *Repo) { r.Repository = "s3:https://s3.example.com/backups?x=1" },
		"dotdot prefix":     func(r *Repo) { r.Repository = "s3:https://s3.example.com/backups/../x" },
		"port zero":         func(r *Repo) { r.Repository = "s3:https://s3.example.com:0/backups" },
		"port too large":    func(r *Repo) { r.Repository = "s3:https://s3.example.com:70000/backups" },
		"no key id":         func(r *Repo) { r.S3KeyID = "" },
		"key id with space": func(r *Repo) { r.S3KeyID = "a b" },
		"relative secret":   func(r *Repo) { r.S3SecretFile = "s3-secret" },
		"region option":     func(r *Repo) { r.S3Region = "x -o y" },
		"bad lookup":        func(r *Repo) { r.S3BucketLookup = "virtual" },
		"relative CA":       func(r *Repo) { r.CACert = "ca.pem" },
	}

	for name, mutate := range bad {
		r := validS3Repo()
		mutate(r)

		if err := r.validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

// TestS3Invocation runs a fake restic that records its arguments and
// environment: the key comes only through the two AWS variables, the
// options are fixed flags, and no ssh arguments are passed.
func TestS3Invocation(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	bin := filepath.Join(dir, "restic")

	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >" + out + ".args\nenv >" + out + ".env\necho '{\"message_type\":\"x\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	secret := filepath.Join(dir, "s3-secret")
	if err := os.WriteFile(secret, []byte("s3cr3t/Key+value"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := validS3Repo()
	r.Binary, r.S3SecretFile = bin, secret
	r.S3Region, r.S3BucketLookup, r.CACert = "fsn1", "path", "/etc/hostashi-agent/backup/s3-ca.pem"
	r.CacheDir = dir

	if err := r.Unlock(context.Background()); err != nil {
		t.Fatal(err)
	}

	args, _ := os.ReadFile(out + ".args")
	got := strings.Split(strings.TrimSpace(string(args)), "\n")

	for _, want := range [][]string{{"-o", "s3.region=fsn1"}, {"-o", "s3.bucket-lookup=path"}, {"--cacert", "/etc/hostashi-agent/backup/s3-ca.pem"}} {
		if i := slices.Index(got, want[1]); i < 1 || got[i-1] != want[0] {
			t.Errorf("args %q lack %q", got, want)
		}
	}

	if strings.Contains(string(args), "sftp.args") || strings.Contains(string(args), "s3cr3t") || slices.Contains(got, "--insecure-tls") {
		t.Errorf("args %q", got)
	}

	env, _ := os.ReadFile(out + ".env")
	for _, want := range []string{"AWS_ACCESS_KEY_ID=AKIAEXAMPLE01\n", "AWS_SECRET_ACCESS_KEY=s3cr3t/Key+value\n", "RESTIC_REPOSITORY=s3:https://fsn1.your-objectstorage.com/maki-backups/web3\n"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("env lacks %q:\n%s", want, env)
		}
	}

	for _, banned := range []string{"AWS_PROFILE", "AWS_SHARED_CREDENTIALS_FILE", "AWS_SESSION_TOKEN"} {
		if strings.Contains(string(env), banned) {
			t.Errorf("env has %s", banned)
		}
	}

	// A secret file with a newline inside or spaces is refused before restic runs.
	for _, bad := range []string{"", "a b", "a\nAWS_X=1", strings.Repeat("a", 257)} {
		_ = os.WriteFile(secret, []byte(bad), 0o600)
		_ = os.Remove(out + ".args")

		if err := r.Unlock(context.Background()); !errors.Is(err, ErrInvalid) {
			t.Errorf("secret %q: got %v", bad, err)
		}

		if _, err := os.Stat(out + ".args"); err == nil {
			t.Errorf("secret %q: restic ran", bad)
		}
	}
}
