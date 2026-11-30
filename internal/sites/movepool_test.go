// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// moveEnv has the site "blog" on the default pool and the empty pool
// "vol1" next to it.
func moveEnv(t *testing.T) (e *env, vol1 string) {
	t.Helper()

	e, dir := poolEnv(t)

	p, err := e.mgr.AddPool("vol1", dir)
	must(t, err)

	// The tests cannot mount; see TestCreateSiteOnAddedPool.
	p.RequireMount = false
	e.reg.pools["vol1"] = p

	_, err = e.mgr.Create(context.Background(), "blog", "")
	must(t, err)

	write(t, filepath.Join(e.pool, "blog/htdocs/index.html"), "hello", 0o644)

	return e, dir
}

func TestMovePool(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	tg, err := e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)

	defer unix.Close(tg.FD)

	if tg.Home != vol1+"/blog" || tg.Pool != "vol1" {
		t.Fatalf("target %+v", tg)
	}

	wantMode(t, filepath.Join(vol1, MoveDir), 0o700)
	wantMode(t, filepath.Join(vol1, MoveDir, "blog"), HomeMode)

	_, err = e.mgr.copyForMove(context.Background(), "blog", tg.FD, tg.Home)
	must(t, err)

	// Until the commit the site lives on its old pool.
	if home, _ := e.mgr.Home("blog"); home != e.pool+"/blog" {
		t.Fatalf("home before commit %q", home)
	}

	old, err := e.mgr.CommitMove(context.Background(), "blog", "vol1")
	must(t, err)

	if old != "default" {
		t.Errorf("old pool %q", old)
	}

	if home, _ := e.mgr.Home("blog"); home != vol1+"/blog" {
		t.Errorf("home after commit %q", home)
	}

	if got := readFile(t, filepath.Join(vol1, "blog/htdocs/index.html")); got != "hello" {
		t.Errorf("moved index.html = %q", got)
	}

	wantMissing(t, filepath.Join(vol1, MoveDir, "blog"))

	now := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)

	name, err := e.mgr.RetireHome("blog", "default", now)
	must(t, err)

	if name != "blog-20261130T080000Z" {
		t.Errorf("retired as %q", name)
	}

	wantMissing(t, filepath.Join(e.pool, "blog"))
	wantMode(t, filepath.Join(e.pool, MovedDir), 0o700)

	if got := readFile(t, filepath.Join(e.pool, MovedDir, name, "htdocs/index.html")); got != "hello" {
		t.Errorf("old copy index.html = %q", got)
	}

	// Retiring again finds nothing to do.
	if name, err := e.mgr.RetireHome("blog", "default", now); err != nil || name != "" {
		t.Errorf("second retire: %q, %v", name, err)
	}

	// The new pool survives a restart.
	e.open()
	e.reg.pools["vol1"] = Pool{Name: "vol1", Path: vol1, ID: e.mgr.reg.pools["vol1"].ID}

	if s, _ := e.reg.Site("blog"); s.Pool != "vol1" {
		t.Errorf("pool after restart %q", s.Pool)
	}
}

func TestMovePoolRevert(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	tg, err := e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)
	unix.Close(tg.FD)

	_, err = e.mgr.CommitMove(context.Background(), "blog", "vol1")
	must(t, err)

	must(t, e.mgr.RevertMove(context.Background(), "blog", "default"))

	if home, _ := e.mgr.Home("blog"); home != e.pool+"/blog" {
		t.Errorf("home after revert %q", home)
	}

	wantMissing(t, filepath.Join(vol1, "blog"))
	wantMode(t, filepath.Join(vol1, MoveDir, "blog"), HomeMode)

	if got := readFile(t, filepath.Join(e.pool, "blog/htdocs/index.html")); got != "hello" {
		t.Errorf("old home index.html = %q", got)
	}

	// Reverting twice is fine; the copy can be committed again.
	must(t, e.mgr.RevertMove(context.Background(), "blog", "default"))

	_, err = e.mgr.CommitMove(context.Background(), "blog", "vol1")
	must(t, err)
}

func TestMovePoolAbortAndRetry(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	tg, err := e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)
	unix.Close(tg.FD)

	write(t, filepath.Join(vol1, MoveDir, "blog/left-over"), "x", 0o644)
	must(t, os.Chown(filepath.Join(vol1, MoveDir, "blog/left-over"), os.Getuid(), os.Getgid()))

	// A second start removes what the first left.
	tg, err = e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)
	unix.Close(tg.FD)

	wantMissing(t, filepath.Join(vol1, MoveDir, "blog/left-over"))

	must(t, e.mgr.AbortMove("blog", "vol1"))
	wantMissing(t, filepath.Join(vol1, MoveDir, "blog"))
	must(t, e.mgr.AbortMove("blog", "vol1"))

	if home, _ := e.mgr.Home("blog"); home != e.pool+"/blog" {
		t.Errorf("home after abort %q", home)
	}
}

