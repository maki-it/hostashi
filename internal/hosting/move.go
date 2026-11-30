// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// Moving a site's home to another storage pool (ADR-0082, addendum 1):
// the panel takes the move one phase further on each poll. A first pass
// copies the live site; then the site is stopped like a disabled one (the
// maintenance page answers, PHP, app, cron and SSH keys are off), the
// final pass copies what changed, the agent switches the home and the
// site runs again from its new pool. Before the switch any error deletes
// the copy and the site runs on as before; after it, the switch is retried
// once and otherwise reverted.

// Errors of moves.
var (
	// ErrNoMove: this panel runs without an agent for moves.
	ErrNoMove = errors.New("hosting: moving sites is not available")
	// ErrMoveRunning: a move of the site runs, or one of another site
	// (one per server).
	ErrMoveRunning = errors.New("hosting: the site is being moved to another storage pool")
	// ErrMoveSamePool: the site is on the target pool already.
	ErrMoveSamePool = errors.New("hosting: the site is on this pool already")
	// ErrMoveNoQuota: the site has a disk limit and the target pool
	// cannot enforce it; the move needs allowNoQuota.
	ErrMoveNoQuota = errors.New("hosting: the target pool enforces no disk quota")
	// ErrMovePast: the move is past its switch and cannot be canceled.
	ErrMovePast = errors.New("hosting: the move is past its switch")
	// ErrNoMoveRunning: the site has no running move.
	ErrNoMoveRunning = errors.New("hosting: the site has no running move")
	// ErrMoveBusyWork: other work on the site's files runs, so a move
	// cannot start.
	ErrMoveBusyWork = errors.New("hosting: a deploy, scan or copy of the site runs")
)

// MoveAgent is the part of the agent a move uses.
type MoveAgent interface {
	SiteMoveCopy(ctx context.Context, req agentapi.SiteMoveCopyRequest) (agentapi.SiteHomeCopyJob, error)
	SiteHomeCopyStatus(ctx context.Context, id string) (agentapi.SiteHomeCopyJob, error)
	SiteMoveCommit(ctx context.Context, site, pool string) (agentapi.SiteMoveCommitResponse, error)
	SiteMoveRevert(ctx context.Context, site, pool string) error
	SiteMoveAbort(ctx context.Context, site, pool string) error
	SiteMoveRetire(ctx context.Context, site, pool string) (agentapi.SiteMoveRetireResponse, error)
	PoolList(ctx context.Context) ([]agentapi.PoolInfo, error)
	// SiteList tells where the agent has a site, after an answer was lost.
	SiteList(ctx context.Context) ([]agentapi.SiteInfo, error)
	// PoolMovedList and PoolMovedDelete list and delete the old homes.
	PoolMovedList(ctx context.Context) ([]agentapi.MovedHome, error)
	PoolMovedDelete(ctx context.Context, pool, name string) error
}

// SiteMoveCopy calls site.move.copy.
func (a RPCAgent) SiteMoveCopy(ctx context.Context, req agentapi.SiteMoveCopyRequest) (agentapi.SiteHomeCopyJob, error) {
	return agentapi.SiteMoveCopy.Call(ctx, a.C, req)
}

// SiteMoveCommit calls site.move.commit.
func (a RPCAgent) SiteMoveCommit(ctx context.Context, site, pool string) (agentapi.SiteMoveCommitResponse, error) {
	return agentapi.SiteMoveCommit.Call(ctx, a.C, agentapi.SiteMoveRequest{Site: site, Pool: pool})
}

// SiteMoveRevert calls site.move.revert.
func (a RPCAgent) SiteMoveRevert(ctx context.Context, site, pool string) error {
	_, err := agentapi.SiteMoveRevert.Call(ctx, a.C, agentapi.SiteMoveRequest{Site: site, Pool: pool})

	return err
}

