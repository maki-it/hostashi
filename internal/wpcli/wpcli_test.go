// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const phar = "/opt/hostashi/wp-cli/2.12.0/wp-cli.phar"

func job() Job {
	return Job{
		WPInstall: agentapi.WPInstall{
			Locale: "de_DE", URL: "https://blog.example.com", Title: "Mein Blog; $(reboot) `id`", AdminUser: "kim",
			AdminEmail: "kim@example.com", DBName: "blog_wp", DBUser: "blog_wp", DBHost: "localhost", Discourage: true,
		},
		PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Domain: "blog.example.com",
	}
}

var secrets = map[string]string{CredDBPass: "db-secret-123456", CredAdminPass: "admin-secret-1234"}

type call struct {
	bin   string
	args  []string
	env   []string
	stdin string
}

func fakeRunner(calls *[]call, failAt int) *Runner {
	return &Runner{Euid: 1001, Phar: phar, Secrets: secrets, start: func(_ context.Context, bin string, args, env []string, stdin io.Reader, _ io.Writer) error {
		b, _ := io.ReadAll(stdin)
		*calls = append(*calls, call{bin, args, env, string(b)})

		if len(*calls) == failAt {
			return errors.New("exit status 1")
		}

		return nil
	}}
}

func TestRun(t *testing.T) {
	var (
		calls []call
		out   bytes.Buffer
	)

	r := fakeRunner(&calls, 0)
	r.Out = &out

	if err := r.Run(t.Context(), job()); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 9 {
		t.Fatalf("%d calls", len(calls))
	}

	if !strings.Contains(strings.Join(calls[5].args, " "), "config set DISABLE_WP_CRON true --raw --type=constant") {
		t.Fatalf("real cron: %q", calls[5].args)
	}

	for _, c := range calls {
		if c.bin != "/usr/bin/php8.4" || c.args[0] != "-d" || c.args[2] != phar {
			t.Fatalf("call %+v", c)
		}

		// Passwords never reach argv or the environment.
		for _, s := range secrets {
			if strings.Contains(strings.Join(c.args, " ")+strings.Join(c.env, " "), s) {
				t.Fatalf("secret in %+v", c)
			}
		}
	}

	if calls[2].stdin != secrets[CredDBPass]+"\n" || calls[6].stdin != secrets[CredAdminPass]+"\n" || calls[0].stdin != "" {
		t.Fatalf("stdin: %q %q %q", calls[2].stdin, calls[6].stdin, calls[0].stdin)
	}

	// The title is one argument, untouched.
	if !strings.Contains(strings.Join(calls[6].args, "\x00"), "\x00--title=Mein Blog; $(reboot) `id`\x00") {
		t.Fatalf("title: %q", calls[6].args)
	}

	if !strings.HasSuffix(out.String(), DoneMarker+" https://blog.example.com\n") || strings.Contains(out.String(), "kim@example.com") {
		t.Fatalf("log: %s", out.String())
	}

	for _, s := range secrets {
		if strings.Contains(out.String(), s) {
			t.Fatal("secret in the log")
		}
	}
}

func TestRunStopsAtFailure(t *testing.T) {
	var calls []call

	err := fakeRunner(&calls, 2).Run(t.Context(), job())
	if err == nil || len(calls) != 2 || !strings.Contains(err.Error(), "verify-checksums") {
		t.Fatalf("%v after %d calls", err, len(calls))
	}
}

