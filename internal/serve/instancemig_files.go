// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/store"
)

// InstanceFiles is the agent's side of copying the sites from the old
// server (ADR-0094): one job per site mirrors the whole home but its SSH
// keys, dumps the site's databases and reads their users' password hashes;
// then the users get the hashes and the dumps are loaded.
type InstanceFiles interface {
	StartCopy(ctx context.Context, req agentapi.InstanceFilesRequest) (agentapi.CloudPanelImport, error)
	// Copies returns the kept copies newest first.
	Copies(ctx context.Context) ([]agentapi.CloudPanelImport, error)
	// AdoptUsers gives the site's database users the hashes its newest
	// copy read; CodeNotFound when none wait.
	AdoptUsers(ctx context.Context, site string) error
	// LoadDump replaces database with a dump below the site's home, as
	// the database's owner (ADR-0030); DumpJob reports how it goes.
	LoadDump(ctx context.Context, database, path string) (agentapi.DBJob, error)
	DumpJob(ctx context.Context, id string) (agentapi.DBJob, error)
}

// RPCInstanceFiles is InstanceFiles over the agent socket.
type RPCInstanceFiles struct{ C *agentrpc.Client }

// StartCopy implements InstanceFiles.
func (f RPCInstanceFiles) StartCopy(ctx context.Context, req agentapi.InstanceFilesRequest) (agentapi.CloudPanelImport, error) {
	return agentapi.InstanceFilesStart.Call(ctx, f.C, req)
}

// Copies implements InstanceFiles.
func (f RPCInstanceFiles) Copies(ctx context.Context) ([]agentapi.CloudPanelImport, error) {
	r, err := agentapi.InstanceFilesList.Call(ctx, f.C, agentapi.InstanceFilesListRequest{})

	return r.Copies, err
}

// AdoptUsers implements InstanceFiles.
func (f RPCInstanceFiles) AdoptUsers(ctx context.Context, site string) error {
	_, err := agentapi.InstanceDBAdopt.Call(ctx, f.C, agentapi.InstanceDBAdoptRequest{Site: site})

	return err
}

// LoadDump implements InstanceFiles.
func (f RPCInstanceFiles) LoadDump(ctx context.Context, database, path string) (agentapi.DBJob, error) {
	return agentapi.DBImport.Call(ctx, f.C, agentapi.DBDumpRequest{Database: database, Path: path, AsOwner: true, Replace: true})
}

// DumpJob implements InstanceFiles.
func (f RPCInstanceFiles) DumpJob(ctx context.Context, id string) (agentapi.DBJob, error) {
	return agentapi.DBJobStatus.Call(ctx, f.C, agentapi.DBJobRequest{ID: id})
}

// instanceFilesActive is how many copies the panel keeps started at once;
// the agent's jobs run as many of them side by side as the old server's
// source allows (ADR-0026 Addendum 2) and queue the rest.
const instanceFilesActive = 4

// maxNamedFailures bounds the sites a failed copy step names.
const maxNamedFailures = 10

// siteCopy is one site of the copy step: where its home is on the old
// server, what of it is copied, and how far this run got.
type siteCopy struct {
	site, home string
	databases  []string
	users      []agentapi.InstanceDBUser

	started bool   // a copy was started in this run
	copyID  string // the finished copy being loaded
	loads   []string
	done    bool
	failed  string
}

func (s *siteCopy) fail(why string) {
	s.failed = cmpOr(why, "the copy failed")
}

// copyFiles copies every site the old server's manifest names once: its
// home and databases, then gives its database users their hashes and
// loads the dumps, and waits for all of it. A site with a finished copy is
// not copied again, but its users and dumps are taken again; one whose
// copy failed is tried once more per run.
func (m RPCInstanceMigration) copyFiles(ctx context.Context, progress hosting.MaterializeProgress) error {
	_, err := m.copySites(ctx, progress, nil, time.Time{})

	return err
}

