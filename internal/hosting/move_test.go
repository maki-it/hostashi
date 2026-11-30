// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// fakeMoves plays the agent's steps of a move. A pass reports state on
// its first status call; the agent's registry is pools.
type fakeMoves struct {
	mu    sync.Mutex
	ag    *fakeAgent
	jobs  map[string]agentapi.SiteHomeCopyJob
	pools map[string]string // site -> pool in the agent's registry
	n     int

	state string // what a pass reports
	// The errors a step answers while set. commitLost commits but
	// answers an error, as when the answer is lost.
	copyErr, syncErr, commitErr, revertErr, abortErr, retireErr error
	commitLost                                                  bool

	calls []string
	// webAtSync is the site's web state when the final pass started.
	webAtSync agentapi.WebSite
	since     time.Time
	// moved are the old homes kept below the pools' .hostashi-moved.
	moved     []agentapi.MovedHome
	deleteErr error
}

func newFakeMoves(ag *fakeAgent) *fakeMoves {
	return &fakeMoves{ag: ag, jobs: map[string]agentapi.SiteHomeCopyJob{}, pools: map[string]string{}, state: agentapi.JobDone}
}

func (f *fakeMoves) call(c string) { f.calls = append(f.calls, c) }

func (f *fakeMoves) SiteMoveCopy(_ context.Context, req agentapi.SiteMoveCopyRequest) (agentapi.SiteHomeCopyJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if req.Sync {
		f.call("sync " + req.Pool)
		f.since = req.Since

		f.ag.mu.Lock()
		for _, w := range f.ag.web.Sites {
			if w.User == req.Site {
				f.webAtSync = w
			}
		}
		f.ag.mu.Unlock()

		if f.syncErr != nil {
			return agentapi.SiteHomeCopyJob{}, f.syncErr
		}
	} else {
		f.call("copy " + req.Pool)

		if f.copyErr != nil {
			return agentapi.SiteHomeCopyJob{}, f.copyErr
		}
	}

	f.n++
	j := agentapi.SiteHomeCopyJob{ID: fmt.Sprintf("%016x", f.n), Source: req.Site, Pool: req.Pool, Sync: req.Sync, State: agentapi.JobRunning, Started: time.Unix(1_700_000_000, 42)}
	f.jobs[j.ID] = j

	return j, nil
}

func (f *fakeMoves) SiteHomeCopyStatus(_ context.Context, id string) (agentapi.SiteHomeCopyJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	j, ok := f.jobs[id]
	if !ok {
		return j, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown copy job"}
	}

	j.State = f.state
	if j.State == agentapi.JobFailed {
		j.Error = "the copy failed"
	}

	return j, nil
}

func (f *fakeMoves) SiteMoveCommit(_ context.Context, site, pool string) (agentapi.SiteMoveCommitResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.call("commit " + pool)

	if f.commitErr != nil {
		return agentapi.SiteMoveCommitResponse{}, f.commitErr
	}

	old := f.pools[site]
	f.pools[site] = pool

	if f.commitLost {
		return agentapi.SiteMoveCommitResponse{}, errDown
	}

	return agentapi.SiteMoveCommitResponse{OldPool: old}, nil
}

func (f *fakeMoves) SiteMoveRevert(_ context.Context, site, pool string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.call("revert " + pool)

	if f.revertErr != nil {
		return f.revertErr
	}

	f.pools[site] = agentapi.DefaultPool

	return nil
}

func (f *fakeMoves) SiteMoveAbort(_ context.Context, _, pool string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.call("abort " + pool)

	return f.abortErr
}

func (f *fakeMoves) SiteMoveRetire(_ context.Context, site, pool string) (agentapi.SiteMoveRetireResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.call("retire " + pool)

	if f.retireErr != nil {
		return agentapi.SiteMoveRetireResponse{}, f.retireErr
	}

	return agentapi.SiteMoveRetireResponse{Name: site + "-20261130T080000Z"}, nil
}

func (f *fakeMoves) PoolList(context.Context) ([]agentapi.PoolInfo, error) {
	return []agentapi.PoolInfo{
		{Name: agentapi.DefaultPool, Path: "/home", Available: true, Quota: "enforced"},
		{Name: "vol2", Path: "/srv/vol2", Available: true, Quota: "enforced"},
		{Name: "plain", Available: true, Quota: "off"},
		{Name: "gone"},
	}, nil
}

func (f *fakeMoves) SiteList(context.Context) ([]agentapi.SiteInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := []agentapi.SiteInfo{}
	for site, pool := range f.pools {
		out = append(out, agentapi.SiteInfo{User: site, Pool: pool})
	}

	return out, nil
}