// SiteMoveAbort calls site.move.abort.
func (a RPCAgent) SiteMoveAbort(ctx context.Context, site, pool string) error {
	_, err := agentapi.SiteMoveAbort.Call(ctx, a.C, agentapi.SiteMoveRequest{Site: site, Pool: pool})

	return err
}

// SiteMoveRetire calls site.move.retire.
func (a RPCAgent) SiteMoveRetire(ctx context.Context, site, pool string) (agentapi.SiteMoveRetireResponse, error) {
	return agentapi.SiteMoveRetire.Call(ctx, a.C, agentapi.SiteMoveRequest{Site: site, Pool: pool})
}

// SiteList calls site.list.
func (a RPCAgent) SiteList(ctx context.Context) ([]agentapi.SiteInfo, error) {
	r, err := agentapi.SiteList.Call(ctx, a.C, agentapi.SiteListRequest{})

	return r.Sites, err
}

// PoolMovedList calls pool.moved.list.
func (a RPCAgent) PoolMovedList(ctx context.Context) ([]agentapi.MovedHome, error) {
	r, err := agentapi.PoolMovedList.Call(ctx, a.C, agentapi.PoolMovedListRequest{})

	return r.Homes, err
}

// PoolMovedDelete calls pool.moved.delete.
func (a RPCAgent) PoolMovedDelete(ctx context.Context, pool, name string) error {
	_, err := agentapi.PoolMovedDelete.Call(ctx, a.C, agentapi.PoolMovedDeleteRequest{Pool: pool, Name: name})

	return err
}

// EnableMoves sets the agent for moves. Without it a move answers
// ErrNoMove.
func (s *Service) EnableMoves(a MoveAgent) {
	s.moves = a

	if s.moveKick == nil {
		s.moveKick = make(chan struct{}, 1)
	}
}

// Tunables of the poller; variables for the tests.
var (
	// movePoll is how often RunMoves takes the running move further.
	movePoll = 3 * time.Second
	// moveSyncLimit cancels a final pass that takes longer (ADR-0082
	// item 4, an estimate): the site is down while it runs.
	moveSyncLimit = 30 * time.Minute
	// movedKeep is how long an old home is kept after a move (ADR-0082
	// item 7, decided by Kim); an admin can delete it earlier.
	movedKeep = 7 * 24 * time.Hour
	// movedSweep is how often RunMoves deletes the old homes past it.
	movedSweep = time.Hour
	// moveTries is how often a step that failed is tried before the move
	// gives up on it: stopping, switching, starting (then revert) and
	// putting the old home aside.
	moveTries = 2
)

// MoveInput is what an admin chooses for a move.
type MoveInput struct {
	Pool string
	// AllowNoQuota moves a site with a disk limit to a pool that cannot
	// enforce it; the limit then no longer applies.
	AllowNoQuota bool
}

// MoveView is the last move of a site with the agent's report on the
// running pass.
type MoveView struct {
	store.SiteMove
	// Pass is the running pass, nil between passes or when the agent does
	// not know it.
	Pass *agentapi.SiteHomeCopyJob
}