// copySites is copyFiles for the sites only names, all when nil; a copy
// created before since does not count, so each of them is copied anew
// (the final sync). It returns the sites with their outcome.
func (m RPCInstanceMigration) copySites(ctx context.Context, progress hosting.MaterializeProgress, only map[string]bool, since time.Time) ([]*siteCopy, error) {
	plan, err := m.copyPlan(ctx)
	if err != nil {
		return nil, err
	}

	sites := plan
	if only != nil {
		sites = []*siteCopy{}

		for _, s := range plan {
			if only[s.site] {
				sites = append(sites, s)
			}
		}
	}

	last := ""

	for {
		copies, err := m.Files.Copies(ctx)
		if err != nil {
			return sites, err
		}

		newest := map[string]agentapi.CloudPanelImport{}

		for _, c := range copies {
			if _, ok := newest[c.Site]; c.Home && !ok && !c.Created.Before(since) {
				newest[c.Site] = c
			}
		}

		done, active := 0, 0
		todo := []*siteCopy{}

		for _, s := range sites {
			if s.done || s.failed != "" {
				done += btoi(s.done)

				continue
			}

			c, ok := newest[s.site]

			switch {
			case ok && c.State == agentapi.ImportDone:
				m.finishCopy(ctx, s, c)

				done += btoi(s.done)
				active += btoi(!s.done && s.failed == "")
			case ok && (c.State == agentapi.ImportQueued || c.State == agentapi.ImportRunning):
				active++
			case s.started:
				s.fail(c.Error)
			default:
				todo = append(todo, s)
			}
		}

		for len(todo) > 0 && active < instanceFilesActive {
			s := todo[0]
			todo = todo[1:]
			s.started = true

			req := agentapi.InstanceFilesRequest{Site: s.site, Home: s.home, Databases: s.databases, Users: s.users}
			if _, err := m.Files.StartCopy(ctx, req); err != nil {
				s.fail(err.Error())

				continue
			}

			last = s.site
			active++
		}

		progress(done, len(sites), last)

		if active == 0 {
			return sites, copyFailures(sites)
		}

		select {
		case <-ctx.Done():
			return sites, ctx.Err()
		case <-time.After(m.Runner.poll()):
		}
	}
}

// finishCopy takes a finished copy further: the users get their hashes,
// the dumps are loaded, and the site is done once the loads are.
func (m RPCInstanceMigration) finishCopy(ctx context.Context, s *siteCopy, c agentapi.CloudPanelImport) {
	if s.copyID != c.ID {
		s.copyID, s.loads = c.ID, nil

		if len(c.Dumps) != len(c.Databases) {
			s.fail("the copy wrote no dump for some databases")

			return
		}

		if err := m.Files.AdoptUsers(ctx, s.site); err != nil && !isAgentCode(err, agentrpc.CodeNotFound) {
			s.fail("database users: " + err.Error())

			return
		}

		for i, d := range c.Databases {
			j, err := m.Files.LoadDump(ctx, d.To, c.Dumps[i])
			if err != nil {
				s.fail("load " + d.To + ": " + err.Error())

				return
			}

			s.loads = append(s.loads, j.ID)
		}
	}

	for _, id := range s.loads {
		j, err := m.Files.DumpJob(ctx, id)
		if err != nil {
			s.fail("load: " + err.Error())

			return
		}

		switch j.State {
		case agentapi.JobRunning:
			return
		case agentapi.JobFailed:
			s.fail("load " + j.Database + ": " + cmpOr(j.Error, "failed"))

			return
		}
	}

	s.done = true
}

func btoi(b bool) int {
	if b {
		return 1
	}

	return 0
}

func copyFailures(sites []*siteCopy) error {
	var failed []string

	why := ""

	for _, s := range sites {
		if s.failed == "" {
			continue
		}

		failed = append(failed, s.site)

		if why == "" {
			why = s.site + ": " + s.failed
		}
	}

	if len(failed) == 0 {
		return nil
	}

	named := failed
	if len(named) > maxNamedFailures {
		named = named[:maxNamedFailures]
	}

	return fmt.Errorf("%d of %d sites were not copied (%s); first reason: %s", len(failed), len(sites), strings.Join(named, ", "), why)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// copyPlan reads the old server's manifest, kept after the import, for
// the sites with a home there, in the manifest's order, and adds each
// site's databases on this server's MariaDB with their users.
func (m RPCInstanceMigration) copyPlan(ctx context.Context) ([]*siteCopy, error) {
	raw, err := statefile.Read(m.ImportDir, instancemig.ManifestFile, uint32(os.Geteuid()), instancemig.MaxManifestSize) //nolint:gosec // uids fit in uint32
	if err != nil {
		return nil, fmt.Errorf("the old server's manifest: %w", err)
	}

	man, err := instancemig.ParseManifest(raw)
	if err != nil {
		return nil, err
	}

	out := []*siteCopy{}

	for _, s := range man.Sites {
		if s.Home == "" {
			continue
		}

		c := &siteCopy{site: s.Name, home: s.Home, databases: []string{}, users: []agentapi.InstanceDBUser{}}

		dbs, err := m.Panel.Databases(ctx, s.Name)
		if err != nil {
			return nil, err
		}

		for _, d := range dbs {
			if d.Server != "" && d.Server != store.LocalDBServer {
				continue
			}

			c.databases = append(c.databases, d.Name)

			for _, u := range d.Users {
				c.users = append(c.users, agentapi.InstanceDBUser{User: u, Database: d.Name})
			}
		}

		out = append(out, c)
	}

	return out, nil
}