func (f *fakeMoves) PoolMovedList(context.Context) ([]agentapi.MovedHome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.moved), nil
}

func (f *fakeMoves) PoolMovedDelete(_ context.Context, pool, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.deleteErr != nil {
		return f.deleteErr
	}

	for i, h := range f.moved {
		if h.Pool == pool && h.Name == name {
			f.moved = slices.Delete(f.moved, i, i+1)

			return nil
		}
	}

	return fmt.Errorf("no old home %s", name)
}

func (f *fakeMoves) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.calls...)
}

// moveEnv has the PHP site "shop" with a cron job, cron and moves on.
func moveEnv(t *testing.T) (*Service, *fakeAgent, *fakeMoves, *fakeCron, *[]store.SiteMove) {
	t.Helper()

	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	cron := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(cron)

	if _, err := s.CreateCronJob(ctx, 1, "shop", CronInput{Schedule: "*/5 * * * *", Command: "php cron.php"}); err != nil {
		t.Fatal(err)
	}

	f := newFakeMoves(ag)
	f.pools["shop"] = agentapi.DefaultPool
	s.EnableMoves(f)

	var mails []store.SiteMove

	s.ObserveFailedMoves(func(_ context.Context, _ string, m store.SiteMove) { mails = append(mails, m) })

	return s, ag, f, cron, &mails
}

// pollMoveUntil runs the poller until the move of name ended.
func pollMoveUntil(t *testing.T, s *Service, name string) MoveView {
	t.Helper()

	for range 20 {
		s.pollMoves(t.Context())

		v, err := s.Move(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}

		if !v.Running() {
			return v
		}
	}

	t.Fatal("move did not end")

	return MoveView{}
}

func TestMoveSite(t *testing.T) {
	s, ag, f, cron, mails := moveEnv(t)
	ctx := t.Context()

	shop, err := s.Get(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}

	// A snippet that names the home follows it; /home/shopping does not.
	if _, err := s.st.SetSiteSnippets(ctx, store.SiteSnippets{SiteID: shop.ID, Server: "location /static/ { alias /home/shop/static/; }\n# /home/shopping", Root: "root /home/shop;"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	m, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"})
	if err != nil {
		t.Fatal(err)
	}

	if m.Phase != store.MoveCopying || m.FromPool != agentapi.DefaultPool || m.ToPool != "vol2" || m.StartedBy != 1 {
		t.Fatalf("move %+v", m)
	}

	// The site runs on while the first pass copies, but other work on
	// its files waits.
	if _, err := s.ResetPermissions(ctx, 1, "shop"); !errors.Is(err, ErrMoveRunning) && !errors.Is(err, ErrNoPermissionsReset) {
		t.Fatalf("permission reset during a move: %v", err)
	}

	if err := s.MoveRunning(ctx, m.SiteID); !errors.Is(err, ErrMoveRunning) {
		t.Fatalf("MoveRunning %v", err)
	}

	delete(cron.applied, "shop")

	v := pollMoveUntil(t, s, "shop")
	if v.Phase != store.MoveDone || v.Error != "" || v.OldCopy != "shop-20261130T080000Z" || v.FinishedAt.IsZero() {
		t.Fatalf("done %+v", v)
	}

	want := []string{"copy vol2", "sync vol2", "commit vol2", "retire default"}
	if got := f.callList(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("steps %v, want %v", got, want)
	}

	// The final pass ran on the stopped site: disabled, no PHP, and it
	// copied what changed since the first pass began.
	if w := f.webAtSync; !w.Disabled || w.PHP != "" || w.DisabledPage == nil {
		t.Fatalf("web state during the final pass %+v", w)
	}

	if !f.since.Equal(time.Unix(1_700_000_000, 42)) {
		t.Fatalf("final pass since %v", f.since)
	}

	// Afterwards it runs again, from its new pool, with its cron jobs
	// written again.
	if w, _ := webOf(ag, "shop"); w.Disabled || w.PHP != "8.4" {
		t.Fatalf("web state after the move %+v", w)
	}

	site, err := s.Get(ctx, "shop")
	if err != nil || site.Pool != "vol2" || site.Disabled {
		t.Fatalf("site %+v %v", site, err)
	}

	if _, ok := cron.applied["shop"]; !ok {
		t.Error("cron jobs not written again after the move")
	}

	sn, err := s.st.SiteSnippets(ctx, shop.ID)
	if err != nil || sn.Server != "location /static/ { alias /srv/vol2/shop/static/; }\n# /home/shopping" || sn.Root != "root /srv/vol2/shop;" {
		t.Fatalf("snippets after the move %+v %v", sn, err)
	}

	if len(*mails) != 0 {
		t.Errorf("mails %+v", *mails)
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		t.Fatalf("MoveRunning after the move: %v", err)
	}
}

func TestMoveSiteRefuses(t *testing.T) {
	s, _, _, _, _ := moveEnv(t)
	ctx := t.Context()

	for _, c := range []struct {
		pool string
		want error
	}{
		{agentapi.DefaultPool, ErrMoveSamePool},
		{"nope", ErrInvalid},
		{"gone", ErrInvalid},
		{"../x", ErrInvalid},
	} {
		if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: c.pool}); !errors.Is(err, c.want) {
			t.Errorf("pool %q: %v, want %v", c.pool, err, c.want)
		}
	}

	if _, err := s.MoveSite(ctx, 1, "ghost", MoveInput{Pool: "vol2"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}

	// A disk limit needs a pool that enforces it, or the admin's yes.
	site, err := s.Get(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.st.SetSiteLimits(ctx, site.ID, 0, store.Limits{DiskBytes: 1 << 30, CPUPriority: "normal"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "plain"}); !errors.Is(err, ErrMoveNoQuota) {
		t.Fatalf("no quota: %v", err)
	}

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "plain", AllowNoQuota: true}); err != nil {
		t.Fatal(err)
	}

	// One move per server.
	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.MoveSite(ctx, 1, "blog", MoveInput{Pool: "vol2"}); !errors.Is(err, ErrMoveRunning) {
		t.Fatalf("second move: %v", err)
	}

	if err := s.CancelMove(ctx, 1, "blog"); !errors.Is(err, ErrNoMoveRunning) {
		t.Fatalf("cancel without a move: %v", err)
	}

	s.EnableMoves(nil)
	s.moves = nil

	if _, err := s.MoveSite(ctx, 1, "blog", MoveInput{Pool: "vol2"}); !errors.Is(err, ErrNoMove) {
		t.Fatalf("without an agent: %v", err)
	}
}