// MoveSite starts moving a site's home to another storage pool. It returns
// at once; RunMoves does the work.
func (s *Service) MoveSite(ctx context.Context, actor int64, name string, in MoveInput) (store.SiteMove, error) {
	if s.moves == nil {
		return store.SiteMove{}, ErrNoMove
	}

	if err := (agentapi.SiteMoveRequest{Site: name, Pool: in.Pool}).Validate(); err != nil {
		return store.SiteMove{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.SiteMove{}, err
	}

	switch {
	case site.State != store.SiteActive:
		return store.SiteMove{}, ErrState
	case !site.Account:
		return store.SiteMove{}, fmt.Errorf("%w: a %s site has no files to move", ErrInvalid, site.Type)
	case site.Pool == in.Pool:
		return store.SiteMove{}, ErrMoveSamePool
	}

	if err := s.checkMoveTarget(ctx, site, in); err != nil {
		return store.SiteMove{}, err
	}

	if err := s.checkMoveFree(ctx, site); err != nil {
		return store.SiteMove{}, err
	}

	m := store.SiteMove{SiteID: site.ID, FromPool: site.Pool, ToPool: in.Pool, StartedBy: actor}

	switch err := s.st.StartSiteMove(ctx, m, s.now()); {
	case errors.Is(err, store.ErrMoveBusy):
		return store.SiteMove{}, ErrMoveRunning
	case errors.Is(err, store.ErrMovePool):
		return store.SiteMove{}, ErrState
	case err != nil:
		return store.SiteMove{}, err
	}

	s.audit(ctx, actor, "site.move.start", site.Name, map[string]string{"from": site.Pool, "to": in.Pool})
	s.kickMoves()

	return s.st.SiteMove(ctx, site.ID)
}

// checkMoveTarget checks that the target pool exists and is mounted, and
// that it can enforce the site's disk limit unless the admin allowed that.
func (s *Service) checkMoveTarget(ctx context.Context, site store.Site, in MoveInput) error {
	pools, err := s.moves.PoolList(ctx)
	if err != nil {
		return err
	}

	for _, p := range pools {
		if p.Name != in.Pool {
			continue
		}

		if !p.Available {
			return fmt.Errorf("%w: pool %s is not available", ErrInvalid, p.Name)
		}

		if p.Quota != "enforced" && !in.AllowNoQuota {
			l, ok, err := s.st.SiteLimits(ctx, site.ID)
			if err != nil {
				return err
			}

			if ok && (l.Limits.DiskBytes > 0 || l.Limits.DiskInodes > 0) {
				return ErrMoveNoQuota
			}
		}

		return nil
	}

	return fmt.Errorf("%w: no pool %s", ErrInvalid, in.Pool)
}

// checkMoveFree refuses a move while other work on the site's files runs:
// a copy (clone or refresh), a Git deploy or a malware scan (ADR-0082 item
// 1). Short tasks such as a permission reset are refused while the move
// runs instead (MoveRunning).
func (s *Service) checkMoveFree(ctx context.Context, site store.Site) error {
	if busy, err := s.cloneBusy(ctx, site.ID); err != nil {
		return err
	} else if busy {
		return ErrMoveBusyWork
	}

	deploys, err := s.st.ActiveSiteDeploys(ctx)
	if err != nil {
		return err
	}

	for _, d := range deploys {
		if d.SiteID == site.ID {
			return ErrMoveBusyWork
		}
	}

	scans, err := s.st.ActiveScanRuns(ctx)
	if err != nil {
		return err
	}

	for _, r := range scans {
		if r.SiteID == site.ID {
			return ErrMoveBusyWork
		}
	}

	return nil
}

// CancelMove asks to cancel a site's running move. It takes effect on the
// next poll, before the switch only.
func (s *Service) CancelMove(ctx context.Context, actor int64, name string) error {
	site, err := s.Get(ctx, name)
	if err != nil {
		return err
	}

	switch err := s.st.CancelSiteMove(ctx, site.ID); {
	case errors.Is(err, store.ErrNotFound):
		return ErrNoMoveRunning
	case errors.Is(err, store.ErrMovePast):
		return ErrMovePast
	case err != nil:
		return err
	}

	s.audit(ctx, actor, "site.move.cancel", site.Name, nil)
	s.kickMoves()

	return nil
}

// Move returns the last move of a site.
func (s *Service) Move(ctx context.Context, name string) (MoveView, error) {
	site, err := s.Get(ctx, name)
	if err != nil {
		return MoveView{}, err
	}

	m, err := s.st.SiteMove(ctx, site.ID)
	if err != nil {
		return MoveView{}, err
	}

	v := MoveView{SiteMove: m}

	if s.moves != nil && m.Job != "" && m.Running() {
		if j, err := s.moves.SiteHomeCopyStatus(ctx, m.Job); err == nil {
			v.Pass = &j
		}
	}

	return v, nil
}

// MoveRunning returns ErrMoveRunning while a move of the site runs. Work
// that writes into the site's home or starts its processes asks first.
func (s *Service) MoveRunning(ctx context.Context, siteID int64) error {
	m, err := s.st.SiteMove(ctx, siteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	if m.Running() {
		return ErrMoveRunning
	}

	return nil
}

// moveStopped reports which sites are stopped for a move: they are sent
// to the agent like disabled sites that show their maintenance page.
func (s *Service) moveStopped(ctx context.Context) (map[int64]bool, error) {
	all, err := s.st.SiteMoves(ctx)
	if err != nil {
		return nil, err
	}

	out := map[int64]bool{}

	for _, m := range all {
		if m.Stopped() {
			out[m.SiteID] = true
		}
	}

	return out, nil
}

// stoppedForMove returns site as the agent gets it while a move has it
// stopped: disabled, with its maintenance page as the page it shows.
func stoppedForMove(site store.Site) store.Site {
	if !site.Disabled {
		site.Disabled = true
		site.DisabledPage = site.MaintenancePage
	}

	return site
}

// kickMoves wakes RunMoves.
func (s *Service) kickMoves() {
	select {
	case s.moveKick <- struct{}{}:
	default:
	}
}

// RunMoves takes the running moves further until ctx ends.
func (s *Service) RunMoves(ctx context.Context) {
	if s.moves == nil {
		return
	}

	t := time.NewTicker(movePoll)
	defer t.Stop()

	var swept time.Time

	for {
		s.pollMoves(ctx)

		if now := s.now(); now.Sub(swept) >= movedSweep {
			s.sweepMovedHomes(ctx)

			swept = now
		}

		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.moveKick:
		}
	}
}

func (s *Service) pollMoves(ctx context.Context) {
	all, err := s.st.SiteMoves(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "list moves", "err", err)

		return
	}

	for _, m := range all {
		if ctx.Err() != nil {
			return
		}

		// A step that changed the phase goes on at once; a step that
		// waits for the agent leaves the rest to the next poll.
		for m.Running() && ctx.Err() == nil {
			next, ok := s.stepMove(ctx, m)
			if !ok {
				break
			}

			m = next
		}
	}
}

