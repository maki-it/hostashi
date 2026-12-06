// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/pkg/sftp"

	"github.com/maki-it/hostashi/internal/backup"
)

// The backup configuration moves (ADR-0094): target, repository password,
// SSH key or S3 secret, so the old snapshots stay restorable. The job
// fetches the old agent's files byte for byte, root-only, and they stay
// apart until the migration is closed, so the two servers never write the
// same repository at once.

// RemoteBackupDir is the old agent's backup configuration
// (backup.ConfigDir).
const RemoteBackupDir = backup.ConfigDir

// backupDir holds the fetched files below the agent's record directory.
const backupDir = "backup"

const maxBackupFile = backup.MaxMovingFile

// ErrNoBackup means no fetched backup configuration waits.
var ErrNoBackup = errors.New("instancemig: no backup configuration fetched from the old server")

// fetchBackup copies the old agent's backup configuration into dir
// (replaced, root, 0700). Like fetchCerts it runs as root before the drop
// and parses nothing; the agent checks the settings when it adopts them.
// Without a settings file on the old server nothing is kept, and false is
// returned.
func fetchBackup(ctx context.Context, c *sftp.Client, remote, dir string) (bool, error) {
	if err := os.RemoveAll(dir); err != nil {
		return false, fmt.Errorf("instancemig: %w", err)
	}

	if _, err := c.Lstat(path.Join(remote, backup.SettingsFile)); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err := os.Mkdir(dir, 0o700); err != nil {
		return false, fmt.Errorf("instancemig: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, fmt.Errorf("instancemig: %w", err)
	}
	defer root.Close()

	for _, name := range backup.MovingFiles {
		if err := ctx.Err(); err != nil {
			return false, err
		}

		p := path.Join(remote, name)

		fi, err := c.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return false, fmt.Errorf("the old server's backup configuration: %w", err)
		}

		if !fi.Mode().IsRegular() || fi.Size() > maxBackupFile {
			return false, fmt.Errorf("the old server's backup file %s is not a plain file of at most %d bytes", name, maxBackupFile)
		}

		b, err := readRemote(c, p, maxBackupFile)
		if err != nil {
			return false, err
		}

		err = root.WriteFile(name, b, 0o600)
		clear(b)

		if err != nil {
			return false, fmt.Errorf("instancemig: %w", err)
		}
	}

	return true, nil
}

// AdoptBackup hands the directory with the fetched backup configuration
// to adopt (backup.Agent.Adopt) and removes it once adopt succeeds. It
// answers ErrNoBackup when none waits, and ErrBusy while an import runs.
func (a *ImportAgent) AdoptBackup(adopt func(dir string) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if held(filepath.Join(a.Dir, lockName)) {
		return ErrBusy
	}

	dir := filepath.Join(a.Dir, backupDir)
	if _, err := os.Lstat(filepath.Join(dir, backup.SettingsFile)); errors.Is(err, os.ErrNotExist) {
		return ErrNoBackup
	}

	if err := adopt(dir); err != nil {
		return err
	}

	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("instancemig: remove the fetched backup configuration: %w", err)
	}

	return nil
}