func TestMoveSiteFinalPassFails(t *testing.T) {
	s, ag, f, _, mails := moveEnv(t)
	ctx := t.Context()

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}

	// The first pass works, the final one fails.
	s.pollMoves(ctx)
	s.pollMoves(ctx)

	f.mu.Lock()
	f.state = agentapi.JobFailed
	f.mu.Unlock()

	v := pollMoveUntil(t, s, "shop")
	if v.Phase != store.MoveFailed || v.Error != "final pass: the copy failed" {
		t.Fatalf("failed %+v", v)
	}

	if got := f.callList(); fmt.Sprint(got) != fmt.Sprint([]string{"copy vol2", "sync vol2", "abort vol2"}) {
		t.Fatalf("steps %v", got)
	}

	// The site runs on from its old pool.
	if w, _ := webOf(ag, "shop"); w.Disabled || w.PHP != "8.4" {
		t.Fatalf("web state %+v", w)
	}

	if site, _ := s.Get(ctx, "shop"); site.Pool != agentapi.DefaultPool {
		t.Fatalf("pool %q", site.Pool)
	}

	if len(*mails) != 1 || (*mails)[0].Phase != store.MoveFailed {
		t.Fatalf("mails %+v", *mails)
	}
}

func TestMoveSiteCancel(t *testing.T) {
	s, _, f, _, mails := moveEnv(t)
	ctx := t.Context()

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}

	f.mu.Lock()
	f.state = agentapi.JobRunning
	f.mu.Unlock()

	s.pollMoves(ctx)

	if err := s.CancelMove(ctx, 1, "shop"); err != nil {
		t.Fatal(err)
	}

	// The running pass ends first; then its copy goes.
	s.pollMoves(ctx)

	if v, _ := s.Move(ctx, "shop"); v.Phase != store.MoveAborting {
		t.Fatalf("while the pass runs %+v", v)
	}

	f.mu.Lock()
	f.state = agentapi.JobDone
	f.mu.Unlock()

	v := pollMoveUntil(t, s, "shop")
	if v.Phase != store.MoveCanceled || v.Error != "" {
		t.Fatalf("canceled %+v", v)
	}

	if got := f.callList(); fmt.Sprint(got) != fmt.Sprint([]string{"copy vol2", "abort vol2"}) {
		t.Fatalf("steps %v", got)
	}

	if len(*mails) != 0 {
		t.Fatalf("a cancel is no failure: %+v", *mails)
	}
}

