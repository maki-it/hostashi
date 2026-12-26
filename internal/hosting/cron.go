// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cron"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/store"
)

// Errors of the cron jobs.
var (
	ErrNoCron       = errors.New("hosting: cron jobs are not available")
	ErrCronNotFound = errors.New("hosting: no such cron job")
	// ErrCronRunNotFound: the run is not among the last runs of the job.
	ErrCronRunNotFound = errors.New("hosting: no such run among the last runs of the cron job")
	// ErrCronManaged: Hostashi manages the job; it can only be paused.
	ErrCronManaged   = errors.New("hosting: Hostashi manages this cron job; it can only be paused or resumed")
	ErrCronLimit     = fmt.Errorf("hosting: a site has at most %d cron jobs", cron.MaxJobsPerSite)
	errCronNotActive = fmt.Errorf("%w: the site is not active", ErrState)
)

// CronAgent is the part of the agent the cron jobs use (ADR-0028).
type CronAgent interface {
	CronApply(ctx context.Context, req agentapi.CronApplyRequest) error
	CronRun(ctx context.Context, site string, id int64) error
	CronStatus(ctx context.Context, site string) (agentapi.CronSiteStatus, error)
	CronOutput(ctx context.Context, site string, id int64, invocation string) (agentapi.CronJobOutput, error)
	CronRuns(ctx context.Context, site string, id int64) (agentapi.CronJobRuns, error)
}

// CronApply calls cron.apply.
func (a RPCAgent) CronApply(ctx context.Context, req agentapi.CronApplyRequest) error {
	_, err := agentapi.CronApply.Call(ctx, a.C, req)

	return err
}

// CronRun calls cron.run.
func (a RPCAgent) CronRun(ctx context.Context, site string, id int64) error {
	_, err := agentapi.CronRun.Call(ctx, a.C, agentapi.CronRunRequest{Site: site, ID: id})

	return err
}

// CronStatus calls cron.status.
func (a RPCAgent) CronStatus(ctx context.Context, site string) (agentapi.CronSiteStatus, error) {
	return agentapi.CronStatus.Call(ctx, a.C, agentapi.CronStatusRequest{Site: site})
}

// CronOutput calls cron.output.
func (a RPCAgent) CronOutput(ctx context.Context, site string, id int64, invocation string) (agentapi.CronJobOutput, error) {
	return agentapi.CronOutput.Call(ctx, a.C, agentapi.CronOutputRequest{Site: site, ID: id, Invocation: invocation})
}

// CronRuns calls cron.runs.
func (a RPCAgent) CronRuns(ctx context.Context, site string, id int64) (agentapi.CronJobRuns, error) {
	return agentapi.CronRuns.Call(ctx, a.C, agentapi.CronRunRequest{Site: site, ID: id})
}

// EnableCron sets the agent for cron jobs. Without it they answer ErrNoCron.
func (s *Service) EnableCron(a CronAgent) { s.cron = a }

// CronInput is what an admin sets on a job.
type CronInput struct {
	Schedule   string
	Command    string
	TimeoutSec int64 // 0: the default
	Nice       *int  // nil: the default
	Paused     bool
}

func (in CronInput) check() error {
	j := agentapi.CronJob{ID: 1, Schedule: in.Schedule, Command: in.Command, TimeoutSec: in.TimeoutSec, Nice: in.Nice}
	if err := j.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return nil
}

func agentJobs(jobs []store.CronJob) []agentapi.CronJob {
	out := make([]agentapi.CronJob, len(jobs))
	for i, j := range jobs {
		out[i] = agentapi.CronJob{
			ID: j.ID, Schedule: j.Schedule, Command: j.Command, TimeoutSec: j.TimeoutSec, Nice: j.Nice, Paused: j.Paused,
		}
	}

	return out
}

// cronSite returns an active site for a cron change.
func (s *Service) cronSite(ctx context.Context, name string) (store.Site, error) {
	if s.cron == nil {
		return store.Site{}, ErrNoCron
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.Site{}, err
	}

	if site.State != store.SiteActive {
		return store.Site{}, errCronNotActive
	}

	if err := needAccount(site); err != nil {
		return store.Site{}, err
	}

	return site, nil
}

// applyCron sends the complete job list of a site.
func (s *Service) applyCron(ctx context.Context, site store.Site) error {
	jobs, err := s.st.CronJobs(ctx, site.ID)
	if err != nil {
		return err
	}

	out := agentJobs(jobs)

	// The new server of an instance migration keeps every job paused
	// until the migration is closed; the stored setting stays and goes
	// out with the sync at close (ADR-0094).
	if s.instanceHeld(ctx) {
		for i := range out {
			out[i].Paused = true
		}
	}

	return s.cron.CronApply(ctx, agentapi.CronApplyRequest{Site: site.Name, Jobs: out})
}

