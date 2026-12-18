// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/php"
	"github.com/maki-it/hostashi/internal/resticctl"
	"github.com/maki-it/hostashi/internal/sites"
)

// renameat is unix.Renameat; tests make it fail.
var renameat = unix.Renameat

// RestoreOldPrefix starts the name of the directory that holds the live
// entries of a home while a restore in place swaps them.
const RestoreOldPrefix = ".restore-old-"

// safetyRepo is what a safety snapshot needs of the repository.
type safetyRepo interface {
	Backup(ctx context.Context, tags, excludes []string, paths ...string) (resticctl.Summary, error)
	BackupDatabase(ctx context.Context, tags []string, database string) (resticctl.Summary, error)
}

// safetySnapshot saves what a restore in place of part r replaces: the
// site's home for files, the one database for a dump. The snapshot carries
// the usual tags and agentapi.RestoreSafetyTag.
func safetySnapshot(ctx context.Context, repo safetyRepo, site Site, r agentapi.BackupRestorePart) (string, error) {
	var (
		sum resticctl.Summary
		err error
	)

	switch r.Kind {
	case KindFiles:
		it := Item{Kind: KindFiles, Site: site.Name}
		sum, err = repo.Backup(ctx, append(it.Tags(), agentapi.RestoreSafetyTag), []string{site.Home + "/" + php.SessionDirName}, site.Home)
	case KindDB:
		if !slices.Contains(site.Databases, r.Database) {
			return "", ErrReplaceExternal
		}

		it := Item{Kind: KindDB, Site: site.Name, Database: r.Database}
		sum, err = repo.BackupDatabase(ctx, append(it.Tags(), agentapi.RestoreSafetyTag), r.Database)
	default:
		return "", fmt.Errorf("%w: kind %q", ErrInvalid, r.Kind)
	}

	if err != nil {
		return "", err
	}

	if sum.SnapshotID == "" {
		return "", errors.New("restic reported no snapshot")
	}

	return sum.SnapshotID, nil
}

// keptInHome reports whether a restore in place leaves the home's entry
// name alone.
func keptInHome(name string) bool {
	return slices.Contains(agentapi.RestoreKeptDirs, name) ||
		strings.HasPrefix(name, RestoreDirPrefix) || strings.HasPrefix(name, RestoreOldPrefix)
}

// replaceHome swaps the live entries of home for those in the restore
// directory dir, which the extraction filled (ADR-0008 addendum 1). Live
// entries first move into a new root-owned directory .restore-old-<time>,
// which the site user cannot enter, then the restored ones move into the
// home; all renames stay in one file system. If a move fails, every
// moved entry goes back. Kept entries (keptInHome) are never touched,
// neither in the home nor from the snapshot. Of the Git deploy folder the
// live cache and results stay. At the end both directories are removed.
func replaceHome(home string, uid uint32, dir string, log *slog.Logger) error {
	how := &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	}

	hfd, err := unix.Openat2(unix.AT_FDCWD, home, how)
	if err != nil {
		return fmt.Errorf("open home %s: %w", home, err)
	}
	defer unix.Close(hfd)

	var st unix.Stat_t
	if err := unix.Fstat(hfd, &st); err != nil || st.Uid != uid {
		return fmt.Errorf("home %s is not the site user's", home)
	}

	how.Resolve |= unix.RESOLVE_BENEATH

	rfd, err := unix.Openat2(hfd, dir, how)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	defer unix.Close(rfd)

	// The restore directory is still the root-owned one the extraction
	// made; the site user cannot have put anything into it.
	if err := unix.Fstat(rfd, &st); err != nil || st.Uid != owner() {
		return fmt.Errorf("%s is not the restore's own directory", dir)
	}

	old := RestoreOldPrefix + time.Now().UTC().Format("20060102-150405")
	if err := unix.Mkdirat(hfd, old, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", old, err)
	}

	ofd, err := unix.Openat2(hfd, old, how)
	if err != nil {
		return fmt.Errorf("open %s: %w", old, err)
	}
	defer unix.Close(ofd)

	live, err := namesIn(hfd)
	if err != nil {
		return err
	}

	restored, err := namesIn(rfd)
	if err != nil {
		return err
	}

	var movedOut, movedIn []string

	rollback := func(cause error) error {
		for _, n := range movedIn {
			if err := renameat(hfd, n, rfd, n); err != nil {
				log.Error("restore in place: move a restored entry back", "entry", n, "err", err)
			}
		}

		for _, n := range movedOut {
			if err := renameat(ofd, n, hfd, n); err != nil {
				log.Error("restore in place: move a live entry back", "entry", n, "err", err)
			}
		}

		return fmt.Errorf("replace the live files, nothing changed: %w", cause)
	}

	for _, n := range live {
		if keptInHome(n) {
			continue
		}

		if err := renameat(hfd, n, ofd, n); err != nil {
			return rollback(fmt.Errorf("move %q aside: %w", n, err))
		}

		movedOut = append(movedOut, n)
	}

	for _, n := range restored {
		if keptInHome(n) {
			continue
		}

		if err := renameat(rfd, n, hfd, n); err != nil {
			return rollback(fmt.Errorf("move %q in: %w", n, err))
		}

		movedIn = append(movedIn, n)
	}

	keepDeploy(hfd, ofd, log)

	// The swap is done; what is left are the replaced files and the
	// snapshot's kept entries. A failure here only leaves them behind.
	if err := sites.RemoveTree(hfd, old); err != nil {
		log.Error("restore in place: remove the replaced files", "dir", old, "err", err)
	}

	if err := sites.RemoveTree(hfd, dir); err != nil {
		log.Error("restore in place: remove the restore directory", "dir", dir, "err", err)
	}

	return nil
}