func TestMoveSiteRevert(t *testing.T) {
	s, ag, f, _, mails := moveEnv(t)
	ctx := t.Context()

	shop, err := s.Get(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.st.SetSiteSnippets(ctx, store.SiteSnippets{SiteID: shop.ID, Root: "root /home/shop;"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}

	// Copy, stop and final pass, then the switch; its answer is lost.
	f.mu.Lock()
	f.commitLost = true
	f.mu.Unlock()

	s.pollMoves(ctx)
	s.pollMoves(ctx)

	// The site cannot start from its new home: the switch is reverted.
	ag.mu.Lock()
	ag.webErr = errDown
	ag.mu.Unlock()

	for range 3 {
		s.pollMoves(ctx)
	}

	v, err := s.Move(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}

	// Reverted, but the site cannot start on its old pool yet either: it
	// waits stopped and is tried again.
	if v.Phase != store.MoveResuming || v.Error == "" {
		t.Fatalf("after failed starts %+v", v)
	}

	if w, _ := webOf(ag, "shop"); !w.Disabled {
		t.Fatalf("web state while resuming %+v", w)
	}

	ag.mu.Lock()
	ag.webErr = nil
	ag.mu.Unlock()

	v = pollMoveUntil(t, s, "shop")
	if v.Phase != store.MoveFailed || v.Error == "" {
		t.Fatalf("reverted %+v", v)
	}

	calls := f.callList()
	if calls[len(calls)-1] != "revert vol2" {
		t.Fatalf("steps %v", calls)
	}

	if site, _ := s.Get(ctx, "shop"); site.Pool != agentapi.DefaultPool {
		t.Fatalf("pool after the revert %q", site.Pool)
	}

	if sn, _ := s.st.SiteSnippets(ctx, shop.ID); sn.Root != "root /home/shop;" {
		t.Fatalf("snippets after the revert %+v", sn)
	}

	if w, _ := webOf(ag, "shop"); w.Disabled || w.PHP != "8.4" {
		t.Fatalf("web state after the revert %+v", w)
	}

	// One email when the revert began, one when the move failed.
	if len(*mails) != 2 || (*mails)[0].Phase != store.MoveReverting || (*mails)[1].Phase != store.MoveFailed {
		t.Fatalf("mails %+v", *mails)
	}
}

func TestMoveSiteFirstPassRefused(t *testing.T) {
	s, _, f, _, _ := moveEnv(t)
	ctx := t.Context()

	f.mu.Lock()
	f.copyErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "not enough free space on the target pool"}
	f.mu.Unlock()

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}

	v := pollMoveUntil(t, s, "shop")
	if v.Phase != store.MoveFailed || v.Error != "not enough free space on the target pool" {
		t.Fatalf("refused %+v", v)
	}

	// A next move may start.
	f.mu.Lock()
	f.copyErr = nil
	f.mu.Unlock()

	if _, err := s.MoveSite(ctx, 1, "shop", MoveInput{Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}
}

func TestMovedHomesSweep(t *testing.T) {
	s, _, f, _, _ := moveEnv(t)
	ctx := t.Context()

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	old := now.Add(-movedKeep - time.Minute)
	fresh := now.Add(-time.Hour)
	f.moved = []agentapi.MovedHome{
		{Pool: "vol2", Name: "shop-20261203T115900Z", Site: "shop", MovedAt: old},
		{Pool: agentapi.DefaultPool, Name: "blog-20261210T110000Z", Site: "blog", MovedAt: fresh},
	}

	list, err := s.MovedHomes(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != 2 || !list[1].ExpiresAt.Equal(fresh.Add(movedKeep)) {
		t.Fatalf("list = %+v", list)
	}

	// A failed delete keeps the entry for the next sweep.
	f.deleteErr = errors.New("busy")

	s.sweepMovedHomes(ctx)

	if len(f.moved) != 2 {
		t.Fatalf("moved after failed sweep = %+v", f.moved)
	}

	f.deleteErr = nil

	s.sweepMovedHomes(ctx)

	if len(f.moved) != 1 || f.moved[0].Site != "blog" {
		t.Fatalf("moved after sweep = %+v", f.moved)
	}

	if err := s.DeleteMovedHome(ctx, 1, agentapi.DefaultPool, "blog-20261210T110000Z"); err != nil {
		t.Fatal(err)
	}

	if len(f.moved) != 0 {
		t.Fatalf("moved after delete = %+v", f.moved)
	}

	if err := s.DeleteMovedHome(ctx, 1, "vol2", "../etc"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad name: err = %v", err)
	}

	got := auditActions(t, s.st)
	if !got["pool.moved.expire"] || !got["pool.moved.delete"] {
		t.Fatalf("audit = %v", got)
	}
}