// stepMove does one step of a move and saves it. ok is false when the
// move waits (a pass runs, the agent is busy or did not answer).
func (s *Service) stepMove(ctx context.Context, m store.SiteMove) (store.SiteMove, bool) {
	site, err := s.st.SiteByID(ctx, m.SiteID)
	if err != nil {
		s.log.ErrorContext(ctx, "read a moved site", "site", m.SiteID, "err", err)

		return m, false
	}

	before := m.Phase

	switch m.Phase {
	case store.MoveCopying:
		s.moveCopy(ctx, site, &m)
	case store.MoveStopping:
		s.moveStop(ctx, site, &m)
	case store.MoveSyncing:
		s.moveSync(ctx, site, &m)
	case store.MoveSwitching:
		s.moveSwitch(ctx, site, &m)
	case store.MoveStarting:
		s.moveStart(ctx, site, &m)
	case store.MoveRetiring:
		s.moveRetire(ctx, site, &m)
	case store.MoveAborting:
		s.moveAbort(ctx, site, &m)
	case store.MoveReverting:
		s.moveRevert(ctx, site, &m)
	case store.MoveResuming:
		s.moveResume(ctx, site, &m)
	default:
		return m, false
	}

	if err := s.st.UpdateSiteMove(ctx, m, s.now()); err != nil {
		s.log.ErrorContext(ctx, "save move progress", "site", site.Name, "err", err)

		return m, false
	}

	if m.Phase == before {
		return m, false
	}

	s.afterMovePhase(ctx, site, m)

	return m, true
}

