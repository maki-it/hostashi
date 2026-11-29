// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// RewriteSteps are the WP-CLI calls that move a WordPress from the domain
// from to the address url after a domain change (ADR-0080 part 6): the
// same search-replace as a staging clone (Replacements), then the cache
// flush. Plugins and themes stay off; guid keeps the old addresses, as
// WordPress wants.
func RewriteSteps(path, from, url string) []Step {
	scheme, host, _ := agentapi.ParseWPCloneURL(url)
	p := "--path=" + path

	var steps []Step

	for _, r := range Replacements(scheme, host, []string{from}) {
		steps = append(steps, Step{Args: []string{
			"search-replace", r.Old, r.New, p, "--all-tables-with-prefix", "--skip-columns=guid",
			"--skip-plugins", "--skip-themes", "--report-changed-only",
		}})
	}

	return append(steps, Step{Args: wp(path, "cache", "flush")})
}

// rewrite dumps the database, then rewrites the addresses. The dump is
// reported like an update's, so the panel can name it after a failure;
// the overview is read again at the end.
func (r *Runner) rewrite(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	dump, err := r.dump(ctx, run, j)
	if err != nil {
		return err
	}

	line, err := json.Marshal(agentapi.WPUpdateResult{Dump: dump, Items: []agentapi.WPUpdateItem{}})
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	fmt.Fprintf(out, "%s%s\n", UpdateMarker, line)
	fmt.Fprintf(out, "Rewriting %s to %s (dump %s)\n", j.From, j.URL, dump)

	for _, s := range RewriteSteps(j.Path, j.From, j.URL) {
		if _, err := run(ctx, s); err != nil {
			return err
		}
	}

	if err := inspect(ctx, run, j.Path, out); err != nil {
		fmt.Fprintf(out, "The overview could not be read again: %v\n", err)
	}

	return nil
}
