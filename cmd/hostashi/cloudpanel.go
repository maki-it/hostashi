// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/scan"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpscan"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/store"
)

// cloudpanelCmd runs "hostashi cloudpanel scan" (ADR-0017). It is meant to
// run as root on the old CloudPanel server, or on a read-only copy of its
// disk, and only reads.
func cloudpanelCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "scan" { //nolint:gosec // G602 false positive: len(args) == 0 is checked first
		fmt.Fprint(stderr, usage)

		return 2
	}

	fs := flag.NewFlagSet("cloudpanel scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "/", "directory that stands for / of the old server (read-only)")
	asJSON := fs.Bool("json", false, "print the full report as JSON")
	full := fs.Bool("full", false, "keep custom nginx snippets and cron commands verbatim; they may contain passwords or tokens, so treat the output as secret")
	strict := fs.Bool("strict", true, "refuse config files that are not root-owned or are writable by others")
	noUsage := fs.Bool("no-usage", false, "do not measure each site's home (reads every directory below it)")

	//nolint:gosec // G602 false positive: args is not empty, checked above
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return 2
	}

	rep, err := scan.Run(scan.Options{Root: *root, RequireRootOwned: *strict, SkipUsage: *noUsage})
	if err != nil {
		fmt.Fprintln(stderr, "hostashi cloudpanel scan:", err)

		return 1
	}

	if !*full {
		rep.Redact()
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")

		if err := enc.Encode(rep); err != nil {
			fmt.Fprintln(stderr, "hostashi cloudpanel scan:", err)

			return 1
		}

		return 0
	}

	printScan(stdout, rep)

	return 0
}

func printScan(w io.Writer, rep *scan.Report) {
	fmt.Fprintf(w, "%-32s %-8s %-10s %9s %s\n", "SITE", "STATUS", "TYPE", "HOME", "FINDINGS")

	for _, s := range rep.Sites {
		fmt.Fprintf(w, "%-32s %-8s %-10s %9s %s\n", s.Name, s.Status, s.Type, homeSize(s.Usage), findingCodes(s.Findings))
	}

	sm := rep.Summary
	fmt.Fprintf(w, "\n%d sites: %d clean, %d review, %d blocked; adoptable %.0f %%\n",
		sm.Sites, sm.Clean, sm.Review, sm.Blocked, sm.AdoptablePc)

	for _, list := range [][]scan.Finding{rep.Global, rep.Ignored, rep.Orphans} {
		for _, f := range list {
			fmt.Fprintf(w, "  [%s] %s: %s (%s)\n", f.Severity, f.Code, f.Msg, f.Source)
		}
	}
}

// homeSize prints a measured home in MiB or GiB, "-" if not measured.
func homeSize(u *scan.Usage) string {
	switch {
	case u == nil:
		return "-"
	case u.Bytes >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(u.Bytes)/(1<<30))
	default:
		return fmt.Sprintf("%.0f MiB", float64(u.Bytes)/(1<<20))
	}
}

// findingCodes lists the distinct codes of all findings above info level.
func findingCodes(fs []scan.Finding) string {
	var out []string

	for _, f := range fs {
		if f.Severity != scan.SevInfo && !slices.Contains(out, f.Code) {
			out = append(out, f.Code)
		}
	}

	slices.Sort(out)

	return strings.Join(out, ", ")
}

// cloudpanelImportRun is hostashi cloudpanel import-run ID (ADR-0026).
func cloudpanelImportRun(ctx context.Context, stateDir, id string, log *slog.Logger) error {
	dir := filepath.Join(stateDir, "cloudpanel")

	return cpimport.RunOnce(ctx, cpimport.RunConfig{
		Dir: filepath.Join(dir, "imports"), StateDir: stateDir, Source: &cpsource.Source{Dir: dir}, Log: log,
	}, id)
}

// cloudpanelScanRun is hostashi cloudpanel scan-run ID (ADR-0026
// Addendum 1).
func cloudpanelScanRun(ctx context.Context, stateDir, id string, log *slog.Logger) error {
	dir := filepath.Join(stateDir, "cloudpanel")

	return cpscan.RunOnce(ctx, cpscan.RunConfig{Dir: filepath.Join(dir, "scans"), Source: &cpsource.Source{Dir: dir}, Log: log}, id)
}

// instanceImportRun is hostashi instance import-run (ADR-0094).
func instanceImportRun(ctx context.Context, stateDir string, log *slog.Logger) error {
	schema, err := store.SchemaVersion()
	if err != nil {
		return err
	}

	return instancemig.RunImport(ctx, instancemig.ImportConfig{
		Dir: filepath.Join(stateDir, "instance-import"), Out: agentapi.InstanceImportDir, KeyPath: secrets.DefaultKeyPath,
		Source:  &cpsource.Source{Dir: filepath.Join(stateDir, "instance-source"), Comment: "hostashi-migrate"},
		Version: version, Schema: schema, Log: log,
	})
}

// instanceFilesRun is hostashi instance files-run ID (ADR-0094): one copy
// of a site's home from the old server, the CloudPanel import's job with
// the instance migration's source and records.
func instanceFilesRun(ctx context.Context, stateDir, id string, log *slog.Logger) error {
	return cpimport.RunOnce(ctx, cpimport.RunConfig{
		Dir: filepath.Join(stateDir, "instance-files"), StateDir: stateDir,
		Source: &cpsource.Source{Dir: filepath.Join(stateDir, "instance-source"), Comment: "hostashi-migrate"}, Log: log,
	}, id)
}

// exitRecordedFailure is the exit status of a scan or import job whose
// failure is written to its record, for example a refused host key or a
// wrong password on the old server. The panel shows that record; the units
// count the status as success (SuccessExitStatus=), so an expected failure
// does not leave hostashi-cpscan@ or hostashi-import@ "failed" for
// monitoring. A crash or a timeout still does.
const exitRecordedFailure = 3

// recordedFailure reports whether err is a job failure that is already in
// the job's record.
func recordedFailure(err error) bool {
	return errors.Is(err, cpscan.ErrFailed) || errors.Is(err, cpimport.ErrFailed) || errors.Is(err, instancemig.ErrFailed)
}

// printJSON prints the answer of an agent call, indented.
func printJSON[T any](out io.Writer) func(T, error) error {
	return func(v T, err error) error {
		if err != nil {
			return err
		}

		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")

		return enc.Encode(v)
	}
}

// dbMaps reads OLD[:NEW] arguments; NEW defaults to the old name.
func dbMaps(args []string) []agentapi.CloudPanelDBMap {
	out := make([]agentapi.CloudPanelDBMap, 0, len(args))

	for _, a := range args {
		from, to, ok := strings.Cut(a, ":")
		if !ok {
			to = from
		}

		out = append(out, agentapi.CloudPanelDBMap{From: from, To: to})
	}

	return out
}