// CronJobs lists the jobs of a site.
func (s *Service) CronJobs(ctx context.Context, site string) ([]store.CronJob, error) {
	st, err := s.Get(ctx, site)
	if err != nil {
		return nil, err
	}

	return s.st.CronJobs(ctx, st.ID)
}

// CronJob returns one job of a site.
func (s *Service) CronJob(ctx context.Context, site string, id int64) (store.CronJob, error) {
	st, err := s.Get(ctx, site)
	if err != nil {
		return store.CronJob{}, err
	}

	j, err := s.st.CronJob(ctx, st.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.CronJob{}, ErrCronNotFound
	}

	return j, err
}

// cronFields describes a job for a diff, without its command.
func cronFields(j store.CronJob) map[string]string {
	d := cronAudit(j)
	d["timeoutSec"] = strconv.FormatInt(j.TimeoutSec, 10)
	d["nice"] = "default"

	if j.Nice != nil {
		d["nice"] = strconv.Itoa(*j.Nice)
	}

	return d
}

func cronAudit(j store.CronJob) map[string]string {
	// The command is left out: it may carry a token or password.
	m := map[string]string{"id": strconv.FormatInt(j.ID, 10), "schedule": j.Schedule, "paused": strconv.FormatBool(j.Paused)}
	if j.Managed != "" {
		m["managed"] = j.Managed
	}

	return m
}