// afterMovePhase sends what the site's new phase changes: its stop or its
// start, the audit entry and the email of a failed move.
func (s *Service) afterMovePhase(ctx context.Context, site store.Site, m store.SiteMove) {
	switch m.Phase {
	case store.MoveDone:
		s.audit(ctx, m.StartedBy, "site.move.done", site.Name, map[string]string{"from": m.FromPool, "to": m.ToPool, "oldCopy": m.OldCopy})
	case store.MoveFailed, store.MoveCanceled:
		action := "site.move.failed"
		if m.Phase == store.MoveCanceled {
			action = "site.move.canceled"
		}

		s.audit(ctx, m.StartedBy, action, site.Name, map[string]string{"from": m.FromPool, "to": m.ToPool, "error": m.Error})

		if m.Phase == store.MoveFailed && s.onMoveFailed != nil {
			s.onMoveFailed(ctx, site.Name, m)
		}
	case store.MoveReverting:
		// What started from the new home stops again before the revert.
		s.stopAgain(ctx, site)

		if s.onMoveFailed != nil {
			s.onMoveFailed(ctx, site.Name, m)
		}
	}
}

// ObserveFailedMoves sets the function told about a failed move, and
// about a switch that is being reverted (for the admins' email).
func (s *Service) ObserveFailedMoves(fn func(ctx context.Context, site string, m store.SiteMove)) {
	s.onMoveFailed = fn
}

// moveCopy starts the first pass and follows it.
func (s *Service) moveCopy(ctx context.Context, site store.Site, m *store.SiteMove) {
	if m.Cancel {
		s.toAbort(m, "")

		return
	}

	if m.Job == "" {
		j, err := s.moves.SiteMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: site.Name, Pool: m.ToPool})

		switch {
		case refused(err):
			s.toAbort(m, agentMessage(err))
		case err != nil:
			s.log.WarnContext(ctx, "move: start the first pass", "site", site.Name, "err", err)
		default:
			m.Job, m.CopyStarted = j.ID, j.Started
		}

		return
	}

	switch done, msg := s.movePass(ctx, m.Job); {
	case msg != "":
		s.toAbort(m, "first pass: "+msg)
	case done:
		m.Job, m.Phase, m.Tries = "", store.MoveStopping, 0
	}
}

// refused reports an answer of the agent that a retry does not change: a
// missing site or copy, a full or wrong target, a copy of the site that
// runs. Other errors (no answer) are tried again on the next poll.
func refused(err error) bool {
	for _, c := range []string{agentrpc.CodePrecondition, agentrpc.CodeConflict, agentrpc.CodeNotFound, agentrpc.CodeInvalidArgument} {
		if isCode(err, c) {
			return true
		}
	}

	return false
}

// movePass follows a pass: done once it finished, msg when it failed.
func (s *Service) movePass(ctx context.Context, id string) (done bool, msg string) {
	j, err := s.moves.SiteHomeCopyStatus(ctx, id)

	switch {
	case isCode(err, agentrpc.CodeNotFound):
		return false, "the copy was cut off by an agent restart"
	case err != nil:
		return false, ""
	case j.State == agentapi.JobFailed:
		return false, j.Error
	}

	return j.State == agentapi.JobDone, ""
}

// moveStop stops the site for the final pass: it is sent as a disabled
// site with its maintenance page, its app stops.
func (s *Service) moveStop(ctx context.Context, site store.Site, m *store.SiteMove) {
	if m.Cancel {
		s.toAbort(m, "")

		return
	}

	// The phase is stopping already, so the web state sends the site
	// stopped.
	err := s.applyWeb(ctx)
	if err == nil && hasApp(site) && s.apps != nil {
		_, err = s.applyApp(ctx, site)
	}

	if err != nil {
		s.log.WarnContext(ctx, "move: stop the site", "site", site.Name, "err", err)

		if m.Tries++; m.Tries >= moveTries {
			s.toAbort(m, "the site could not be stopped for the final pass")
		}

		return
	}

	m.Phase, m.Tries = store.MoveSyncing, 0
}

