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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Management tasks on an installed WordPress (ADR-0080). They run in the
// same runner and with the same checks as the install, but need no
// password: WP-CLI reads the database from the site's wp-config.php.

// Task kinds.
const (
	// TaskInspect reads the overview (ADR-0080 part 1).
	TaskInspect = "inspect"
	// TaskUpdate dumps the database, then updates core, plugins and
	// themes (ADR-0080 part 2).
	TaskUpdate = "update"
	// TaskRestore reads one of the update dumps back into the database.
	TaskRestore = "restore"
	// TaskAutoUpdates turns WordPress's auto-updates of plugins or
	// themes on or off.
	TaskAutoUpdates = "auto-updates"
	// TaskCronOn and TaskCronOff set or delete DISABLE_WP_CRON in
	// wp-config.php (ADR-0080 part 3); the panel's cron job follows.
	TaskCronOn  = "cron-on"
	TaskCronOff = "cron-off"
	// TaskPurgeOn and TaskPurgeOff put the must-use plugin that signals
	// page cache purges into the document root, or remove it.
	TaskPurgeOn  = "purge-on"
	TaskPurgeOff = "purge-off"
	// TaskObjectCacheOn and TaskObjectCacheOff connect WordPress to the
	// site's object cache through "Redis Object Cache", or disconnect it
	// (ADR-0080 part 5).
	TaskObjectCacheOn  = "objectcache-on"
	TaskObjectCacheOff = "objectcache-off"
	// TaskRewrite dumps the database and rewrites the addresses of the
	// old primary domain to the new one (ADR-0080 part 6).
	TaskRewrite = "rewrite"
)

