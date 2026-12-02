// SPDX-License-Identifier: AGPL-3.0-or-later

package mariadbctl

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDefaultsRejectsInjection(t *testing.T) {
	for _, r := range []Run{
		{User: "u1", Password: "pw\n[client]\nuser=root"},
		{User: "u1 # x", Password: "Secret-pass_12345"},
		{User: "u1", Password: "a'b-1234567890"},
		{User: "u1", Password: ""},
		{User: "", Password: "Secret-pass_12345"},
		{User: "u1", Password: "Secret-pass_12345", Socket: "/run/x;y"},
	} {
		if _, err := defaults(r); !errors.Is(err, ErrFailed) {
			t.Errorf("%+v accepted", r)
		}
	}

	got, err := defaults(Run{User: "hostashi_job_0123456789abcdef", Password: "Secret-pass_12345", Socket: "/run/mysqld/mysqld.sock"})
	if err != nil || string(got) != "[client]\nuser=hostashi_job_0123456789abcdef\npassword=Secret-pass_12345\nsocket=/run/mysqld/mysqld.sock\n" {
		t.Fatalf("%q %v", got, err)
	}

	// The old CloudPanel server, through the SSH tunnel: no TLS asked for.
	got, err = defaults(Run{User: "hostashi_import", Password: "Secret-pass_12345", Socket: "/tmp/x/db.sock", Foreign: true})
	if err != nil || string(got) != "[client]\nuser=hostashi_import\npassword=Secret-pass_12345\nsocket=/tmp/x/db.sock\nskip-ssl\n" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRunRefusesRootAndBadNames(t *testing.T) {
	ctx := context.Background()

	if err := Import(ctx, Run{Database: "shop", UID: 0, GID: 0, User: "u1", Password: "Secret-pass_12345"}, strings.NewReader("")); !errors.Is(err, ErrFailed) {
		t.Fatalf("root: %v", err)
	}

	if err := Export(ctx, Run{Database: "--all-databases", UID: 1000, GID: 1000, User: "u1", Password: "Secret-pass_12345"}, nil); !errors.Is(err, ErrFailed) {
		t.Fatalf("option as name: %v", err)
	}

	// A foreign name may carry "-", but never lead with it, and only a
	// dump takes one.
	foreign := Run{Database: "-shop", Foreign: true, UID: 1000, GID: 1000, User: "u1", Password: "Secret-pass_12345"}
	if err := Export(ctx, foreign, nil); !errors.Is(err, ErrFailed) {
		t.Fatalf("foreign option as name: %v", err)
	}

	foreign.Database = "vr-magictouch"
	if err := Import(ctx, foreign, strings.NewReader("")); !errors.Is(err, ErrFailed) {
		t.Fatalf("foreign name on import: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	err := describe(errors.New("exit status 1"), []byte("ERROR 1044 (42000) at line 2: Access denied for user 'x' to database 'secret stuff'\n"))
	if err.Error() != "mariadbctl: failed: server error 1044 at line 2 of the dump" {
		t.Fatalf("%v", err)
	}

	if strings.Contains(describe(errors.New("x"), []byte("garbage with secret")).Error(), "secret") {
		t.Fatal("stderr leaked")
	}

	// mariadb-dump's own lines, as MariaDB 10.11 writes them.
	for stderr, want := range map[string]string{
		`mariadb-dump: Got error: 1045: "Access denied for user 'secret'@'localhost' (using password: YES)" when trying to connect`:  "mariadbctl: failed: server error 1045, the database user or its password is not accepted",
		`mariadb-dump: Got error: 1049: "Unknown database 'secret'" when selecting the database`:                                     "mariadbctl: failed: server error 1049, no database of that name",
		`mariadb-dump: Got error: 2002: "Can't connect to local server through socket '/tmp/secret' (2)" when trying to connect`:     "mariadbctl: failed: server error 2002, cannot connect to the database server",
		"mariadb-dump: Couldn't execute 'show events': Access denied for user 'secret'@'127.0.0.1' to database 'secret' (1044)\n":    "mariadbctl: failed: server error 1044, access denied to the database",
		`mariadb-dump: Got error: 2026: "TLS/SSL error: SSL is required, but the server does not support it" when trying to connect`: "mariadbctl: failed: server error 2026, TLS to the database server failed",
		`mariadb-dump: Got error: 1932: "secret" when using LOCK TABLES`:                                                             "mariadbctl: failed: server error 1932",
	} {
		if got := describe(errors.New("exit status 2"), []byte(stderr)).Error(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", stderr, got, want)
		}
	}
}

func TestDefaultsRemote(t *testing.T) {
	base := Run{User: "hostashi_job_0123456789abcdef", Password: "Secret-pass_12345", Socket: "/run/mysqld/mysqld.sock"}

	for _, tc := range []struct {
		name string
		r    Remote
		want string
	}{
		{
			"verify",
			Remote{Host: "db.example.net", Port: 3306, TLS: "verify"},
			"protocol=tcp\nhost=db.example.net\nport=3306\nssl\nssl-verify-server-cert\nssl-ca=/etc/ssl/certs/ca-certificates.crt\n[mysql]\nconnect-timeout=20\n",
		},
		{
			"verify-ca",
			Remote{Host: "10.0.0.5", Port: 3307, TLS: "verify-ca", CAFile: "/tmp/x/ca.pem"},
			"protocol=tcp\nhost=10.0.0.5\nport=3307\nssl\nssl-verify-server-cert\nssl-ca=/tmp/x/ca.pem\n[mysql]\nconnect-timeout=20\n",
		},
		{"none", Remote{Host: "db1", Port: 3306, TLS: "none"}, "protocol=tcp\nhost=db1\nport=3306\nskip-ssl\n[mysql]\nconnect-timeout=20\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			r.Remote = &tc.r

			got, err := defaults(r)
			if err != nil {
				t.Fatal(err)
			}

			want := "[client]\nuser=" + base.User + "\npassword=" + base.Password + "\n" + tc.want
			if string(got) != want {
				t.Fatalf("got\n%s\nwant\n%s", got, want)
			}
		})
	}

	for _, bad := range []Remote{
		{Host: "", Port: 3306, TLS: "none"},
		{Host: "db1", Port: 0, TLS: "none"},
		{Host: "db1", Port: 3306, TLS: "maybe"},
		{Host: "db1", Port: 3306, TLS: "verify-ca"},
		{Host: "db1\nsocket=/x", Port: 3306, TLS: "none"},
		{Host: "db1", Port: 3306, TLS: "verify-ca", CAFile: "/tmp/a b"},
	} {
		r := base
		r.Remote = &bad

		if _, err := defaults(r); !errors.Is(err, ErrFailed) {
			t.Errorf("%+v: err = %v", bad, err)
		}
	}
}