// moveSync starts the final pass and follows it.
func (s *Service) moveSync(ctx context.Context, site store.Site, m *store.SiteMove) {
	if m.Job == "" {
		if m.Cancel {
			s.toAbort(m, "")

			return
		}

		j, err := s.moves.SiteMoveCopy(ctx, agentapi.SiteMoveCopyRequest{Site: site.Name, Pool: m.ToPool, Sync: true, Since: m.CopyStarted})

		switch {
		case refused(err):
			s.toAbort(m, agentMessage(err))
		case err != nil:
			s.log.WarnContext(ctx, "move: start the final pass", "site", site.Name, "err", err)
		default:
			m.Job, m.SyncStarted = j.ID, s.now()
		}

		return
	}

	switch done, msg := s.movePass(ctx, m.Job); {
	case msg != "":
		s.toAbort(m, "final pass: "+msg)
	case done:
		m.Job, m.Phase, m.Tries = "", store.MoveSwitching, 0
	case m.Cancel:
		// The pass finishes before its copy can go; aborting waits.
		s.toAbort(m, "")
	case s.now().Sub(m.SyncStarted) > moveSyncLimit:
		s.toAbort(m, "the final pass took longer than 30 minutes; try again at a quieter time")
	}
}

// moveSwitch asks the agent to put the copy in place: the commit point.
// An answer lost on the way is found again in the agent's site list.
func (s *Service) moveSwitch(ctx context.Context, site store.Site, m *store.SiteMove) {
	_, err := s.moves.SiteMoveCommit(ctx, site.Name, m.ToPool)
	if err != nil {
		if pool, ok := s.agentPool(ctx, site.Name); ok && pool == m.ToPool {
			err = nil
		}
	}

	if err != nil {
		s.log.WarnContext(ctx, "move: switch", "site", site.Name, "err", err)

		if m.Tries++; m.Tries >= moveTries {
			s.toAbort(m, "switch: "+agentMessage(err))
		}

		return
	}

	m.Phase, m.Tries = store.MoveStarting, 0
}

// agentPool is the pool the agent has the site on.
func (s *Service) agentPool(ctx context.Context, name string) (string, bool) {
	list, err := s.moves.SiteList(ctx)
	if err != nil {
		return "", false
	}

	for _, si := range list {
		if si.User == name {
			return si.Pool, true
		}
	}

	return "", false
}

// moveStart runs the site again from its new home: the web state, its app
// and its cron jobs are written again from the agent's registry. A second
// failure reverts the switch.
func (s *Service) moveStart(ctx context.Context, site store.Site, m *store.SiteMove) {
	err := s.rewriteSnippetHomes(ctx, site, m.FromPool, m.ToPool)
	if err == nil {
		err = s.startAgain(ctx, site)
	}

	if err != nil {
		s.log.WarnContext(ctx, "move: start the site from its new home", "site", site.Name, "err", err)

		if m.Tries++; m.Tries >= moveTries {
			m.Phase, m.Tries, m.Error = store.MoveReverting, 0, "the site could not start from its new home: "+agentMessage(err)
		}

		return
	}

	m.Phase, m.Tries = store.MoveRetiring, 0
}

// startAgain sends the site's web state, app and cron jobs as they are
// stored. The site's units are written from the agent's registry, so they
// follow its home.
func (s *Service) startAgain(ctx context.Context, site store.Site) error {
	if err := s.applyWeb(ctx); err != nil {
		return err
	}

	if hasApp(site) && s.apps != nil {
		// A .venv holds its own absolute path: venv without --clear
		// writes its files again for the home, the packages stay
		// (ADR-0082 item 8). Their console scripts keep the old path.
		if site.Type == store.SiteTypePython && site.App.Python != "" {
			if _, err := s.apps.PythonVenv(ctx, agentapi.PythonVenvRequest{Site: site.Name, Python: site.App.Python}); err != nil {
				return err
			}
		}

		if _, err := s.applyApp(ctx, site); err != nil {
			return err
		}
	}

	if s.cron != nil {
		if err := s.applyCron(ctx, site); err != nil {
			return err
		}
	}

	return nil
}

