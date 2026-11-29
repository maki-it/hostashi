// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Management tasks on an installed WordPress (ADR-0080). They run in the
// same runner and with the same checks as the install, but need no
// password: WP-CLI reads the database from the site's wp-config.php.

// Task kinds.
const (
	// TaskInspect reads the overview (ADR-0080 part 1).
	TaskInspect = "inspect"
)

// OverviewMarker starts the last line of a successful inspect run; the
// rest of the line is the overview as JSON.
const OverviewMarker = "wordpress overview: "

// MaxOverviewLine bounds that line, so a reader can stop early.
const MaxOverviewLine = 512 << 10

// TaskJob is one management task.
type TaskJob struct {
	Kind string `json:"kind"`
	PHP  string `json:"php"`
	Path string `json:"path"`
	Home string `json:"home"`
}

// Validate checks the job.
func (j TaskJob) Validate() error {
	if j.Kind != TaskInspect {
		return fmt.Errorf("wpcli: unknown task %q", j.Kind)
	}

	if err := agentapi.ValidatePHPVersion(j.PHP); err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	for _, p := range []string{j.Path, j.Home} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || strings.ContainsAny(p, "\n\x00") {
			return fmt.Errorf("wpcli: invalid path %q", p)
		}
	}

	if !strings.HasPrefix(j.Path+"/", j.Home+"/") {
		return errors.New("wpcli: the document root is outside the home")
	}

	return nil
}

// InspectSteps are the four read-only WP-CLI calls of an overview. They
// skip the site's plugins and themes, so a broken plugin cannot stop
// them; update checks then miss what a plugin adds to them (some paid
// plugins update through their own servers).
func InspectSteps(path string) []Step {
	p := "--path=" + path
	skip := []string{"--skip-plugins", "--skip-themes"}
	fields := "--fields=name,title,status,version,update,update_version,auto_update"

	return []Step{
		{Args: append([]string{"core", "version", p}, skip...), Capture: true, Quiet: true},
		{Args: append([]string{"core", "check-update", p, "--format=json"}, skip...), Capture: true, Quiet: true},
		{Args: append([]string{"plugin", "list", p, "--format=json", fields}, skip...), Capture: true, Quiet: true},
		{Args: append([]string{"theme", "list", p, "--format=json", fields}, skip...), Capture: true, Quiet: true},
	}
}

// RunTask runs a management task.
func (r *Runner) RunTask(ctx context.Context, j TaskJob) error {
	if r.Euid == 0 {
		return ErrRoot
	}

	if err := j.Validate(); err != nil {
		return err
	}

	if filepath.Clean(r.Phar) != r.Phar || !strings.HasPrefix(r.Phar, PharDir+"/") || filepath.Base(r.Phar) != "wp-cli.phar" {
		return fmt.Errorf("wpcli: the phar %q is not below %s", r.Phar, PharDir)
	}

	out := r.Out
	if out == nil {
		out = io.Discard
	}

	run := r.stepper(j.PHP, j.Home, out)

	var got [4][]byte

	for i, s := range InspectSteps(j.Path) {
		b, err := run(ctx, s)
		if err != nil {
			return err
		}

		got[i] = []byte(b)
	}

	o, err := agentapi.ParseWPOverview(got[0], got[1], got[2], got[3])
	if err != nil {
		return err
	}

	line, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	if len(line) > MaxOverviewLine-len(OverviewMarker)-1 {
		return errors.New("wpcli: the overview is too large")
	}

	fmt.Fprintf(out, "WordPress %s, %d plugins, %d themes, %d updates\n", o.Version, len(o.Plugins), len(o.Themes), o.Updates())
	fmt.Fprintf(out, "%s%s\n", OverviewMarker, line)

	return nil
}

// ParseOverviewLog reads the overview from the log of an inspect run: the
// last line that starts with OverviewMarker. The values are checked again
// (ParseWPOverview's bounds), because the site user can write anything
// into that log through its own WordPress.
func ParseOverviewLog(r io.Reader) (agentapi.WPOverview, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), MaxOverviewLine)

	var last []byte

	for sc.Scan() {
		if b, ok := bytes.CutPrefix(sc.Bytes(), []byte(OverviewMarker)); ok {
			last = append(last[:0], b...)
		}
	}

	if err := sc.Err(); err != nil {
		return agentapi.WPOverview{}, fmt.Errorf("wpcli: overview: %w", err)
	}

	if last == nil {
		return agentapi.WPOverview{}, errors.New("wpcli: the run left no overview")
	}

	var o agentapi.WPOverview
	if err := json.Unmarshal(last, &o); err != nil {
		return agentapi.WPOverview{}, fmt.Errorf("wpcli: overview: %w", err)
	}

	return o.Checked(), nil
}