// keepDeploy puts the live Git deploy cache and results back into the
// restored deploy folder, replacing the snapshot's copies. A failure only
// costs the next deploy a fresh clone, so it is logged, not returned.
// Every step works on one name below an open directory, never on a path.
func keepDeploy(hfd, ofd int, log *slog.Logger) {
	parent := strings.Split(agentapi.RestoreKeptDeployDirs[0], "/")[0]

	oldDeploy, err := openDirBeneath(ofd, parent)
	if err != nil {
		return // no live deploy folder
	}
	defer unix.Close(oldDeploy)

	newDeploy, err := openDirBeneath(hfd, parent)
	if err != nil {
		// The snapshot has no deploy folder: keep the live one whole.
		if err := unix.Renameat(ofd, parent, hfd, parent); err != nil {
			log.Error("restore in place: keep the deploy folder", "err", err)
		}

		return
	}
	defer unix.Close(newDeploy)

	for _, rel := range agentapi.RestoreKeptDeployDirs {
		_, name, _ := strings.Cut(rel, "/")

		var st unix.Stat_t
		if unix.Fstatat(oldDeploy, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
			continue
		}

		if err := sites.RemoveTree(newDeploy, name); err != nil {
			log.Error("restore in place: remove the snapshot's deploy copy", "dir", rel, "err", err)

			continue
		}

		if err := unix.Renameat(oldDeploy, name, newDeploy, name); err != nil {
			log.Error("restore in place: keep the live deploy copy", "dir", rel, "err", err)
		}
	}
}

func openDirBeneath(dfd int, name string) (int, error) {
	return unix.Openat2(dfd, name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC, Resolve: beneath})
}

// namesIn lists the entries of an open directory.
func namesIn(dfd int) ([]string, error) {
	fd, err := unix.Dup(dfd)
	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(fd), "dir")
	defer f.Close()

	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}

	return f.Readdirnames(-1)
}

// listSafety puts a safety snapshot at the top of the snapshot list, so
// it shows before the next run lists the repository again. A failure only
// delays that; the next run writes the whole list.
func listSafety(cfg RunConfig, site string, r agentapi.BackupRestorePart, id string) {
	list, err := ReadSnapshots(cfg.StatusDir, owner())
	if err == nil {
		e := SnapshotEntry{ID: id, Time: time.Now().UTC(), Kind: r.Kind, Site: site, Database: r.Database, Reason: SafetyReason}
		err = WriteSnapshots(cfg.StatusDir, append([]SnapshotEntry{e}, list...))
	}

	if err != nil {
		cfg.Log.Warn("list the safety snapshot", "snapshot", id, "err", err)
	}
}

// SafetyReason is the reason of a safety snapshot in the snapshot list,
// from agentapi.RestoreSafetyTag.
const SafetyReason = "pre-restore"
