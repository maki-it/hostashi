// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// WordPress overview (ADR-0080 part 1): the agent reads core, plugins and
// themes as the site user in hostashi-wp-task@<site>; the panel keeps the
// last overview of every site in memory, because a later task of another
// kind replaces the agent's last result.

// WPOverviewMaxAge is how old an overview may be before the panel offers
// to read it again.
const WPOverviewMaxAge = 6 * time.Hour

// WPTaskAgent is the part of the agent the WordPress tasks use.
type WPTaskAgent interface {
	WPTaskStart(ctx context.Context, req agentapi.WPTaskRequest) (agentapi.WPTaskStatus, error)
	WPTaskStatus(ctx context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPTaskStatus, error)
	WPDumps(ctx context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPDumpList, error)
}

// WPDumps calls site.wordpress.dumps.
func (a RPCAgent) WPDumps(ctx context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPDumpList, error) {
	return agentapi.WPDumpsOp.Call(ctx, a.C, req)
}

// WPTaskStart calls site.wordpress.task.start.
func (a RPCAgent) WPTaskStart(ctx context.Context, req agentapi.WPTaskRequest) (agentapi.WPTaskStatus, error) {
	return agentapi.WPTaskStart.Call(ctx, a.C, req)
}

// WPTaskStatus calls site.wordpress.task.status.
func (a RPCAgent) WPTaskStatus(ctx context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPTaskStatus, error) {
	return agentapi.WPTaskStatOp.Call(ctx, a.C, req)
}

// EnableWordPressTasks sets the agent for WordPress tasks. Without it the
// overview answers ErrNoWordPress.
func (s *Service) EnableWordPressTasks(a WPTaskAgent) {
	s.wptask = a

	if s.rewriteKick == nil {
		s.rewriteKick = make(chan struct{}, 1)
	}
}

// wpOverviews is the last overview per site.
type wpOverviews struct {
	mu sync.Mutex
	m  map[string]WordPressOverview
}

// WordPressOverview is what the WordPress card shows: the last overview
// and when it was read, and the site's current task.
type WordPressOverview struct {
	// Overview is nil until a first inspect task succeeded.
	Overview *agentapi.WPOverview
	Checked  time.Time
	// Stale: there is no overview or it is older than WPOverviewMaxAge.
	Stale bool
	// Task is the site's last task as the agent reports it.
	Task agentapi.WPTaskStatus
	// purged is the start of the last update or restore whose end
	// purged the page cache.
	purged time.Time
}