// stopAgain stops the site again before a revert; a failure is logged,
// the revert goes on.
func (s *Service) stopAgain(ctx context.Context, site store.Site) {
	err := s.applyWeb(ctx)
	if err == nil && hasApp(site) && s.apps != nil {
		_, err = s.applyApp(ctx, site)
	}

	if err != nil {
		s.log.ErrorContext(ctx, "move: stop the site before the revert", "site", site.Name, "err", err)
	}
}

// moveRetire puts the old home aside below the old pool's .hostashi-moved.
func (s *Service) moveRetire(ctx context.Context, site store.Site, m *store.SiteMove) {
	r, err := s.moves.SiteMoveRetire(ctx, site.Name, m.FromPool)
	if err != nil {
		s.log.WarnContext(ctx, "move: put the old home aside", "site", site.Name, "err", err)

		// The site runs from its new home; the old one stays hidden
		// from every site unit and is listed as left over.
		if m.Tries++; m.Tries >= moveTries {
			m.Phase, m.Error = store.MoveDone, "the old home could not be put aside: "+agentMessage(err)
		}

		return
	}

	m.Phase, m.OldCopy = store.MoveDone, r.Name
}

// toAbort ends a move before its switch: the copy is deleted, then the
// site runs again from its old home (MoveResuming). msg empty means
// canceled.
func (s *Service) toAbort(m *store.SiteMove, msg string) {
	m.Phase, m.Tries = store.MoveAborting, 0
	if msg != "" {
		m.Error = msg
	}
}

// moveAbort deletes the copy once no pass runs any more.
func (s *Service) moveAbort(ctx context.Context, site store.Site, m *store.SiteMove) {
	if m.Job != "" {
		if j, err := s.moves.SiteHomeCopyStatus(ctx, m.Job); err == nil && j.State == agentapi.JobRunning {
			return
		}

		m.Job = ""
	}

	err := s.moves.SiteMoveAbort(ctx, site.Name, m.ToPool)
	if isCode(err, agentrpc.CodeConflict) {
		return // a pass still runs
	}

	if err != nil {
		s.log.WarnContext(ctx, "move: delete the copy", "site", site.Name, "err", err)

		if m.Tries++; m.Tries < moveTries {
			return
		}

		// The site runs on; the copy is left in .hostashi-move.
		m.Error = joinMoveError(m.Error, "the copy on the target pool could not be deleted")
	}

	m.Phase, m.Tries = store.MoveResuming, 0
}

// moveRevert undoes a switch whose start failed: the site goes back to its
// old home, which is complete until it is put aside. A revert that fails
// keeps the site stopped and is tried again on every poll; the admins got
// an email when the revert began.
func (s *Service) moveRevert(ctx context.Context, site store.Site, m *store.SiteMove) {
	err := s.moves.SiteMoveRevert(ctx, site.Name, m.ToPool)
	if err != nil {
		if pool, ok := s.agentPool(ctx, site.Name); ok && pool == m.FromPool {
			err = nil
		}
	}

	if err != nil {
		s.log.ErrorContext(ctx, "move: revert the switch", "site", site.Name, "err", err)

		m.Tries++

		return
	}

	if err := s.rewriteSnippetHomes(ctx, site, m.ToPool, m.FromPool); err != nil {
		s.log.ErrorContext(ctx, "move: put the old home back into the snippets", "site", site.Name, "err", err)

		m.Tries++

		return
	}

	m.Phase, m.Tries = store.MoveResuming, 0
}