// UpdateMarker starts the line with the result of an update run; the
// rest of the line is an agentapi.WPUpdateResult as JSON.
const UpdateMarker = "wordpress update: "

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
	// Core, Plugins and Themes are what an update updates: slugs, or
	// agentapi.WPUpdateAll alone.
	Core    bool     `json:"core,omitempty"`
	Plugins []string `json:"plugins,omitempty"`
	Themes  []string `json:"themes,omitempty"`
	// Dump is the dump a restore reads, a name in agentapi.WPDumpDir.
	Dump string `json:"dump,omitempty"`
	// Enable turns the auto-updates of Plugins and Themes on, else off.
	Enable bool `json:"enable,omitempty"`
	// Socket and Prefix are the site's cache socket and key prefix
	// (TaskObjectCacheOn).
	Socket string `json:"socket,omitempty"`
	Prefix string `json:"prefix,omitempty"`
	// From and URL are the old primary domain and the site's new address
	// (TaskRewrite).
	From string `json:"from,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Validate checks the job.
func (j TaskJob) Validate() error {
	switch j.Kind {
	case TaskInspect:
	case TaskUpdate:
		if !j.Core && len(j.Plugins) == 0 && len(j.Themes) == 0 {
			return errors.New("wpcli: the update names nothing to update")
		}

		for _, l := range [][]string{j.Plugins, j.Themes} {
			if err := agentapi.ValidateWPUpdateList(l); err != nil {
				return fmt.Errorf("wpcli: %w", err)
			}
		}
	case TaskRestore:
		if err := agentapi.ValidateWPDumpName(j.Dump); err != nil {
			return fmt.Errorf("wpcli: %w", err)
		}
	case TaskCronOn, TaskCronOff, TaskPurgeOn, TaskPurgeOff, TaskObjectCacheOff:
		if j.Core || len(j.Plugins)+len(j.Themes) > 0 || j.Dump != "" || j.Enable {
			return errors.New("wpcli: a switch names nothing else")
		}
	case TaskObjectCacheOn:
		if j.Core || len(j.Plugins)+len(j.Themes) > 0 || j.Dump != "" || j.Enable {
			return errors.New("wpcli: a switch names nothing else")
		}

		if err := agentapi.ValidateSiteUser(j.Prefix); err != nil {
			return fmt.Errorf("wpcli: prefix: %w", err)
		}

		if !filepath.IsAbs(j.Socket) || filepath.Clean(j.Socket) != j.Socket || filepath.Base(j.Socket) != "valkey.sock" ||
			strings.ContainsAny(j.Socket, "'\"\\$\n\x00 ") {
			return fmt.Errorf("wpcli: invalid socket %q", j.Socket)
		}
	case TaskRewrite:
		if j.Core || len(j.Plugins)+len(j.Themes) > 0 || j.Dump != "" || j.Enable {
			return errors.New("wpcli: a rewrite names nothing else")
		}

		if err := agentapi.ValidateWPRewrite(j.From, j.URL); err != nil {
			return fmt.Errorf("wpcli: %w", err)
		}
	case TaskAutoUpdates:
		if j.Core || len(j.Plugins)+len(j.Themes) == 0 {
			return errors.New("wpcli: auto-updates name plugins or themes")
		}

		for _, l := range [][]string{j.Plugins, j.Themes} {
			if err := agentapi.ValidateWPSlugList(l); err != nil {
				return fmt.Errorf("wpcli: %w", err)
			}
		}
	default:
		return fmt.Errorf("wpcli: unknown task %q", j.Kind)
	}

	if j.Kind != TaskObjectCacheOn && (j.Socket != "" || j.Prefix != "") {
		return errors.New("wpcli: only connecting the object cache names a socket")
	}

	if j.Kind != TaskRewrite && (j.From != "" || j.URL != "") {
		return errors.New("wpcli: only a rewrite names addresses")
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

	switch j.Kind {
	case TaskUpdate:
		return r.update(ctx, run, j, out)
	case TaskRestore:
		return r.restore(ctx, run, j, out)
	case TaskAutoUpdates:
		return autoUpdates(ctx, run, j, out)
	case TaskCronOn, TaskCronOff:
		return cronSwitch(ctx, run, j, out)
	case TaskPurgeOn, TaskPurgeOff:
		return purgePlugin(j)
	case TaskObjectCacheOn, TaskObjectCacheOff:
		return objectCache(ctx, run, j, out)
	case TaskRewrite:
		return r.rewrite(ctx, run, j, out)
	}

	return inspect(ctx, run, j.Path, out)
}

type stepFunc = func(ctx context.Context, s Step) (string, error)

// skip keeps the site's plugins and themes from loading: a broken one
// cannot stop a task, and none of them sees it.
var skip = []string{"--skip-plugins", "--skip-themes"}

// wp builds a step's arguments with --path and the skip options.
func wp(path string, args ...string) []string {
	return slices.Concat(args, []string{"--path=" + path}, skip)
}

// inspect reads the overview and writes it to the log.
func inspect(ctx context.Context, run stepFunc, path string, out io.Writer) error {
	var got [4][]byte

	for i, s := range InspectSteps(path) {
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

// update dumps the database, keeps the newest dumps, then updates what
// the job names. A failing item does not stop the others; the task fails
// at the end when any did. The overview is read again at the end.
func (r *Runner) update(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	dump, err := r.dump(ctx, run, j)
	if err != nil {
		return err
	}

	res := agentapi.WPUpdateResult{Dump: dump, Items: []agentapi.WPUpdateItem{}}

	if j.Core {
		res.Items = append(res.Items, updateCore(ctx, run, j))
	}

	for _, l := range []struct {
		kind  string
		slugs []string
	}{{agentapi.WPItemPlugin, j.Plugins}, {agentapi.WPItemTheme, j.Themes}} {
		if len(l.slugs) > 0 {
			res.Items = append(res.Items, updateItems(ctx, run, j, l.kind, l.slugs)...)
		}
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "cache", "flush")}); err != nil {
		fmt.Fprintf(out, "The object cache could not be flushed: %v\n", err)
	}

	line, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("wpcli: %w", err)
	}

	fmt.Fprintf(out, "%s%s\n", UpdateMarker, line)

	if err := inspect(ctx, run, j.Path, out); err != nil {
		fmt.Fprintf(out, "The overview could not be read again: %v\n", err)
	}

	if n := res.Failed(); n > 0 {
		return fmt.Errorf("wpcli: %d of %d updates failed", n, len(res.Items))
	}

	return nil
}

// updateCore updates WordPress and its database.
func updateCore(ctx context.Context, run stepFunc, j TaskJob) agentapi.WPUpdateItem {
	it := agentapi.WPUpdateItem{Kind: agentapi.WPItemCore, Name: "wordpress"}
	version := func() string {
		v, err := run(ctx, Step{Args: wp(j.Path, "core", "version"), Capture: true, Quiet: true})
		if v = strings.TrimSpace(v); err != nil || !agentapi.ValidWPVersion(v) {
			return ""
		}

		return v
	}

	it.OldVersion = version()

	for _, args := range [][]string{{"core", "update"}, {"core", "update-db"}} {
		if b, err := run(ctx, Step{Args: wp(j.Path, args...), Capture: true}); err != nil {
			it.Error = agentapi.LastWPCLIError([]byte(b))
			if it.Error == "" {
				it.Error = "wp " + strings.Join(args, " ") + " failed"
			}

			break
		}
	}

	it.NewVersion = version()

	return it
}

// updateItems updates plugins or themes in one call and reads WP-CLI's
// table of what it did. A slug WP-CLI does not list is reported with the
// call's error.
func updateItems(ctx context.Context, run stepFunc, j TaskJob, kind string, slugs []string) []agentapi.WPUpdateItem {
	args := []string{kind, "update"}
	if slices.Equal(slugs, []string{agentapi.WPUpdateAll}) {
		args = append(args, "--all")
	} else {
		args = append(args, slugs...)
	}

	args = append(args, "--format=json")

	b, err := run(ctx, Step{Args: wp(j.Path, args...), Capture: true})

	items, perr := agentapi.ParseWPUpdateRows(kind, []byte(b))
	if perr != nil {
		items = []agentapi.WPUpdateItem{}
	}

	if err == nil {
		return items
	}

	msg := agentapi.LastWPCLIError([]byte(b))
	if msg == "" {
		msg = "wp " + kind + " update failed"
	}

	if len(items) == 0 && slices.Equal(slugs, []string{agentapi.WPUpdateAll}) {
		return []agentapi.WPUpdateItem{{Kind: kind, Name: agentapi.WPUpdateAll, Error: msg}}
	}

	for _, s := range slugs {
		if s == agentapi.WPUpdateAll {
			continue
		}

		if !slices.ContainsFunc(items, func(it agentapi.WPUpdateItem) bool { return it.Name == s }) {
			items = append(items, agentapi.WPUpdateItem{Kind: kind, Name: s, Error: msg})
		}
	}

	return items
}

// dump writes the site's database into a new file in the dump folder,
// mode 0600, and removes all but the newest dumps. It returns the name.
func (r *Runner) dump(ctx context.Context, run stepFunc, j TaskJob) (string, error) {
	dir, err := dumpDir(j.Home, true)
	if err != nil {
		return "", err
	}

	now := time.Now
	if r.now != nil {
		now = r.now
	}

	name := agentapi.WPDumpName(now())
	file := filepath.Join(dir, name)

	// The file exists with mode 0600 before the dump writes into it.
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- fixed folder below the checked home, checked name
	if err != nil {
		return "", fmt.Errorf("wpcli: dump: %w", err)
	}

	if err := f.Close(); err != nil {
		return "", fmt.Errorf("wpcli: dump: %w", err)
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "db", "export", file)}); err != nil {
		_ = os.Remove(file)

		return "", err
	}

	if err := pruneDumps(dir, agentapi.KeepWPDumps); err != nil {
		return "", err
	}

	return name, nil
}

// dumpDir returns the dump folder below home, creating it with mode 0700
// when create is set. It must be a real folder, not a link.
func dumpDir(home string, create bool) (string, error) {
	dir := filepath.Join(home, agentapi.WPDumpDir)
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("wpcli: dump folder: %w", err)
		}
	}

	fi, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("wpcli: dump folder: %w", err)
	}

	if !fi.IsDir() {
		return "", fmt.Errorf("wpcli: %s is not a folder", agentapi.WPDumpDir)
	}

	return dir, nil
}

// pruneDumps removes all but the newest keep dumps; names sort by time.
// Other files stay.
func pruneDumps(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("wpcli: dump folder: %w", err)
	}

	var names []string

	for _, e := range entries {
		if e.Type().IsRegular() && agentapi.ValidateWPDumpName(e.Name()) == nil {
			names = append(names, e.Name())
		}
	}

	slices.Sort(names)

	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return fmt.Errorf("wpcli: dump: %w", err)
		}

		names = names[1:]
	}

	return nil
}

// restore reads a dump back into the site's database and reads the
// overview again.
func (r *Runner) restore(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	dir, err := dumpDir(j.Home, false)
	if err != nil {
		return err
	}

	file := filepath.Join(dir, j.Dump)

	fi, err := os.Lstat(file)
	if err != nil {
		return fmt.Errorf("wpcli: dump: %w", err)
	}

	if !fi.Mode().IsRegular() {
		return fmt.Errorf("wpcli: the dump %s is not a file", j.Dump)
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "db", "import", file)}); err != nil {
		return err
	}

	if _, err := run(ctx, Step{Args: wp(j.Path, "cache", "flush")}); err != nil {
		fmt.Fprintf(out, "The object cache could not be flushed: %v\n", err)
	}

	return inspect(ctx, run, j.Path, out)
}

// autoUpdates turns WordPress's auto-updates of the named plugins and
// themes on or off, then reads the overview again. The panel names only
// items whose setting changes: WP-CLI fails for one that already has it.
func autoUpdates(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	verb := "disable"
	if j.Enable {
		verb = "enable"
	}

	var failed error

	for _, k := range []struct {
		kind  string
		slugs []string
	}{{"plugin", j.Plugins}, {"theme", j.Themes}} {
		if len(k.slugs) == 0 {
			continue
		}

		args := slices.Concat([]string{k.kind, "auto-updates", verb}, k.slugs)
		if _, err := run(ctx, Step{Args: wp(j.Path, args...)}); err != nil && failed == nil {
			failed = err
		}
	}

	// The overview shows what is set now, also after a failure.
	if err := inspect(ctx, run, j.Path, out); err != nil {
		return err
	}

	return failed
}

// cronSwitch sets DISABLE_WP_CRON (TaskCronOn) or deletes it, then
// reads the overview again. Deleting a constant that is not there is no
// error.
func cronSwitch(ctx context.Context, run stepFunc, j TaskJob, out io.Writer) error {
	if j.Kind == TaskCronOn {
		if _, err := run(ctx, Step{Args: wp(j.Path, "config", "set", "DISABLE_WP_CRON", "true", "--raw", "--type=constant")}); err != nil {
			return err
		}
	} else if _, err := run(ctx, Step{Args: wp(j.Path, "config", "has", "DISABLE_WP_CRON", "--type=constant"), Capture: true, Quiet: true}); err == nil {
		if _, err := run(ctx, Step{Args: wp(j.Path, "config", "delete", "DISABLE_WP_CRON", "--type=constant")}); err != nil {
			return err
		}
	}

	return inspect(ctx, run, j.Path, out)
}

// ParseOverviewLog reads the overview from the log of a task: the last
// line that starts with OverviewMarker. The values are checked again
// (ParseWPOverview's bounds), because the site user can write anything
// into that log through its own WordPress.
func ParseOverviewLog(r io.Reader) (agentapi.WPOverview, error) {
	last, err := lastMarked(r, OverviewMarker)
	if err != nil {
		return agentapi.WPOverview{}, err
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

// ParseUpdateLog reads the result of an update from its log, checked like
// the overview.
func ParseUpdateLog(r io.Reader) (agentapi.WPUpdateResult, error) {
	last, err := lastMarked(r, UpdateMarker)
	if err != nil {
		return agentapi.WPUpdateResult{}, err
	}

	if last == nil {
		return agentapi.WPUpdateResult{}, errors.New("wpcli: the run left no update result")
	}

	var res agentapi.WPUpdateResult
	if err := json.Unmarshal(last, &res); err != nil {
		return agentapi.WPUpdateResult{}, fmt.Errorf("wpcli: update result: %w", err)
	}

	return res.Checked(), nil
}

// lastMarked returns the rest of the last line that starts with marker,
// nil when there is none.
func lastMarked(r io.Reader, marker string) ([]byte, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), MaxOverviewLine)

	var last []byte

	for sc.Scan() {
		if b, ok := bytes.CutPrefix(sc.Bytes(), []byte(marker)); ok {
			last = append(last[:0], b...)
		}
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("wpcli: log: %w", err)
	}

	return last, nil
}
