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
)

// InstanceFiles copies the sites' homes from the old server (ADR-0094):
// one agent job per site, which mirrors the whole home but its SSH keys.
type InstanceFiles interface {
	StartCopy(ctx context.Context, site, home string) (agentapi.CloudPanelImport, error)
	// Copies returns the kept copies newest first.
	Copies(ctx context.Context) ([]agentapi.CloudPanelImport, error)
}

// RPCInstanceFiles is InstanceFiles over the agent socket.
type RPCInstanceFiles struct{ C *agentrpc.Client }

// StartCopy implements InstanceFiles.
func (f RPCInstanceFiles) StartCopy(ctx context.Context, site, home string) (agentapi.CloudPanelImport, error) {
	return agentapi.InstanceFilesStart.Call(ctx, f.C, agentapi.InstanceFilesRequest{Site: site, Home: home})
}

// Copies implements InstanceFiles.
func (f RPCInstanceFiles) Copies(ctx context.Context) ([]agentapi.CloudPanelImport, error) {
	r, err := agentapi.InstanceFilesList.Call(ctx, f.C, agentapi.InstanceFilesListRequest{})

	return r.Copies, err
}

// instanceFilesActive is how many copies the panel keeps started at once;
// the agent's jobs run as many of them side by side as the old server's
// source allows (ADR-0026 Addendum 2) and queue the rest.
const instanceFilesActive = 4

// maxNamedFailures bounds the sites a failed copy step names.
const maxNamedFailures = 10

type siteHome struct{ site, home string }

// copyFiles copies the home of every site the old server's manifest names
// once and waits for the copies. A site with a finished copy is not copied
// again; one whose copy failed is tried once more per run.
func (m RPCInstanceMigration) copyFiles(ctx context.Context, progress hosting.MaterializeProgress) error {
	homes, err := m.manifestHomes()
	if err != nil {
		return err
	}

	tried := map[string]string{} // site → why its start failed, "" when it started
	last := ""

	for {
		copies, err := m.Files.Copies(ctx)
		if err != nil {
			return err
		}

		newest := map[string]agentapi.CloudPanelImport{}

		for _, c := range copies {
			if _, ok := newest[c.Site]; c.Home && !ok {
				newest[c.Site] = c
			}
		}

		done, active, todo, failed := 0, 0, []siteHome{}, []string{}
		why := ""

		for _, h := range homes {
			c, ok := newest[h.site]

			switch {
			case ok && c.State == agentapi.ImportDone:
				done++
			case ok && (c.State == agentapi.ImportQueued || c.State == agentapi.ImportRunning):
				active++
			default:
				reason, again := tried[h.site]
				if !again {
					todo = append(todo, h)

					continue
				}

				failed = append(failed, h.site)

				if why == "" {
					why = h.site + ": " + cmpOr(reason, c.Error)
				}
			}
		}

		for len(todo) > 0 && active < instanceFilesActive {
			h := todo[0]
			todo = todo[1:]

			if _, err := m.Files.StartCopy(ctx, h.site, h.home); err != nil {
				tried[h.site] = err.Error()
				failed = append(failed, h.site)

				if why == "" {
					why = h.site + ": " + err.Error()
				}

				continue
			}

			tried[h.site], last = "", h.site
			active++
		}

		progress(done, len(homes), last)

		if active == 0 {
			return copyFailures(failed, len(homes), why)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.Runner.poll()):
		}
	}
}

func copyFailures(failed []string, total int, why string) error {
	if len(failed) == 0 {
		return nil
	}

	named := failed
	if len(named) > maxNamedFailures {
		named = named[:maxNamedFailures]
	}

	return fmt.Errorf("%d of %d sites were not copied (%s); first reason: %s", len(failed), total, strings.Join(named, ", "), why)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	if b != "" {
		return b
	}

	return "the copy failed"
}

// manifestHomes reads the old server's manifest, kept after the import,
// and returns the sites with a home there, in the manifest's order.
func (m RPCInstanceMigration) manifestHomes() ([]siteHome, error) {
	raw, err := statefile.Read(m.ImportDir, instancemig.ManifestFile, uint32(os.Geteuid()), instancemig.MaxManifestSize) //nolint:gosec // uids fit in uint32
	if err != nil {
		return nil, fmt.Errorf("the old server's manifest: %w", err)
	}

	man, err := instancemig.ParseManifest(raw)
	if err != nil {
		return nil, err
	}

	out := []siteHome{}

	for _, s := range man.Sites {
		if s.Home != "" {
			out = append(out, siteHome{site: s.Name, home: s.Home})
		}
	}

	return out, nil
}
