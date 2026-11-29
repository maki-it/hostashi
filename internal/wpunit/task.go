// SPDX-License-Identifier: AGPL-3.0-or-later

package wpunit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/objcache"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/wpcli"
)

// ErrNotTasks: a task operation on the install manager.
var ErrNotTasks = errors.New("wpunit: not the task manager")

// ErrNoWordPress: the document root holds no WordPress to manage.
var ErrNoWordPress = errors.New("wpunit: the site has no WordPress")

const kindsFile = "kinds.json"

// StartTask queues a management task (site.wordpress.task.start) in
// hostashi-wp-task@<site>. It needs a WordPress in the document root.
func (m *Manager) StartTask(ctx context.Context, req agentapi.WPTaskRequest) (agentapi.WPTaskStatus, error) {
	if !m.Tasks {
		return agentapi.WPTaskStatus{}, ErrNotTasks
	}

	if err := req.Validate(); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	st, err := m.start(ctx, req.Site, func(acct Site) (map[string][]byte, error) {
		if !inspect(acct.Home, req.WebDir).installed {
			return nil, ErrNoWordPress
		}

		job := wpcli.Job{Task: &wpcli.TaskJob{
			Kind: req.Kind, PHP: req.PHP, Path: docRoot(acct.Home, req.WebDir), Home: acct.Home,
			Core: req.Core, Plugins: req.Plugins, Themes: req.Themes, Dump: req.Dump, Enable: req.Enable,
			From: req.From, URL: req.URL,
		}}
		if req.Kind == agentapi.WPTaskObjectCacheOn {
			job.Task.Socket, job.Task.Prefix = objcache.DefaultSocketDir+"/"+req.Site+"/valkey.sock", req.Site
		}

		if err := job.Task.Validate(); err != nil {
			return nil, err
		}

		raw, err := json.Marshal(job)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		return map[string][]byte{wpcli.CredJob: raw}, nil
	})
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	m.mu.Lock()
	err = m.saveKind(req.Site, req.Kind)
	m.mu.Unlock()

	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	m.log().InfoContext(ctx, "wordpress task started", "site", req.Site, "kind", req.Kind)

	return agentapi.WPTaskStatus{Site: st.Site, Kind: req.Kind, State: st.State, Started: m.clock().UTC()}, nil
}

// TaskStatus reports a site's last task (site.wordpress.task.status).
func (m *Manager) TaskStatus(ctx context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPTaskStatus, error) {
	if !m.Tasks {
		return agentapi.WPTaskStatus{}, ErrNotTasks
	}

	if err := req.Validate(); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if _, err := m.Site(req.Site); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	out := agentapi.WPTaskStatus{Site: req.Site, State: agentapi.WPNone}

	st, err := m.load()
	if err != nil {
		return out, err
	}

	started, ok := st[req.Site]
	if !ok {
		return out, nil
	}

	kinds, err := m.loadKinds()
	if err != nil {
		return out, err
	}

	out.Kind, out.Started = kinds[req.Site], started

	props, err := m.Ctl.Show(ctx, m.unit(req.Site), "ActiveState", "Result")
	if err != nil {
		return out, err
	}

	switch m.phase(props["ActiveState"], started, true) {
	case agentapi.DeployRunning:
		out.State = agentapi.DeployRunning
	case agentapi.DeploySucceeded:
		out.State = agentapi.DeploySucceeded
	case agentapi.DeployFailed:
		out.State, out.Error = agentapi.DeployFailed, failReason(props["Result"])
	default:
		out.State, out.Error = agentapi.DeployFailed, "the run did not start"
	}

	if out.State != agentapi.DeployRunning {
		m.removeCreds(req.Site)
	}

	// The result lines are data for the panel, not for the person.
	out.Log = dropLines(dropLines(tail(m.LogFile(req.Site)), wpcli.OverviewMarker), wpcli.UpdateMarker)

	if out.State == agentapi.DeployRunning {
		return out, nil
	}

	// An update or a restore reads the overview at its end; a failed
	// one may not have got there.
	err = m.readLog(req.Site, func(r io.Reader) error {
		o, err := wpcli.ParseOverviewLog(r)
		if err == nil {
			out.Overview = &o
		}

		return err
	})
	if err != nil && out.State == agentapi.DeploySucceeded && out.Kind == agentapi.WPTaskInspect {
		out.State, out.Error = agentapi.DeployFailed, err.Error()
	}

	// A rewrite reports its dump the same way.
	if out.Kind == agentapi.WPTaskUpdate || out.Kind == agentapi.WPTaskRewrite {
		_ = m.readLog(req.Site, func(r io.Reader) error {
			res, err := wpcli.ParseUpdateLog(r)
			if err == nil {
				out.Update = &res
			}

			return err
		})
	}

	return out, nil
}