func TestMovePoolRefuses(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	_, err := e.mgr.PrepareMove("blog", "default", 1, 1)
	wantErr(t, err, ErrMoveSamePool)

	_, err = e.mgr.PrepareMove("blog", "nope", 1, 1)
	wantErr(t, err, ErrNotFound)

	_, err = e.mgr.PrepareMove("ghost", "vol1", 1, 1)
	wantErr(t, err, ErrNotFound)

	_, err = e.mgr.PrepareMove("blog", "vol1", math.MaxUint64/2, 1)
	wantErr(t, err, ErrMoveNoSpace)

	_, err = e.mgr.CommitMove(context.Background(), "blog", "vol1")
	if err == nil {
		t.Error("commit without a copy accepted")
	}

	if _, err := e.mgr.RetireHome("blog", "default", time.Now()); err == nil || !strings.Contains(err.Error(), "still lives") {
		t.Errorf("retire of the live home: %v", err)
	}

	// The move folder must be the agent's own.
	must(t, os.Chmod(filepath.Join(vol1, MoveDir), 0o755))

	_, err = e.mgr.PrepareMove("blog", "vol1", 1, 1)
	wantErr(t, err, ErrHomeUnsafe)

	if s, _ := e.reg.Site("blog"); s.Pool != "default" {
		t.Errorf("pool after refused moves %q", s.Pool)
	}
}

func TestFits(t *testing.T) {
	t.Parallel()

	fd, err := unix.Open(t.TempDir(), dirFlags, 0)
	must(t, err)

	defer unix.Close(fd)

	must(t, fits(fd, 0, 0))
	wantErr(t, fits(fd, math.MaxUint64/2, 0), ErrMoveNoSpace)
}

func TestMoveCopyJobs(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)
	ctx := context.Background()

	// A sync needs the copy of a first pass.
	_, err := e.mgr.StartMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol1", Sync: true, Since: time.Now()}, 0, 0, nil)
	wantErr(t, err, ErrMoveNoCopy)

	_, err = e.mgr.StartMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol1", Sync: true}, 0, 0, nil)
	if err == nil {
		t.Error("sync without since accepted")
	}

	var stage string

	j, err := e.mgr.StartMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol1"}, 1, 1, func(s string, _ uint32) error {
		stage = s

		return nil
	})
	must(t, err)

	if stage != vol1+"/"+MoveDir+"/blog" {
		t.Errorf("prepared with %q", stage)
	}

	e.mgr.waitCopy(j.ID)

	j, err = e.mgr.CopyJob(j.ID)
	must(t, err)

	if j.State != agentapi.JobDone || j.Source != "blog" || j.Pool != "vol1" || j.Files == 0 {
		t.Fatalf("first pass %+v", j)
	}

	write(t, filepath.Join(e.pool, "blog/htdocs/new.html"), "new", 0o644)

	s, err := e.mgr.StartMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol1", Sync: true, Since: j.Started}, 0, 0, nil)
	must(t, err)
	e.mgr.waitCopy(s.ID)

	if s, _ = e.mgr.CopyJob(s.ID); s.State != agentapi.JobDone || !s.Sync {
		t.Fatalf("final pass %+v", s)
	}

	if e.mgr.MoveBusy("blog") {
		t.Error("busy after both passes")
	}

	_, err = e.mgr.CommitMove(ctx, "blog", "vol1")
	must(t, err)

	if got := readFile(t, filepath.Join(vol1, "blog/htdocs/new.html")); got != "new" {
		t.Errorf("new.html = %q", got)
	}

	if got := e.acc.home("blog"); got != vol1+"/blog" {
		t.Errorf("account home %q", got)
	}

	must(t, e.mgr.RevertMove(ctx, "blog", "default"))

	if got := e.acc.home("blog"); got != e.pool+"/blog" {
		t.Errorf("account home after revert %q", got)
	}
}

func TestMovePreparedFailureRemovesCopy(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	_, err := e.mgr.StartMoveCopy(context.Background(), agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol1"}, 1, 1, func(string, uint32) error {
		return errors.New("quota refused")
	})
	if err == nil || !strings.Contains(err.Error(), "quota refused") {
		t.Fatalf("err %v", err)
	}

	wantMissing(t, filepath.Join(vol1, MoveDir, "blog"))

	if e.mgr.MoveBusy("blog") {
		t.Error("busy after a refused start")
	}
}

func TestCommitMoveSetHomeFails(t *testing.T) {
	t.Parallel()

	e, vol1 := moveEnv(t)

	tg, err := e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)
	unix.Close(tg.FD)

	e.acc.homeErr = errors.New("passwd locked")

	if _, err := e.mgr.CommitMove(context.Background(), "blog", "vol1"); err == nil {
		t.Fatal("commit despite a failed usermod")
	}

	if s, _ := e.reg.Site("blog"); s.Pool != "default" {
		t.Errorf("pool %q after a failed commit", s.Pool)
	}

	wantMissing(t, filepath.Join(vol1, "blog"))
	wantMode(t, filepath.Join(vol1, MoveDir, "blog"), HomeMode)
}
