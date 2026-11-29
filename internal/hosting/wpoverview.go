// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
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
func (s *Service) EnableWordPressTasks(a WPTaskAgent) { s.wptask = a }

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
	defer s.wpov.mu.Unlock()

	if s.wpov.m == nil {
		s.wpov.m = map[string]WordPressOverview{}
	}

	out := s.wpov.m[site.Name]
	if task.Kind == agentapi.WPTaskInspect && task.State == agentapi.DeploySucceeded && task.Overview != nil && task.Started.After(out.Checked) {
		out.Overview, out.Checked = task.Overview, task.Started
		s.wpov.m[site.Name] = out
	}

	task.Overview = nil
	out.Task = task
	out.Stale = out.Overview == nil || s.now().Sub(out.Checked) > WPOverviewMaxAge

	return out, nil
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
