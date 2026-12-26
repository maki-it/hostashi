// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/typo3rel"
)

// ErrNoTYPO3: the panel has no agent for the TYPO3 operations.
var ErrNoTYPO3 = errors.New("hosting: the TYPO3 management is not available")

// Errors of the scheduler switch.
var (
	ErrNoTYPO3Scheduler   = errors.New("hosting: the scheduler extension of TYPO3 is not installed")
	ErrTYPO3SchedulerRuns = errors.New("hosting: another cron job of the site runs the scheduler already")
)

// TYPO3Agent is the part of the agent the TYPO3 tab uses (ADR-0102).
type TYPO3Agent interface {
	TYPO3Status(ctx context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error)
	TYPO3TaskStart(ctx context.Context, req agentapi.TYPO3TaskRequest) (agentapi.TYPO3Task, error)
}

// TYPO3Releases knows the releases of TYPO3 (typo3rel.Source).
type TYPO3Releases interface {
	Info(ctx context.Context, installed string) (typo3rel.Info, error)
}

// TYPO3Status calls site.typo3.status.
func (a RPCAgent) TYPO3Status(ctx context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
	return agentapi.TYPO3StatusOp.Call(ctx, a.C, req)
}

// TYPO3TaskStart calls site.typo3.task.start.
func (a RPCAgent) TYPO3TaskStart(ctx context.Context, req agentapi.TYPO3TaskRequest) (agentapi.TYPO3Task, error) {
	return agentapi.TYPO3TaskOp.Call(ctx, a.C, req)
}

// EnableTYPO3 sets the agent and the source of releases. Without them the
// tab answers ErrNoTYPO3.
func (s *Service) EnableTYPO3(a TYPO3Agent, r TYPO3Releases) { s.typo3, s.typo3rel = a, r }

// TYPO3 is what the panel shows about a site's TYPO3.
type TYPO3 struct {
	agentapi.TYPO3Status
	// Release is nil when the version is unknown or its line could not be
	// looked up.
	Release *typo3rel.Info
	// Cron is the job that runs the scheduler, nil when it is off.
	Cron *store.CronJob
	// OwnCron is a job of the person that runs the scheduler already.
	OwnCron *store.CronJob
	// Ended: the line gets no free updates any more.
	Ended bool
}

// typo3Site returns a site that can hold a TYPO3.
func (s *Service) typo3Site(ctx context.Context, name string) (store.Site, error) {
	if s.typo3 == nil {
		return store.Site{}, ErrNoTYPO3
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.Site{}, err
	}

	if site.Type != store.SiteTypePHP || site.PHP == "" {
		return store.Site{}, ErrSiteType
	}

	return site, nil
}

// TYPO3 returns the TYPO3 of a PHP site. A release service that does not
// answer is logged and leaves Release empty: the rest still counts.
func (s *Service) TYPO3(ctx context.Context, name string) (TYPO3, error) {
	site, err := s.typo3Site(ctx, name)
	if err != nil {
		return TYPO3{}, err
	}

	st, err := s.typo3.TYPO3Status(ctx, agentapi.TYPO3StatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return TYPO3{}, err
	}

	out := TYPO3{TYPO3Status: st}
	if out.Cron, out.OwnCron, err = s.typo3Cron(ctx, site); err != nil {
		return TYPO3{}, err
	}

	// The job follows the site's document root and mode.
	if want := typo3CronCommand(site.PHP, st); out.Cron != nil && st.Installed && out.Cron.Command != want && s.cron != nil && site.State == store.SiteActive {
		if err := s.setManagedCron(ctx, 0, site.Name, store.CronManagedTYPO3, true, func(store.Site) string { return want }); err != nil {
			s.log.ErrorContext(ctx, "follow the TYPO3 scheduler", "site", site.Name, "err", err)
		}
	}

	if !st.Installed || st.Version == "" || s.typo3rel == nil {
		return out, nil
	}

	info, err := s.typo3rel.Info(ctx, st.Version)
	if err != nil {
		s.log.WarnContext(ctx, "TYPO3 releases could not be looked up", "version", st.Version, "err", err)

		return out, nil
	}

	out.Release, out.Ended = &info, s.now().After(info.FreeUntil)

	return out, nil
}

// Following a flush: how often the panel asks for its end, and how long
// at most; the unit's own limit is 5 minutes.
const (
	typo3PollEvery = 2 * time.Second
	typo3PollMax   = 6 * time.Minute
)

// FlushTYPO3Caches starts TYPO3's cache:flush on an active site. When it
// has ended, the site's page cache is emptied too: before that, nginx
// could store a page again that TYPO3 still had in its cache.
func (s *Service) FlushTYPO3Caches(ctx context.Context, actor int64, name string) (agentapi.TYPO3Task, error) {
	t, site, err := s.startTYPO3(ctx, name, agentapi.TYPO3CacheFlush)
	if err != nil {
		return t, err
	}

	s.audit(ctx, actor, "site.typo3.cache_flush", site.Name, nil)

	go s.purgeAfterTYPO3Flush(context.WithoutCancel(ctx), site, t.Started, typo3PollEvery)

	return t, nil
}

