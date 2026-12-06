// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/statefile"
)

// MovingFiles are the files of ConfigDir that move to a new server with an
// instance migration (ADR-0094); the settings come last when they are
// written. Status, snapshot lists and the cache belong to the old machine.
var MovingFiles = []string{
	PasswordFile, SSHKeyFile, KnownHostsFile, S3SecretFile, S3CAFile, ExcludedFile, ForgetFile, SettingsFile,
}

// MaxMovingFile bounds every moving file; the largest is an S3 CA.
const MaxMovingFile = 256 << 10

// ErrConfigured: this server has a backup target of its own, which an
// adopted configuration would replace.
var ErrConfigured = errors.New("backup: this server has a backup target of its own")

// Adopt makes the backup configuration in dir, fetched from the old
// server of an instance migration, this server's: the same target,
// repository password and key, so the old snapshots stay restorable. A
// server with a target of its own keeps it (ErrConfigured). The fetched
// settings are checked like a request; the timer follows.
func (a *Agent) Adopt(ctx context.Context, dir string) (agentapi.BackupInfo, error) {
	if _, err := ReadSettings(dir, owner()); err != nil {
		return agentapi.BackupInfo{}, fmt.Errorf("the old server's backup settings: %w", err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if err := ensureDir(a.configDir()); err != nil {
		return agentapi.BackupInfo{}, err
	}

	own, err := ReadSettings(a.configDir(), owner())
	if err != nil {
		return agentapi.BackupInfo{}, err
	}

	if own.Target != nil {
		return agentapi.BackupInfo{}, ErrConfigured
	}

	for _, name := range MovingFiles {
		b, err := statefile.Read(dir, name, owner(), MaxMovingFile)
		if errors.Is(err, os.ErrNotExist) {
			if err := removeFiles(a.configDir(), name); err != nil {
				return agentapi.BackupInfo{}, err
			}

			continue
		}

		if err != nil {
			return agentapi.BackupInfo{}, fmt.Errorf("the old server's backup file %s: %w", name, err)
		}

		err = statefile.Write(a.configDir(), name, b)
		clear(b)

		if err != nil {
			return agentapi.BackupInfo{}, err
		}
	}

	return a.applyTimer(ctx)
}
