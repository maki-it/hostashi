// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// DBConfigDoneMarker starts the last line of a successful database
// configuration.
const DBConfigDoneMarker = "wordpress database set:"

// maxConfigFile bounds the wp-config.php that is copied.
const maxConfigFile = 1 << 20

// DBConfigJob points an existing WordPress at a database of this server
// (a site moved here): it keeps a copy of wp-config.php below the home,
// then sets DB_NAME, DB_USER, DB_HOST and DB_PASSWORD.
type DBConfigJob struct {
	PHP      string `json:"php"`
	Path     string `json:"path"`
	Home     string `json:"home"`
	Database string `json:"database"`
	User     string `json:"user"`
	Backup   string `json:"backup"`
}

// Validate checks the job without the password.
func (j DBConfigJob) Validate() error {
	r := agentapi.WPDBConfigRequest{
		Site: "site", PHP: j.PHP, Database: j.Database, User: j.User, Backup: j.Backup,
		Password: strings.Repeat("x", agentapi.MinWPPassword),
	}
	if err := r.Validate(); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	for _, p := range []string{j.Path, j.Home} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || strings.ContainsAny(p, "\n\x00") {
			return fmt.Errorf("wpcli: invalid path %q", p)
		}
	}

	if !strings.HasPrefix(j.Path+"/", j.Home+"/") || j.Path == j.Home {
		return errors.New("wpcli: the document root is outside the home")
	}

	return nil
}

// DBConfigSteps returns the WP-CLI calls that write the database into
// wp-config.php; pw is the user's password, sent on standard input.
func DBConfigSteps(j DBConfigJob, pw string) []Step {
	p := "--path=" + j.Path

	return []Step{
		{Args: []string{"config", "set", "DB_NAME", j.Database, "--type=constant", p}},
		{Args: []string{"config", "set", "DB_USER", j.User, "--type=constant", p}},
		{Args: []string{"config", "set", "DB_HOST", agentapi.WPDBHost, "--type=constant", p}},
		{Args: []string{"eval", phpUpdateConfig, "--skip-wordpress", p}, Password: pw},
	}
}

// RunDBConfig keeps a copy of the document root's wp-config.php, then
// writes the database into it. Without a wp-config.php there, or with a
// copy of the same name already kept, nothing is changed.
func (r *Runner) RunDBConfig(ctx context.Context, j DBConfigJob, pw string) error {
	if r.Euid == 0 {
		return ErrRoot
	}

	if err := j.Validate(); err != nil {
		return err
	}

	if err := agentapi.ValidateWPPassword(pw); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	if filepath.Clean(r.Phar) != r.Phar || !strings.HasPrefix(r.Phar, PharDir+"/") || filepath.Base(r.Phar) != "wp-cli.phar" {
		return fmt.Errorf("wpcli: the phar %q is not below %s", r.Phar, PharDir)
	}

	out := r.Out
	if out == nil {
		out = io.Discard
	}

	backup := path.Join(agentapi.CloudPanelWPConfigBackupDir, j.Backup)
	if err := backupConfig(j.Home, strings.TrimPrefix(j.Path, j.Home+"/"), backup); err != nil {
		return err
	}

	fmt.Fprintf(out, "Kept the previous wp-config.php as ~/%s\n", backup)

	run := r.stepper(j.PHP, j.Home, out, pw)

	for _, s := range DBConfigSteps(j, pw) {
		if _, err := run(ctx, s); err != nil {
			return err
		}
	}

	fmt.Fprintf(out, "%s %s as %s on %s\n", DBConfigDoneMarker, j.Database, j.User, agentapi.WPDBHost)

	return nil
}

// backupConfig copies <home>/<docRoot>/wp-config.php to <home>/<backup>,
// mode 0600, creating the backup's directories 0700. No link is followed
// and an existing copy is never replaced.
func backupConfig(home, docRoot, backup string) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}
	defer root.Close()

	src := docRoot + "/wp-config.php"

	fi, err := root.Lstat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("wpcli: the document root has no wp-config.php")
	}

	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	if !fi.Mode().IsRegular() {
		return errors.New("wpcli: wp-config.php is not a regular file")
	}

	if fi.Size() > maxConfigFile {
		return errors.New("wpcli: wp-config.php is too large")
	}

	in, err := root.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}
	defer in.Close()

	if err := root.MkdirAll(path.Dir(backup), 0o700); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	dst, err := root.OpenFile(backup, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("wpcli: keep wp-config.php: %w", err)
	}

	if _, err := io.Copy(dst, io.LimitReader(in, maxConfigFile)); err != nil {
		_ = dst.Close()
		_ = root.Remove(backup)

		return fmt.Errorf("wpcli: keep wp-config.php: %w", err)
	}

	if err := dst.Close(); err != nil {
		_ = root.Remove(backup)

		return fmt.Errorf("wpcli: keep wp-config.php: %w", err)
	}

	return nil
}