func TestRunRefuses(t *testing.T) {
	for name, f := range map[string]func(r *Runner, j *Job){
		"root":           func(r *Runner, _ *Job) { r.Euid = 0 },
		"phar elsewhere": func(r *Runner, _ *Job) { r.Phar = "/home/blog/wp-cli.phar" },
		"phar escape":    func(r *Runner, _ *Job) { r.Phar = "/opt/hostashi/wp-cli/../../../home/blog/wp-cli.phar" },
		"short password": func(r *Runner, _ *Job) {
			r.Secrets = map[string]string{CredDBPass: "x", CredAdminPass: "admin-secret-1234"}
		},
		"newline password": func(r *Runner, _ *Job) {
			r.Secrets = map[string]string{CredDBPass: "db-secret-123456\nx", CredAdminPass: "admin-secret-1234"}
		},
		"php":           func(_ *Runner, j *Job) { j.PHP = "8.4 -r x" },
		"path outside":  func(_ *Runner, j *Job) { j.Path = "/etc" },
		"path relative": func(_ *Runner, j *Job) { j.Path = "htdocs" },
		"locale":        func(_ *Runner, j *Job) { j.Locale = "xx_XX" },
		"url host":      func(_ *Runner, j *Job) { j.URL = "https://evil.example.com" },
		"url path":      func(_ *Runner, j *Job) { j.URL = "https://blog.example.com/x" },
		"url scheme":    func(_ *Runner, j *Job) { j.URL = "ftp://blog.example.com" },
		"title dash":    func(_ *Runner, j *Job) { j.Title = "--exec=x" },
		"title control": func(_ *Runner, j *Job) { j.Title = "a\nb" },
		"title long":    func(_ *Runner, j *Job) { j.Title = strings.Repeat("ä", agentapi.MaxWPTitle+1) },
		"user":          func(_ *Runner, j *Job) { j.AdminUser = "kim --role" },
		"user dash":     func(_ *Runner, j *Job) { j.AdminUser = "-kim" },
		"user admin":    func(_ *Runner, j *Job) { j.AdminUser = "Admin" },
		"email":         func(_ *Runner, j *Job) { j.AdminEmail = "Kim <kim@example.com>" },
		"email dash":    func(_ *Runner, j *Job) { j.AdminEmail = "-x@example.com" },
		"db name":       func(_ *Runner, j *Job) { j.DBName = "blog;drop" },
		"db host":       func(_ *Runner, j *Job) { j.DBHost = "db.example.com" },
	} {
		t.Run(name, func(t *testing.T) {
			var calls []call

			r, j := fakeRunner(&calls, 0), job()
			f(r, &j)

			if err := r.Run(t.Context(), j); err == nil || len(calls) != 0 {
				t.Fatalf("ran %d calls, err %v", len(calls), err)
			}
		})
	}
}

