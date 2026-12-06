// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func migrationKey(t *testing.T) string {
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

func TestMigrationCodeRoundTrip(t *testing.T) {
	key := migrationKey(t)

	code, err := EncodeMigrationCode(key + " hostashi-migrate")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(code, MigrationCodePrefix) || strings.ContainsAny(code, " \n+/=") {
		t.Fatalf("code %q", code)
	}

	got, err := DecodeMigrationCode("  " + code + "\n")
	if err != nil {
		t.Fatal(err)
	}

	if got != key {
		t.Fatalf("decoded %q, want %q", got, key)
	}
}

func TestDecodeMigrationCodeRefuses(t *testing.T) {
	key := migrationKey(t)
	enc := func(s string) string { return MigrationCodePrefix + base64.RawURLEncoding.EncodeToString([]byte(s)) }

	for name, code := range map[string]string{
		"plain key":     key,
		"other version": "hostashi-migrate:2:" + base64.RawURLEncoding.EncodeToString([]byte(key)),
		"not base64":    MigrationCodePrefix + "!!!",
		"options":       enc(`command="sh" ` + key),
		"rsa":           enc("ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ"),
		"too long":      MigrationCodePrefix + strings.Repeat("A", 4*MaxMigrationKey),
		"empty":         "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeMigrationCode(code); !errors.Is(err, ErrMigrationRejected) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestInstanceMigrationAllowRequestValidate(t *testing.T) {
	key := migrationKey(t)

	if err := (InstanceMigrationAllowRequest{PublicKey: key, From: "203.0.113.7", Days: 30}).Validate(); err != nil {
		t.Fatal(err)
	}

	for name, r := range map[string]InstanceMigrationAllowRequest{
		"link-local": {PublicKey: key, From: "fe80::1"},
		"days":       {PublicKey: key, From: "203.0.113.7", Days: 31},
		"no from":    {PublicKey: key},
	} {
		t.Run(name, func(t *testing.T) {
			if err := r.Validate(); !errors.Is(err, ErrMigrationRejected) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestInstanceSourceSetRequestValidate(t *testing.T) {
	if err := (InstanceSourceSetRequest{Host: "web3.example.com", Port: 22}).Validate(); err != nil {
		t.Fatal(err)
	}

	if err := (InstanceSourceSetRequest{Host: "web3.example.com;rm", Port: 22}).Validate(); err == nil {
		t.Fatal("bad host accepted")
	}
}