// readLog hands the log to read; systemd opened the log as root, the site
// user cannot replace it with a link, but writes its content.
func (m *Manager) readLog(site string, read func(io.Reader) error) error {
	f, err := os.Open(m.LogFile(site))
	if err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}
	defer f.Close()

	return read(io.LimitReader(f, 4*wpcli.MaxOverviewLine))
}

// Dumps lists the dumps the updates of a site wrote (site.wordpress.dumps),
// newest first. The folder is read inside the site's home, which the site
// user controls: a link cannot lead out of it, and only regular files with
// a dump's name count.
func (m *Manager) Dumps(_ context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPDumpList, error) {
	out := agentapi.WPDumpList{Dumps: []agentapi.WPDump{}}
	if err := req.Validate(); err != nil {
		return out, err
	}

	acct, err := m.Site(req.Site)
	if err != nil {
		return out, err
	}

	root, err := os.OpenRoot(acct.Home)
	if err != nil {
		return out, fmt.Errorf("wpunit: %w", err)
	}
	defer root.Close()

	dir, err := root.Open(agentapi.WPDumpDir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}

	if err != nil {
		return out, fmt.Errorf("wpunit: dumps: %w", err)
	}

	defer dir.Close()

	entries, err := dir.ReadDir(1000)
	if err != nil && !errors.Is(err, io.EOF) {
		return out, fmt.Errorf("wpunit: dumps: %w", err)
	}

	for _, e := range entries {
		if agentapi.ValidateWPDumpName(e.Name()) != nil {
			continue
		}

		fi, err := root.Lstat(agentapi.WPDumpDir + "/" + e.Name())
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}

		out.Dumps = append(out.Dumps, agentapi.WPDump{Name: e.Name(), Time: agentapi.WPDumpTime(e.Name()), Size: fi.Size()})
	}

	slices.SortFunc(out.Dumps, func(a, b agentapi.WPDump) int { return strings.Compare(b.Name, a.Name) })

	return out, nil
}

func (m *Manager) loadKinds() (map[string]string, error) {
	b, err := os.ReadFile(filepath.Join(m.Dir, kindsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("wpunit: state: %w", err)
	}

	k := map[string]string{}
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("wpunit: state: %w", err)
	}

	return k, nil
}

// saveKind records the kind of a site's last task, "" removes it. The
// caller holds m.mu.
func (m *Manager) saveKind(site, kind string) error {
	k, err := m.loadKinds()
	if err != nil {
		return err
	}

	if kind == "" {
		delete(k, site)
	} else {
		k[site] = kind
	}

	b, err := json.Marshal(k)
	if err != nil {
		return fmt.Errorf("wpunit: state: %w", err)
	}

	if err := statefile.Write(m.Dir, kindsFile, append(b, '\n')); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	return nil
}

// dropLines removes the lines of log that start with prefix.
func dropLines(log, prefix string) string {
	lines := strings.SplitAfter(log, "\n")
	kept := lines[:0]

	for _, l := range lines {
		if !strings.HasPrefix(l, prefix) {
			kept = append(kept, l)
		}
	}

	return strings.Join(kept, "")
}