func TestMainCommand(t *testing.T) {
	if err := Main(t.Context(), []string{phar}, 0, io.Discard); !errors.Is(err, ErrRoot) {
		t.Fatalf("root: %v", err)
	}

	t.Setenv("CREDENTIALS_DIRECTORY", "")

	if err := Main(t.Context(), []string{phar}, 1001, io.Discard); err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Fatalf("no credentials: %v", err)
	}

	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	if err := os.WriteFile(filepath.Join(dir, CredJob), []byte(`{"locale":"en_US","evil":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Main(t.Context(), []string{phar}, 1001, io.Discard); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown field: %v", err)
	}

	b, _ := json.Marshal(job())
	if err := os.WriteFile(filepath.Join(dir, CredJob), b, 0o600); err != nil {
		t.Fatal(err)
	}

	// Missing passwords stop it before anything runs.
	if err := Main(t.Context(), []string{phar}, 1001, io.Discard); err == nil || !strings.Contains(err.Error(), CredDBPass) {
		t.Fatalf("no password: %v", err)
	}

	if err := Main(t.Context(), nil, 1001, io.Discard); err == nil {
		t.Fatal("no phar accepted")
	}
}

// The download is the zip of the locale, never a tar.gz: WP-CLI's
// PharData cuts long paths of a tarball (WordPress 7, php-ai-client).
func TestDownloadIsZipPerLocale(t *testing.T) {
	for _, l := range agentapi.WPLocales {
		u := DownloadURL[l]
		if !strings.HasPrefix(u, "https://") || !strings.HasSuffix(u, ".zip") {
			t.Fatalf("%s: download %q", l, u)
		}

		j := job()
		j.Locale = l

		dl := Steps(j)[0].Args
		if len(dl) != 4 || dl[0] != "core" || dl[1] != "download" || dl[2] != u || dl[3] != "--path="+j.Path {
			t.Fatalf("%s: download step %q", l, dl)
		}

		vc := Steps(j)[1].Args
		if vc[1] != "verify-checksums" || vc[len(vc)-1] != "--locale="+l {
			t.Fatalf("%s: checksums step %q", l, vc)
		}
	}
}

// WP-CLI may echo what it read after a prompt: the log masks every
// password, also when one arrives in two writes.
func TestRunMasksPasswordsInOutput(t *testing.T) {
	var out bytes.Buffer

	r := &Runner{
		Euid: 1001, Phar: phar, Secrets: secrets, Out: &out,
		start: func(_ context.Context, _ string, _, _ []string, stdin io.Reader, w io.Writer) error {
			b, _ := io.ReadAll(stdin)
			if len(b) == 0 {
				return nil
			}

			s := strings.TrimSuffix(string(b), "\n")
			_, _ = io.WriteString(w, "1/1 [--admin_password=<pw>]: "+s[:5])
			_, _ = io.WriteString(w, s[5:]+"\nSuccess.\nno newline "+s)

			return nil
		},
	}

	if err := r.Run(t.Context(), job()); err != nil {
		t.Fatal(err)
	}

	for name, s := range secrets {
		if strings.Contains(out.String(), s) {
			t.Fatalf("%s in the log:\n%s", name, out.String())
		}
	}

	if !strings.Contains(out.String(), "[--admin_password=<pw>]: …\nSuccess.\nno newline …") {
		t.Fatalf("log:\n%s", out.String())
	}
}

func TestRunClearsForReinstall(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "htdocs")

	for _, d := range []string{"wp-admin/css", "wp-content/uploads"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for _, f := range []string{"wp-config.php", ".htaccess", "wp-admin/css/a.css"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// A link to a file outside goes; its target stays.
	outside := filepath.Join(home, "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(home, filepath.Join(root, "wp-content", "dir-link")); err != nil {
		t.Fatal(err)
	}

	var (
		calls []call
		out   bytes.Buffer
	)

	j := job()
	j.Home, j.Path, j.Clear = home, root, true

	r := fakeRunner(&calls, 0)
	r.Out = &out

	if err := r.Run(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("left %v %v", entries, err)
	}

	if b, err := os.ReadFile(outside); err != nil || string(b) != "keep" {
		t.Fatalf("link target: %q %v", b, err)
	}

	if !strings.HasPrefix(out.String(), "$ empty "+root+"\n") || len(calls) != 9 {
		t.Fatalf("log %q, %d calls", out.String(), len(calls))
	}

	// A missing document root is fine; a plain install never empties.
	j.Path = filepath.Join(home, "missing")
	if err := fakeRunner(&calls, 0).Run(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "index.php"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	j.Path, j.Clear = root, false
	if err := fakeRunner(&calls, 0).Run(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, "index.php")); err != nil {
		t.Fatalf("install without Clear removed files: %v", err)
	}
}

func TestRunTaskCronSwitch(t *testing.T) {
	var calls []call

	j := TaskJob{Kind: TaskCronOn, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog"}

	if err := taskRunner(&calls, []string{"Success.\n", "7.1.4\n", "[]", plugins, themes}, 0).RunTask(t.Context(), j); err != nil || len(calls) != 5 ||
		!strings.Contains(strings.Join(calls[0].args, " "), "config set DISABLE_WP_CRON true --raw --type=constant --path=/home/blog/htdocs --skip-plugins") {
		t.Fatalf("on: %v %d", err, len(calls))
	}

	// Off with the constant there: has, delete, then the overview.
	calls = nil
	j.Kind = TaskCronOff

	if err := taskRunner(&calls, []string{"", "Success.\n", "7.1.4\n", "[]", plugins, themes}, 0).RunTask(t.Context(), j); err != nil || len(calls) != 6 ||
		!strings.Contains(strings.Join(calls[1].args, " "), "config delete DISABLE_WP_CRON --type=constant") {
		t.Fatalf("off: %v %d", err, len(calls))
	}

	// Off without it: nothing to delete.
	calls = nil

	if err := taskRunner(&calls, []string{"", "7.1.4\n", "[]", plugins, themes}, 1).RunTask(t.Context(), j); err != nil || len(calls) != 5 ||
		strings.Contains(strings.Join(calls[1].args, " "), "delete") {
		t.Fatalf("off, not set: %v %d", err, len(calls))
	}

	if (TaskJob{Kind: TaskCronOn, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Enable: true}).Validate() == nil {
		t.Fatal("cron switch with more accepted")
	}
}
