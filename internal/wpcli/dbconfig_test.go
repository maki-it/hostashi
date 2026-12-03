// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const dbPW = "db-secret-1234567"

func dbConfigJob(t *testing.T) DBConfigJob {
	t.Helper()

	home := t.TempDir()
	must(t, os.Mkdir(filepath.Join(home, "htdocs"), 0o750))
	must(t, os.WriteFile(filepath.Join(home, "htdocs", "wp-config.php"), []byte("<?php define('DB_NAME', 'old');"), 0o640))

	return DBConfigJob{PHP: "8.4", Path: filepath.Join(home, "htdocs"), Home: home, Database: "blog_wp", User: "blog_wp", Backup: "wp-config-20261203T121500Z.php"}
}

func TestRunDBConfig(t *testing.T) {
	var (
		calls []call
		out   bytes.Buffer
	)

	j := dbConfigJob(t)
	r := &Runner{Euid: 1001, Phar: phar, Out: &out, start: func(_ context.Context, bin string, args, env []string, stdin io.Reader, w io.Writer) error {
		b, _ := io.ReadAll(stdin)
		calls = append(calls, call{bin, args, env, string(b)})

		if slices.Contains(args, "eval") {
			_, _ = io.WriteString(w, "Success: Updated the constant 'DB_PASSWORD' with value '"+string(b)+"'.\n")
		}

		return nil
	}}

	must(t, r.RunDBConfig(t.Context(), j, dbPW))

	var cmds []string

	for _, c := range calls {
		cmd := strings.Join(c.args[3:], " ")
		cmds = append(cmds, cmd)

		if strings.Contains(cmd, "secret") {
			t.Errorf("a password in argv: %s", cmd)
		}
	}

	p := "--path=" + j.Path
	want := []string{
		"config set DB_NAME blog_wp --type=constant " + p,
		"config set DB_USER blog_wp --type=constant " + p,
		"config set DB_HOST localhost --type=constant " + p,
	}

	if !slices.Equal(cmds[:3], want) || len(calls) != 4 || calls[3].stdin != dbPW+"\n" || !slices.Contains(calls[3].args, "--skip-wordpress") {
		t.Fatalf("calls:\n%s\n%+v", strings.Join(cmds, "\n"), calls[3])
	}

	b, err := os.ReadFile(filepath.Join(j.Home, ".hostashi", "import", j.Backup))
	must(t, err)

	if string(b) != "<?php define('DB_NAME', 'old');" {
		t.Fatalf("backup %q", b)
	}

	if fi, _ := os.Stat(filepath.Join(j.Home, ".hostashi", "import", j.Backup)); fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", fi.Mode())
	}

	if strings.Contains(out.String(), "secret") || !strings.HasSuffix(out.String(), "wordpress database set: blog_wp as blog_wp on localhost\n") {
		t.Errorf("log:\n%s", out.String())
	}

	// The same backup name again: nothing is overwritten or changed.
	calls = nil
	if err := r.RunDBConfig(t.Context(), j, dbPW); err == nil || len(calls) != 0 {
		t.Fatalf("second run: %v %d calls", err, len(calls))
	}
}

func TestRunDBConfigRefuses(t *testing.T) {
	var started bool

	start := func(context.Context, string, []string, []string, io.Reader, io.Writer) error {
		started = true

		return nil
	}

	if err := (&Runner{Euid: 0, Phar: phar, start: start}).RunDBConfig(t.Context(), dbConfigJob(t), dbPW); !errors.Is(err, ErrRoot) {
		t.Errorf("root: %v", err)
	}

	for name, f := range map[string]func(*DBConfigJob) (string, func(t *testing.T, j DBConfigJob)){
		"short password": func(*DBConfigJob) (string, func(*testing.T, DBConfigJob)) { return "short", nil },
		"path outside":   func(j *DBConfigJob) (string, func(*testing.T, DBConfigJob)) { j.Path = "/srv/other"; return dbPW, nil },
		"bad database":   func(j *DBConfigJob) (string, func(*testing.T, DBConfigJob)) { j.Database = "a;b"; return dbPW, nil },
		"bad backup": func(j *DBConfigJob) (string, func(*testing.T, DBConfigJob)) {
			j.Backup = "../../htdocs/x.php"
			return dbPW, nil
		},
		"no wp-config.php": func(*DBConfigJob) (string, func(*testing.T, DBConfigJob)) {
			return dbPW, func(t *testing.T, j DBConfigJob) { must(t, os.Remove(filepath.Join(j.Path, "wp-config.php"))) }
		},
		"wp-config.php is a link": func(*DBConfigJob) (string, func(*testing.T, DBConfigJob)) {
			return dbPW, func(t *testing.T, j DBConfigJob) {
				p := filepath.Join(j.Path, "wp-config.php")
				must(t, os.Remove(p))
				must(t, os.Symlink("/etc/hostname", p))
			}
		},
		"backup directory is a link": func(*DBConfigJob) (string, func(*testing.T, DBConfigJob)) {
			return dbPW, func(t *testing.T, j DBConfigJob) {
				must(t, os.Symlink(t.TempDir(), filepath.Join(j.Home, ".hostashi")))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			started = false
			j := dbConfigJob(t)
			pw, prep := f(&j)

			if prep != nil {
				prep(t, j)
			}

			if err := (&Runner{Euid: 1001, Phar: phar, start: start}).RunDBConfig(t.Context(), j, pw); err == nil || started {
				t.Errorf("ran: %v", err)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