// LockTYPO3Backend starts locking or unlocking the backend for everyone.
func (s *Service) LockTYPO3Backend(ctx context.Context, actor int64, name string, lock bool) (agentapi.TYPO3Task, error) {
	kind := agentapi.TYPO3BackendUnlock
	if lock {
		kind = agentapi.TYPO3BackendLock
	}

	t, site, err := s.startTYPO3(ctx, name, kind)
	if err != nil {
		return t, err
	}

	s.audit(ctx, actor, "site.typo3.backend_lock", site.Name, map[string]string{"locked": strconv.FormatBool(lock)})

	return t, nil
}

func (s *Service) startTYPO3(ctx context.Context, name, kind string) (agentapi.TYPO3Task, store.Site, error) {
	site, err := s.typo3Site(ctx, name)
	if err != nil {
		return agentapi.TYPO3Task{}, site, err
	}

	if site.State != store.SiteActive {
		return agentapi.TYPO3Task{}, site, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return agentapi.TYPO3Task{}, site, err
	}

	t, err := s.typo3.TYPO3TaskStart(ctx, agentapi.TYPO3TaskRequest{Site: site.Name, Kind: kind, PHP: site.PHP, WebDir: site.WebDir})

	return t, site, err
}

// purgeAfterTYPO3Flush waits for the end of the flush that started at
// started and empties the page cache, also after a failed one, which may
// have flushed a part.
func (s *Service) purgeAfterTYPO3Flush(ctx context.Context, site store.Site, started time.Time, every time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, typo3PollMax)
	defer cancel()

	tick := time.NewTicker(every)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.WarnContext(ctx, "the end of a TYPO3 cache flush was not seen", "site", site.Name)

			return
		case <-tick.C:
		}

		st, err := s.typo3.TYPO3Status(ctx, agentapi.TYPO3StatusRequest{Site: site.Name, WebDir: site.WebDir})
		if err != nil {
			// The agent restarts, or the site was deleted meanwhile.
			if _, err := s.Get(ctx, site.Name); errors.Is(err, ErrNotFound) {
				return
			}

			continue
		}

		if st.Task != nil && st.Task.Started.Equal(started) && st.Task.State == agentapi.DeployRunning {
			continue
		}

		s.purgeAfterTask(ctx, site.Name)

		return
	}
}

// typo3CronCommand runs the due tasks of TYPO3's scheduler with the PHP
// version of the site. Cron jobs start in the site's home; the folder
// comes from ValidateWebDir's characters, so the shell reads it as is.
func typo3CronCommand(php string, st agentapi.TYPO3Status) string {
	return "/usr/bin/php" + php + " " + st.Dir + "/" + agentapi.TYPO3Scripts[st.Mode] + " " + typo3SchedulerRun + " --no-interaction"
}

const typo3SchedulerRun = "scheduler:run"

// typo3Cron returns the managed job that runs the scheduler, and an active
// job of the person that does the same.
func (s *Service) typo3Cron(ctx context.Context, site store.Site) (managed, own *store.CronJob, err error) {
	jobs, err := s.st.CronJobs(ctx, site.ID)
	if err != nil {
		return nil, nil, err
	}

	for _, j := range jobs {
		switch {
		case j.Managed == store.CronManagedTYPO3:
			managed = &j
		case own == nil && !j.Paused && strings.Contains(j.Command, typo3SchedulerRun):
			own = &j
		}
	}

	return managed, own, nil
}

// SetTYPO3Scheduler adds or removes the cron job that runs the scheduler
// of a site's TYPO3 every five minutes.
func (s *Service) SetTYPO3Scheduler(ctx context.Context, actor int64, name string, on bool) error {
	if s.cron == nil {
		return ErrNoCron
	}

	site, err := s.typo3Site(ctx, name)
	if err != nil {
		return err
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return err
	}

	if !on {
		return s.setManagedCron(ctx, actor, name, store.CronManagedTYPO3, false, func(store.Site) string { return "" })
	}

	st, err := s.typo3.TYPO3Status(ctx, agentapi.TYPO3StatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return err
	}

	if !st.Installed || !st.Scheduler {
		return ErrNoTYPO3Scheduler
	}

	if _, own, err := s.typo3Cron(ctx, site); err != nil || own != nil {
		if err == nil {
			err = ErrTYPO3SchedulerRuns
		}

		return err
	}

	return s.setManagedCron(ctx, actor, name, store.CronManagedTYPO3, true, func(cur store.Site) string { return typo3CronCommand(cur.PHP, st) })
}

// followTYPO3PHP gives the scheduler's job the new PHP version of its
// site. The caller holds s.mu. A failure is logged: the site itself
// already runs with the new version, and the next look at the TYPO3 tab
// tries again.
func (s *Service) followTYPO3PHP(ctx context.Context, site store.Site, version string) {
	if s.cron == nil {
		return
	}

	j, err := s.st.ManagedCronJob(ctx, site.ID, store.CronManagedTYPO3)
	if errors.Is(err, store.ErrNotFound) {
		return
	}

	if err == nil {
		_, rest, _ := strings.Cut(j.Command, " ")
		err = s.applyManagedCron(ctx, 0, site, store.CronManagedTYPO3, true, "/usr/bin/php"+version+" "+rest)
	}

	if err != nil {
		s.log.ErrorContext(ctx, "follow the TYPO3 scheduler", "site", site.Name, "err", err)
	}
}
