// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cron"
)

type fakeCron struct {
	applied map[string][]agentapi.CronJob
	runs    []string
	outputs []string
	fail    error
	// history and status are what the agent reports, as systemd would.
	history []agentapi.CronRunEntry
	status  []agentapi.CronJobStatus
}

func (f *fakeCron) CronApply(_ context.Context, req agentapi.CronApplyRequest) error {
	if f.fail != nil {
		return f.fail
	}

	f.applied[req.Site] = req.Jobs

	return nil
}

func (f *fakeCron) CronRun(_ context.Context, site string, _ int64) error {
	f.runs = append(f.runs, site)

	return f.fail
}

func (f *fakeCron) CronStatus(_ context.Context, site string) (agentapi.CronSiteStatus, error) {
	return agentapi.CronSiteStatus{Site: site, Jobs: append([]agentapi.CronJobStatus{}, f.status...)}, f.fail
}

func (f *fakeCron) CronOutput(_ context.Context, site string, _ int64, inv string) (agentapi.CronJobOutput, error) {
	f.outputs = append(f.outputs, site+" "+inv)

	if inv == "ffffffffffffffffffffffffffffffff" {
		return agentapi.CronJobOutput{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such run"}
	}

	return agentapi.CronJobOutput{Ran: true, Lines: []string{"ok"}}, f.fail
}

func (f *fakeCron) CronRuns(_ context.Context, site string, _ int64) (agentapi.CronJobRuns, error) {
	f.outputs = append(f.outputs, "runs "+site)

	return agentapi.CronJobRuns{Runs: append([]agentapi.CronRunEntry{}, f.history...)}, f.fail
}

func TestCronJobs(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	in := CronInput{Schedule: "*/5 * * * *", Command: "php wp-cron.php"}

	if _, err := s.CreateCronJob(ctx, 1, "shop", in); !errors.Is(err, ErrNoCron) {
		t.Fatalf("without agent: %v", err)
	}

	ag := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(ag)

	j, err := s.CreateCronJob(ctx, 1, "shop", in)
	if err != nil {
		t.Fatal(err)
	}

	if got := ag.applied["shop"]; len(got) != 1 || got[0].ID != j.ID || got[0].Command != in.Command {
		t.Fatalf("applied %+v", got)
	}

	for name, bad := range map[string]CronInput{
		"reboot":  {Schedule: "@reboot", Command: "x"},
		"newline": {Schedule: "@daily", Command: "a\nb"},
		"timeout": {Schedule: "@daily", Command: "x", TimeoutSec: 10},
	} {
		if _, err := s.CreateCronJob(ctx, 1, "shop", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := s.CreateCronJob(ctx, 1, "nope", in); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}

	// A refused apply leaves the database as it was.
	ag.fail = errDown

	if _, err := s.CreateCronJob(ctx, 1, "shop", in); !errors.Is(err, errDown) {
		t.Fatalf("failed create: %v", err)
	}

	paused := in
	paused.Paused = true

	if _, err := s.UpdateCronJob(ctx, 1, "shop", j.ID, paused); !errors.Is(err, errDown) {
		t.Fatalf("failed update: %v", err)
	}

	if err := s.DeleteCronJob(ctx, 1, "shop", j.ID); !errors.Is(err, errDown) {
		t.Fatalf("failed delete: %v", err)
	}

	jobs, err := s.CronJobs(ctx, "shop")
	if err != nil || len(jobs) != 1 || jobs[0].Paused {
		t.Fatalf("after failures %+v %v", jobs, err)
	}

	ag.fail = nil

	got, err := s.UpdateCronJob(ctx, 1, "shop", j.ID, paused)
	if err != nil || !got.Paused || !ag.applied["shop"][0].Paused {
		t.Fatalf("pause %+v %v", got, err)
	}

	if _, err := s.UpdateCronJob(ctx, 1, "shop", j.ID+99, paused); !errors.Is(err, ErrCronNotFound) {
		t.Fatalf("unknown job: %v", err)
	}

	if err := s.RunCronJob(ctx, 1, "shop", j.ID); err != nil || len(ag.runs) != 1 {
		t.Fatalf("run %v %v", ag.runs, err)
	}

	if out, err := s.CronOutput(ctx, "shop", j.ID, ""); err != nil || !out.Ran || len(ag.outputs) != 1 {
		t.Fatalf("output %+v %v", out, err)
	}

	if _, err := s.CronOutput(ctx, "shop", j.ID+99, ""); !errors.Is(err, ErrCronNotFound) || len(ag.outputs) != 1 {
		t.Fatalf("output of unknown job: %v", err)
	}

	if _, err := s.CronOutput(ctx, "nope", j.ID, ""); err == nil {
		t.Fatal("output of unknown site")
	}

	// A malformed run id does not reach the agent; one the agent does not
	// know is ErrCronRunNotFound.
	if _, err := s.CronOutput(ctx, "shop", j.ID, "../x"); !errors.Is(err, ErrCronRunNotFound) || len(ag.outputs) != 1 {
		t.Fatalf("malformed run: %v %v", err, ag.outputs)
	}

	if _, err := s.CronOutput(ctx, "shop", j.ID, "ffffffffffffffffffffffffffffffff"); !errors.Is(err, ErrCronRunNotFound) {
		t.Fatalf("unknown run: %v", err)
	}

	if runs, err := s.CronRuns(ctx, "shop", j.ID); err != nil || runs.Runs == nil {
		t.Fatalf("runs %+v %v", runs, err)
	}

	if _, err := s.CronRuns(ctx, "shop", j.ID+99); !errors.Is(err, ErrCronNotFound) {
		t.Fatalf("runs of unknown job: %v", err)
	}

	if err := s.DeleteCronJob(ctx, 1, "shop", j.ID); err != nil || len(ag.applied["shop"]) != 0 {
		t.Fatalf("delete %v %+v", err, ag.applied)
	}

	// The limit per site.
	for range cron.MaxJobsPerSite {
		if _, err := s.CreateCronJob(ctx, 1, "shop", in); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.CreateCronJob(ctx, 1, "shop", in); !errors.Is(err, ErrCronLimit) {
		t.Fatalf("limit: %v", err)
	}

	// Sync sends every site's list again.
	ag.applied = map[string][]agentapi.CronJob{}
	if err := s.SyncCron(ctx); err != nil || len(ag.applied["shop"]) != cron.MaxJobsPerSite {
		t.Fatalf("sync %v %d", err, len(ag.applied["shop"]))
	}

	// The audit log never holds the command.
	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE detail LIKE ?`, "%wp-cron%", &n); err != nil || n != 0 {
		t.Fatalf("command in audit log: %d %v", n, err)
	}
}

// Runs that started before a job was created belong to a deleted job that
// had the same id, and so the same unit name: they are not the new job's.
func TestCronRunsOfOlderJobHidden(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	ag := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(ag)

	j, err := s.CreateCronJob(ctx, 1, "shop", CronInput{Schedule: "@hourly", Command: "php new.php"})
	if err != nil {
		t.Fatal(err)
	}

	created := j.CreatedAt.Unix()
	us := func(sec int64) int64 { return sec * 1_000_000 }
	exit := 1

	ag.history = []agentapi.CronRunEntry{ // newest first
		{Invocation: "33333333333333333333333333333333", Start: us(created + 60)},
		{Invocation: "22222222222222222222222222222222", Start: us(created)},
		{Invocation: "11111111111111111111111111111111", Start: us(created) - 1, End: us(created), Result: "exit-code", ExitStatus: &exit},
		{Invocation: "00000000000000000000000000000000", Start: us(created - 3600)},
	}

	runs, err := s.CronRuns(ctx, "shop", j.ID)
	if err != nil || len(runs.Runs) != 2 || runs.Runs[0].Invocation[0] != '3' || runs.Runs[1].Invocation[0] != '2' {
		t.Fatalf("runs %+v %v", runs, err)
	}

	// Only older runs: an empty list, not null.
	ag.history = ag.history[2:]

	if runs, err := s.CronRuns(ctx, "shop", j.ID); err != nil || runs.Runs == nil || len(runs.Runs) != 0 {
		t.Fatalf("only older runs %+v %v", runs, err)
	}

	// The last run that systemd reports from before the job is cleared;
	// the job's own last run and the next run stay.
	ag.status = []agentapi.CronJobStatus{
		{ID: j.ID, Result: "exit-code", ExitStatus: &exit, LastStart: created - 10, LastEnd: created - 5, Next: created + 3600},
	}

	st, err := s.CronStatus(ctx, "shop")
	if err != nil || len(st.Jobs) != 1 {
		t.Fatalf("status %+v %v", st, err)
	}

	if got := st.Jobs[0]; got.LastStart != 0 || got.LastEnd != 0 || got.Result != "" || got.ExitStatus != nil || got.Next != created+3600 {
		t.Fatalf("older last run kept %+v", got)
	}

	ag.status[0].LastStart, ag.status[0].LastEnd = created+1, created+2

	if st, err := s.CronStatus(ctx, "shop"); err != nil || st.Jobs[0].LastStart != created+1 || st.Jobs[0].Result != "exit-code" {
		t.Fatalf("own last run %+v %v", st, err)
	}

	// A failing agent is reported as before.
	ag.fail = errDown

	if _, err := s.CronRuns(ctx, "shop", j.ID); !errors.Is(err, errDown) {
		t.Fatalf("runs with agent down: %v", err)
	}

	if _, err := s.CronStatus(ctx, "shop"); !errors.Is(err, errDown) {
		t.Fatalf("status with agent down: %v", err)
	}
}
