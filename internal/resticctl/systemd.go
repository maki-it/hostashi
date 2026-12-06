// SPDX-License-Identifier: AGPL-3.0-or-later

package resticctl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Systemctl is systemd's control tool.
const Systemctl = "/usr/bin/systemctl"

// The backup units (packaging/systemd). Their names are fixed; nothing in
// the argument lists below is variable.
const (
	RunUnit   = "hostashi-backup.service"
	TimerUnit = "hostashi-backup.timer"
	// TestUnit runs one connection test of the backup target (ADR-0081).
	TestUnit = "hostashi-backup-test.service"
	// RestoreUnit is the template of one restore; the instance is the
	// restore's id.
	RestoreUnit = "hostashi-restore@"
	// SiteRunUnit is the template of one backup of a site on demand
	// (ADR-0008 addendum 1); the instance is the job's id.
	SiteRunUnit = "hostashi-backup-site@"
	// ImportUnit is the template of one CloudPanel import (ADR-0026); the
	// instance is the import's id. It sits here because this package
	// already starts the restore job the same way.
	ImportUnit = "hostashi-import@"
	// ScanUnit is the template of one scan of the old CloudPanel server
	// over SFTP (ADR-0026 Addendum 1); the instance is the scan's id.
	ScanUnit = "hostashi-cpscan@"
	// DBJobUnit is the template of one import or export of a database on
	// an external server (ADR-0041 addendum 1); the instance is the job's
	// id.
	DBJobUnit = "hostashi-dbjob@"
	// InstanceImportUnit fetches another instance's panel state (ADR-0094).
	// One run at a time, so it is not a template.
	InstanceImportUnit = "hostashi-instance-import.service"
	// InstanceFilesUnit is the template of one copy of a site's home from
	// the old server of an instance migration (ADR-0094); the instance is
	// the copy's id.
	InstanceFilesUnit = "hostashi-instance-files@"
	// DBToolUnit is the web database tool's pool (ADR-0038).
	DBToolUnit = "hostashi-adminer.service"
)

// restoreIDRe is the only variable part of any argument list here.
var restoreIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// ValidRestoreID reports whether id can name a restore unit.
func ValidRestoreID(id string) bool { return restoreIDRe.MatchString(id) }

// Units starts the backup run and switches its timer. It belongs to this
// package's exception because it only ever starts systemctl with fixed
// argument lists; the one variable part, a restore or import id, is 16 hex
// digits.
type Units struct{}

// StartRestore starts restore id in its own unit and returns at once.
func (Units) StartRestore(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: restore id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", RestoreUnit+id+".service")
}

// StartSiteRun starts the backup of a site on demand, job id, in its own
// unit and returns at once. The id has the same form as a restore id.
func (Units) StartSiteRun(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: job id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", SiteRunUnit+id+".service")
}

// StartImport starts CloudPanel import id in its own unit and returns at
// once. The id has the same form as a restore id.
func (Units) StartImport(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: import id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", ImportUnit+id+".service")
}

// StartScan starts CloudPanel scan id in its own unit and returns at
// once. The id has the same form as a restore id.
func (Units) StartScan(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: scan id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", ScanUnit+id+".service")
}

// StartDBJob starts remote database job id in its own unit and returns at
// once. The id has the same form as a restore id.
func (Units) StartDBJob(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: job id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", DBJobUnit+id+".service")
}

// StartInstanceFiles starts copy id of a site's home from the old server
// of an instance migration and returns at once.
func (Units) StartInstanceFiles(ctx context.Context, id string) error {
	if !restoreIDRe.MatchString(id) {
		return fmt.Errorf("%w: copy id", ErrInvalid)
	}

	return systemctl(ctx, "start", "--no-block", InstanceFilesUnit+id+".service")
}

// InstanceFilesUnits starts the copies of an instance migration where
// cpimport starts an import (cpimport.Units).
type InstanceFilesUnits struct{ Units }

// StartImport implements cpimport.Units.
func (u InstanceFilesUnits) StartImport(ctx context.Context, id string) error {
	return u.StartInstanceFiles(ctx, id)
}

// StartInstanceImport starts the import of another instance's panel state
// and returns at once; systemd ignores the request while a run is active.
func (Units) StartInstanceImport(ctx context.Context) error {
	return systemctl(ctx, "start", "--no-block", InstanceImportUnit)
}

// RestartDBTool restarts the web database tool's pool, so it takes a new
// drop-in for the external database servers (ADR-0041 addendum 1).
func (Units) RestartDBTool(ctx context.Context) error {
	return systemctl(ctx, "restart", DBToolUnit)
}

// StartRun starts a run now and returns at once; systemd ignores the
// request while a run is active.
func (Units) StartRun(ctx context.Context) error {
	return systemctl(ctx, "start", "--no-block", RunUnit)
}

// StartTest starts a connection test and returns at once; systemd
// ignores the request while a test is active.
func (Units) StartTest(ctx context.Context) error {
	return systemctl(ctx, "start", "--no-block", TestUnit)
}

// Reload makes systemd read the timer's drop-in again.
func (Units) Reload(ctx context.Context) error {
	return systemctl(ctx, "daemon-reload")
}

// EnableTimer turns the daily timer on, now and at boot.
func (Units) EnableTimer(ctx context.Context) error {
	return systemctl(ctx, "enable", "--now", TimerUnit)
}

// DisableTimer turns the daily timer off, now and at boot.
func (Units) DisableTimer(ctx context.Context) error {
	return systemctl(ctx, "disable", "--now", TimerUnit)
}

func systemctl(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var out bytes.Buffer

	cmd := exec.CommandContext(ctx, Systemctl, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	cmd.Dir = "/"
	cmd.Stdout = &limitedWriter{buf: &out, max: 4096}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("resticctl: systemctl %s exited %d: %s", args[0], ee.ExitCode(), strings.TrimSpace(out.String()))
		}

		return fmt.Errorf("resticctl: systemctl: %w", err)
	}

	return nil
}