func (s *Service) wordPressSite(ctx context.Context, name string) (store.Site, error) {
	if s.wptask == nil {
		return store.Site{}, ErrNoWordPress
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

// WordPressOverview returns the last overview of a site and its task. A
// succeeded inspect task that the panel has not seen yet becomes the new
// overview.
func (s *Service) WordPressOverview(ctx context.Context, name string) (WordPressOverview, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return WordPressOverview{}, err
	}

	task, err := s.wptask.WPTaskStatus(ctx, agentapi.WPTaskStatusRequest{Site: site.Name})
	if err != nil {
		return WordPressOverview{}, err
	}

	s.wpov.mu.Lock()

	if s.wpov.m == nil {
		s.wpov.m = map[string]WordPressOverview{}
	}

	out := s.wpov.m[site.Name]
	if task.State != agentapi.DeployRunning && task.Overview != nil && task.Started.After(out.Checked) {
		out.Overview, out.Checked = task.Overview, task.Started
	}

	// The end of an update or a restore empties the page cache once, so
	// visitors see the new site (ADR-0080).
	purge := (task.Kind == agentapi.WPTaskUpdate || task.Kind == agentapi.WPTaskRestore) &&
		task.State != agentapi.DeployRunning && task.Started.After(out.purged)
	if purge {
		out.purged = task.Started
	}

	s.wpov.m[site.Name] = out
	s.wpov.mu.Unlock()

	if purge {
		s.purgeAfterTask(ctx, site.Name)
	}

	task.Overview = nil
	out.Task = task
	out.Stale = out.Overview == nil || s.now().Sub(out.Checked) > WPOverviewMaxAge

	return out, nil
}

// purgeAfterTask empties the page cache of a site after a WordPress
// update or restore or a TYPO3 cache flush, when it is on. A failure is logged: the cache empties itself
// as its entries expire.
func (s *Service) purgeAfterTask(ctx context.Context, name string) {
	site, err := s.Get(ctx, name)
	if err != nil {
		return
	}

	c, err := s.st.SitePageCache(ctx, site.ID)
	if err != nil || !c.Enabled {
		return
	}

	if err := s.ag.PageCachePurge(ctx, name); err != nil {
		s.log.WarnContext(ctx, "page cache purge after a task failed", "site", name, "err", err)
	}
}

// RefreshWordPressOverview starts an inspect task on an active site. The
// agent refuses it while another WordPress run of the site is going on,
// or when the site holds no WordPress.
func (s *Service) RefreshWordPressOverview(ctx context.Context, name string) (agentapi.WPTaskStatus, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if site.State != store.SiteActive {
		return agentapi.WPTaskStatus{}, ErrState
	}

	return s.wptask.WPTaskStart(ctx, agentapi.WPTaskRequest{Site: site.Name, Kind: agentapi.WPTaskInspect, PHP: site.PHP, WebDir: site.WebDir})
}

// forgetWordPressOverview drops a deleted site's overview.
func (s *Service) forgetWordPressOverview(name string) {
	s.wpov.mu.Lock()
	delete(s.wpov.m, name)
	s.wpov.mu.Unlock()
}

// WordPressUpdate is what an update updates: core, and plugins and themes
// by slug or agentapi.WPUpdateAll.
type WordPressUpdate struct {
	Core    bool
	Plugins []string
	Themes  []string
}

// UpdateWordPress starts an update of an active site's WordPress: the
// agent writes a database dump first, then updates (ADR-0080 part 2).
func (s *Service) UpdateWordPress(ctx context.Context, actor int64, name string, u WordPressUpdate) (agentapi.WPTaskStatus, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if site.State != store.SiteActive {
		return agentapi.WPTaskStatus{}, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	req := agentapi.WPTaskRequest{
		Site: site.Name, Kind: agentapi.WPTaskUpdate, PHP: site.PHP, WebDir: site.WebDir,
		Core: u.Core, Plugins: u.Plugins, Themes: u.Themes,
	}
	if err := req.Validate(); err != nil {
		return agentapi.WPTaskStatus{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	st, err := s.wptask.WPTaskStart(ctx, req)
	if err != nil {
		return st, err
	}

	s.audit(ctx, actor, "site.wordpress.update", site.Name, map[string]string{
		"core": strconv.FormatBool(u.Core), "plugins": strings.Join(u.Plugins, " "), "themes": strings.Join(u.Themes, " "),
	})

	return st, nil
}

// WordPressAutoUpdates turns WordPress's own auto-updates of plugins
// and themes on or off.
type WordPressAutoUpdates struct {
	Plugins []string
	Themes  []string
	Enable  bool
}

// SetWordPressAutoUpdates starts a task that turns WordPress's own
// auto-updates of the named plugins and themes on or off. Items the last
// overview already shows in that state are left out, because WP-CLI
// fails for them; when none is left, nothing starts.
func (s *Service) SetWordPressAutoUpdates(ctx context.Context, actor int64, name string, a WordPressAutoUpdates) (agentapi.WPTaskStatus, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if site.State != store.SiteActive {
		return agentapi.WPTaskStatus{}, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	req := agentapi.WPTaskRequest{
		Site: site.Name, Kind: agentapi.WPTaskAutoUpdates, PHP: site.PHP, WebDir: site.WebDir,
		Plugins: a.Plugins, Themes: a.Themes, Enable: a.Enable,
	}
	if err := req.Validate(); err != nil {
		return agentapi.WPTaskStatus{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	s.wpov.mu.Lock()
	if ov := s.wpov.m[site.Name].Overview; ov != nil {
		req.Plugins = needAutoUpdate(ov.Plugins, req.Plugins, a.Enable)
		req.Themes = needAutoUpdate(ov.Themes, req.Themes, a.Enable)
	}
	s.wpov.mu.Unlock()

	if len(req.Plugins)+len(req.Themes) == 0 {
		return agentapi.WPTaskStatus{}, fmt.Errorf("%w: wordpress: the auto-updates are already set that way", ErrInvalid)
	}

	st, err := s.wptask.WPTaskStart(ctx, req)
	if err != nil {
		return st, err
	}

	s.audit(ctx, actor, "site.wordpress.auto_updates", site.Name, map[string]string{
		"enable": strconv.FormatBool(a.Enable), "plugins": strings.Join(req.Plugins, " "), "themes": strings.Join(req.Themes, " "),
	})

	return st, nil
}

// needAutoUpdate keeps the slugs whose auto-update setting is not yet
// enable; a slug the overview does not know stays.
func needAutoUpdate(known []agentapi.WPPlugin, slugs []string, enable bool) []string {
	var out []string

	for _, sl := range slugs {
		i := slices.IndexFunc(known, func(p agentapi.WPPlugin) bool { return p.Name == sl })
		if i >= 0 && known[i].AutoUpdate == enable {
			continue
		}

		out = append(out, sl)
	}

	return out
}

// WordPressDumps lists the dumps the updates of a site wrote, newest
// first.
func (s *Service) WordPressDumps(ctx context.Context, name string) ([]agentapi.WPDump, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return nil, err
	}

	l, err := s.wptask.WPDumps(ctx, agentapi.WPTaskStatusRequest{Site: site.Name})
	if err != nil {
		return nil, err
	}

	return l.Dumps, nil
}

// RestoreWordPressDump reads one of the update dumps back into the site's
// database; confirm is the site's name.
func (s *Service) RestoreWordPressDump(ctx context.Context, actor int64, name, dump, confirm string) (agentapi.WPTaskStatus, error) {
	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if confirm != site.Name {
		return agentapi.WPTaskStatus{}, fmt.Errorf("%w: type the site's name to confirm", ErrInvalid)
	}

	if site.State != store.SiteActive {
		return agentapi.WPTaskStatus{}, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if err := agentapi.ValidateWPDumpName(dump); err != nil {
		return agentapi.WPTaskStatus{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	st, err := s.wptask.WPTaskStart(ctx, agentapi.WPTaskRequest{Site: site.Name, Kind: agentapi.WPTaskRestore, PHP: site.PHP, WebDir: site.WebDir, Dump: dump})
	if err != nil {
		return st, err
	}

	s.audit(ctx, actor, "site.wordpress.restore", site.Name, map[string]string{"dump": dump})

	return st, nil
}