// moveResume starts the site again from its old home after an abort or a
// revert; it is tried again on every poll until it works. A move without
// an error was canceled.
func (s *Service) moveResume(ctx context.Context, site store.Site, m *store.SiteMove) {
	if err := s.startAgain(ctx, site); err != nil {
		s.log.WarnContext(ctx, "move: start the site again on its old pool", "site", site.Name, "err", err)

		m.Tries++

		return
	}

	m.Phase = store.MoveFailed
	if m.Error == "" {
		m.Phase = store.MoveCanceled
	}
}

// rewriteSnippetHomes changes the site's home in its custom nginx
// snippets from the one on pool from to the one on pool to (ADR-0082 item
// 5), so an alias or root into the home follows the move. The next web
// state checks them. A second call finds nothing left to change.
func (s *Service) rewriteSnippetHomes(ctx context.Context, site store.Site, from, to string) error {
	sn, err := s.st.SiteSnippets(ctx, site.ID)
	if err != nil || sn.Empty() {
		return err
	}

	pools, err := s.moves.PoolList(ctx)
	if err != nil {
		return err
	}

	paths := map[string]string{}
	for _, p := range pools {
		paths[p.Name] = p.Path
	}

	if paths[from] == "" || paths[to] == "" {
		return fmt.Errorf("hosting: pool %s or %s has no path", from, to)
	}

	re := regexp.MustCompile(regexp.QuoteMeta(path.Join(paths[from], site.Name)) + `(/|[\s;"']|$)`)
	repl := path.Join(paths[to], site.Name) + "$1"

	server, root := re.ReplaceAllString(sn.Server, repl), re.ReplaceAllString(sn.Root, repl)
	if server == sn.Server && root == sn.Root {
		return nil
	}

	sn.Server, sn.Root = server, root

	if _, err := s.st.SetSiteSnippets(ctx, sn, s.now()); err != nil {
		return err
	}

	s.audit(ctx, 0, "site.snippets.move", site.Name, map[string]string{"from": from, "to": to})

	return nil
}

// MovedHome is an old home kept after a move, with when it goes.
type MovedHome struct {
	agentapi.MovedHome
	ExpiresAt time.Time
}

// MovedHomes lists the old homes on every available pool, oldest first.
func (s *Service) MovedHomes(ctx context.Context) ([]MovedHome, error) {
	if s.moves == nil {
		return []MovedHome{}, nil
	}

	list, err := s.moves.PoolMovedList(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]MovedHome, 0, len(list))
	for _, h := range list {
		out = append(out, MovedHome{MovedHome: h, ExpiresAt: h.MovedAt.Add(movedKeep)})
	}

	return out, nil
}

// DeleteMovedHome deletes an old home before its time.
func (s *Service) DeleteMovedHome(ctx context.Context, actor int64, pool, name string) error {
	if s.moves == nil {
		return ErrNoMove
	}

	if err := (agentapi.PoolMovedDeleteRequest{Pool: pool, Name: name}).Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err := s.moves.PoolMovedDelete(ctx, pool, name); err != nil {
		return err
	}

	s.audit(ctx, actor, "pool.moved.delete", pool, map[string]string{"name": name})

	return nil
}

// sweepMovedHomes deletes the old homes kept longer than movedKeep. A
// failure is logged; the next sweep tries again.
func (s *Service) sweepMovedHomes(ctx context.Context) {
	list, err := s.moves.PoolMovedList(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "list old homes", "err", err)

		return
	}

	for _, h := range list {
		if s.now().Sub(h.MovedAt) < movedKeep {
			continue
		}

		if err := s.moves.PoolMovedDelete(ctx, h.Pool, h.Name); err != nil {
			s.log.WarnContext(ctx, "delete an old home", "pool", h.Pool, "name", h.Name, "err", err)

			continue
		}

		s.audit(ctx, 0, "pool.moved.expire", h.Pool, map[string]string{"name": h.Name})
	}
}

func joinMoveError(a, b string) string {
	if a == "" {
		return b
	}

	return a + "; " + b
}