// CreateCronJob adds a job to a site and sends the site's jobs to the agent.
func (s *Service) CreateCronJob(ctx context.Context, actor int64, site string, in CronInput) (store.CronJob, error) {
	if err := in.check(); err != nil {
		return store.CronJob{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.cronSite(ctx, site)
	if err != nil {
		return store.CronJob{}, err
	}

	j, err := s.st.InsertCronJob(ctx, store.CronJob{
		SiteID: st.ID, Schedule: in.Schedule, Command: in.Command, TimeoutSec: in.TimeoutSec, Nice: in.Nice, Paused: in.Paused,
	}, cron.MaxJobsPerSite, s.now())
	if errors.Is(err, store.ErrTooMany) {
		return store.CronJob{}, ErrCronLimit
	}

	if err != nil {
		return store.CronJob{}, err
	}

	if err := s.applyCron(ctx, st); err != nil {
		if _, rerr := s.st.DeleteCronJob(context.WithoutCancel(ctx), st.ID, j.ID); rerr != nil {
			s.log.ErrorContext(ctx, "remove cron job after failed apply", "site", site, "err", rerr)
		}

		return store.CronJob{}, err
	}

	s.audit(ctx, actor, "cron.create", site, cronAudit(j))

	return j, nil
}

// UpdateCronJob changes a job, pausing or resuming it too.
func (s *Service) UpdateCronJob(ctx context.Context, actor int64, site string, id int64, in CronInput) (store.CronJob, error) {
	if err := in.check(); err != nil {
		return store.CronJob{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.cronSite(ctx, site)
	if err != nil {
		return store.CronJob{}, err
	}

	cur, err := s.st.CronJob(ctx, st.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.CronJob{}, ErrCronNotFound
	}

	if err != nil {
		return store.CronJob{}, err
	}

	if cur.Managed != "" && (in.Schedule != cur.Schedule || in.Command != cur.Command || in.TimeoutSec != cur.TimeoutSec || !sameNice(in.Nice, cur.Nice)) {
		return store.CronJob{}, ErrCronManaged
	}

	old, err := s.st.UpdateCronJob(ctx, store.CronJob{
		ID: id, SiteID: st.ID, Schedule: in.Schedule, Command: in.Command, TimeoutSec: in.TimeoutSec, Nice: in.Nice, Paused: in.Paused,
	}, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return store.CronJob{}, ErrCronNotFound
	}

	if err != nil {
		return store.CronJob{}, err
	}

	if err := s.applyCron(ctx, st); err != nil {
		if rerr := s.st.RestoreCronJob(context.WithoutCancel(ctx), old); rerr != nil {
			s.log.ErrorContext(ctx, "restore cron job after failed apply", "site", site, "err", rerr)
		}

		return store.CronJob{}, err
	}

	j, err := s.st.CronJob(ctx, st.ID, id)
	if err != nil {
		return store.CronJob{}, err
	}

	was, now := cronFields(old), cronFields(j)
	if old.Command != j.Command {
		// The commands themselves stay out of the log; only the change is noted.
		was["command"], now["command"] = "(not logged)", "(changed, not logged)"
	}

	s.auditChange(ctx, actor, "cron.update", site, cronAudit(j), was, now)

	return j, nil
}

// DeleteCronJob removes a job.
func (s *Service) DeleteCronJob(ctx context.Context, actor int64, site string, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.cronSite(ctx, site)
	if err != nil {
		return err
	}

	if cur, err := s.st.CronJob(ctx, st.ID, id); err == nil && cur.Managed != "" {
		return ErrCronManaged
	}

	old, err := s.st.DeleteCronJob(ctx, st.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrCronNotFound
	}

	if err != nil {
		return err
	}

	if err := s.applyCron(ctx, st); err != nil {
		if rerr := s.st.RestoreCronJob(context.WithoutCancel(ctx), old); rerr != nil {
			s.log.ErrorContext(ctx, "restore cron job after failed apply", "site", site, "err", rerr)
		}

		return err
	}

	s.audit(ctx, actor, "cron.delete", site, cronAudit(old))

	return nil
}

// RunCronJob starts a job now, paused or not.
func (s *Service) RunCronJob(ctx context.Context, actor int64, site string, id int64) error {
	st, err := s.cronSite(ctx, site)
	if err != nil {
		return err
	}

	j, err := s.st.CronJob(ctx, st.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrCronNotFound
	}

	if err != nil {
		return err
	}

	if err := s.cron.CronRun(ctx, site, id); err != nil {
		return err
	}

	s.audit(ctx, actor, "cron.run", site, cronAudit(j))

	return nil
}

// CronStatus reads the last and next runs of a site's jobs from the agent.
func (s *Service) CronStatus(ctx context.Context, site string) (agentapi.CronSiteStatus, error) {
	st, err := s.cronSite(ctx, site)
	if err != nil {
		return agentapi.CronSiteStatus{}, err
	}

	jobs, err := s.st.CronJobs(ctx, st.ID)
	if err != nil {
		return agentapi.CronSiteStatus{}, err
	}

	out, err := s.cron.CronStatus(ctx, site)
	if err != nil {
		return out, err
	}

	created := make(map[int64]int64, len(jobs))
	for _, j := range jobs {
		created[j.ID] = j.CreatedAt.Unix()
	}

	for i := range out.Jobs {
		forgetOlderRun(&out.Jobs[i], created[out.Jobs[i].ID])
	}

	return out, nil
}

// forgetOlderRun clears the last run of a job when it started before the
// job was created (Unix seconds). Unit names hold the job id, and a
// database from before migration 0088 could give a new job the id of a
// deleted one; systemd then still reports the deleted job's last run.
func forgetOlderRun(js *agentapi.CronJobStatus, created int64) {
	if js.LastStart == 0 || js.LastStart >= created {
		return
	}

	js.Result, js.ExitStatus, js.LastStart, js.LastEnd = "", nil, 0, 0
}

// CronOutput reads what one run of a job wrote: the last run when
// invocation is empty (ADR-0028 Addendum 1), else one of the last runs
// (Addendum 2). Reading is not audited, like the site logs (ADR-0053).
func (s *Service) CronOutput(ctx context.Context, site string, id int64, invocation string) (agentapi.CronJobOutput, error) {
	if invocation != "" && !agentapi.ValidInvocation(invocation) {
		return agentapi.CronJobOutput{}, ErrCronRunNotFound
	}

	if _, err := s.cronJob(ctx, site, id); err != nil {
		return agentapi.CronJobOutput{}, err
	}

	out, err := s.cron.CronOutput(ctx, site, id, invocation)
	if invocation != "" && isCode(err, agentrpc.CodeNotFound) {
		return agentapi.CronJobOutput{}, ErrCronRunNotFound
	}

	return out, err
}

// CronRuns lists the last runs of a job, newest first (ADR-0028 Addendum
// 2). Not audited, like CronOutput.
func (s *Service) CronRuns(ctx context.Context, site string, id int64) (agentapi.CronJobRuns, error) {
	j, err := s.cronJob(ctx, site, id)
	if err != nil {
		return agentapi.CronJobRuns{}, err
	}

	runs, err := s.cron.CronRuns(ctx, site, id)
	if err != nil {
		return runs, err
	}

	runs.Runs = runsSince(runs.Runs, j.CreatedAt)

	return runs, nil
}

// runsSince keeps the runs that started at or after the second the job was
// created. The journal keeps the runs of a deleted job under its unit
// name, and a database from before migration 0088 could give a new job
// the same id, so the new job would list them as its own.
func runsSince(runs []agentapi.CronRunEntry, created time.Time) []agentapi.CronRunEntry {
	from := created.Unix() * 1_000_000 // runs are in Unix microseconds
	out := make([]agentapi.CronRunEntry, 0, len(runs))

	for _, r := range runs {
		if r.Start >= from {
			out = append(out, r)
		}
	}

	return out
}

// cronJob checks that the site has cron jobs and returns the job.
func (s *Service) cronJob(ctx context.Context, site string, id int64) (store.CronJob, error) {
	st, err := s.cronSite(ctx, site)
	if err != nil {
		return store.CronJob{}, err
	}

	j, err := s.st.CronJob(ctx, st.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.CronJob{}, ErrCronNotFound
	}

	return j, err
}

// SyncCron sends the jobs of every active site again, for example after
// the panel started. It goes on after a failure and returns all errors.
func (s *Service) SyncCron(ctx context.Context) error {
	if s.cron == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sites, err := s.st.Sites(ctx)
	if err != nil {
		return err
	}

	var errs []error

	for _, site := range sites {
		if site.State == store.SiteActive && site.Account {
			if err := s.applyCron(ctx, site); err != nil {
				errs = append(errs, fmt.Errorf("site %s: %w", site.Name, err))
			}
		}
	}

	return errors.Join(errs...)
}

func sameNice(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// WordPressCronSchedule is how often the real cron of a WordPress site
// runs its due events (ADR-0080 part 3).
const WordPressCronSchedule = "*/5 * * * *"

// WordPressCronCommand runs the due WP-Cron events of the WordPress in
// the document root, with the site's own wp command (ADR-0069). Cron jobs
// start in the site's home.
func WordPressCronCommand(webDir string) string {
	p := sites.WebRootName
	if webDir != "" {
		p += "/" + webDir
	}

	return "wp cron event run --due-now --quiet --path=" + p
}

// setWordPressCron adds the managed real cron job of a WordPress site
// (on) or removes it. Its command follows the document root.
func (s *Service) setWordPressCron(ctx context.Context, actor int64, name string, on bool) error {
	return s.setManagedCron(ctx, actor, name, store.CronManagedWordPress, on, func(st store.Site) string { return WordPressCronCommand(st.WebDir) })
}

// setManagedCron adds the job of a site that managed manages (on), gives
// it its current command, or removes it (!on). Both kinds run every five
// minutes. A paused job stays paused.
func (s *Service) setManagedCron(ctx context.Context, actor int64, name, managed string, on bool, command func(store.Site) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.cronSite(ctx, name)
	if err != nil {
		return err
	}

	return s.applyManagedCron(ctx, actor, st, managed, on, command(st))
}

// applyManagedCron does the work of setManagedCron. The caller holds s.mu.
func (s *Service) applyManagedCron(ctx context.Context, actor int64, st store.Site, managed string, on bool, cmd string) error {
	name := st.Name

	cur, err := s.st.ManagedCronJob(ctx, st.ID, managed)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	exists := err == nil

	switch {
	case on && !exists:
		j, err := s.st.InsertCronJob(ctx, store.CronJob{
			SiteID: st.ID, Schedule: WordPressCronSchedule, Command: cmd, Managed: managed,
		}, cron.MaxJobsPerSite, s.now())
		if errors.Is(err, store.ErrTooMany) {
			return ErrCronLimit
		}

		if err != nil {
			return err
		}

		if err := s.applyCron(ctx, st); err != nil {
			if _, rerr := s.st.DeleteCronJob(context.WithoutCancel(ctx), st.ID, j.ID); rerr != nil {
				s.log.ErrorContext(ctx, "remove cron job after failed apply", "site", name, "err", rerr)
			}

			return err
		}

		s.audit(ctx, actor, "cron.create", name, cronAudit(j))
	case on && cur.Command != cmd:
		j := cur
		j.Command = cmd

		if _, err := s.st.UpdateCronJob(ctx, j, s.now()); err != nil {
			return err
		}

		if err := s.applyCron(ctx, st); err != nil {
			if rerr := s.st.RestoreCronJob(context.WithoutCancel(ctx), cur); rerr != nil {
				s.log.ErrorContext(ctx, "restore cron job after failed apply", "site", name, "err", rerr)
			}

			return err
		}
	case !on && exists:
		if _, err := s.st.DeleteCronJob(ctx, st.ID, cur.ID); err != nil {
			return err
		}

		if err := s.applyCron(ctx, st); err != nil {
			if rerr := s.st.RestoreCronJob(context.WithoutCancel(ctx), cur); rerr != nil {
				s.log.ErrorContext(ctx, "restore cron job after failed apply", "site", name, "err", rerr)
			}

			return err
		}

		s.audit(ctx, actor, "cron.delete", name, cronAudit(cur))
	}

	return nil
}
