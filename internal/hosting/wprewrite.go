// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// After a domain change that asked for it, the addresses of the old
// primary domain in the site's WordPress database become the new one
// (ADR-0080 part 6). The change stores a rewrite once it is live; the
// rewrite runs as a WordPress task when no other task of the site runs,
// from RunWordPressRewrites and from every read of the WordPress state.

// ErrNoRewrite: the site has no rewrite to retry or drop.
var ErrNoRewrite = errors.New("hosting: the site has no WordPress rewrite")

// rewritePoll is how often RunWordPressRewrites looks at due rewrites.
var rewritePoll = time.Minute

// wantsRewrite checks a domain change's rewrite request: it needs a PHP
// site and the WordPress tasks.
func (s *Service) wantsRewrite(site store.Site, rewrite bool) error {
	if !rewrite {
		return nil
	}

	if s.wptask == nil || s.wp == nil || site.Type != store.SiteTypePHP || site.PHP == "" {
		return fmt.Errorf("%w: only a PHP site's WordPress can be rewritten", ErrInvalid)
	}

	return nil
}

// queueRewrite stores the rewrite from the old primary domain from to the
// site's new primary domain, which is live now. Nothing is stored when
// the primary domain stayed or one of them cannot be written as an
// address (a wildcard).
func (s *Service) queueRewrite(ctx context.Context, actor int64, site store.Site, from string) {
	if len(site.Domains) == 0 || site.Domains[0] == from {
		return
	}

	scheme := "http"
	if site.TLS {
		scheme = "https"
	}

	url := scheme + "://" + site.Domains[0]
	if err := agentapi.ValidateWPRewrite(from, url); err != nil {
		s.log.WarnContext(ctx, "WordPress rewrite skipped", "site", site.Name, "err", err)

		return
	}

	if err := s.st.SetWordPressRewrite(ctx, site.Name, from, url, actor, s.now()); err != nil {
		s.log.ErrorContext(ctx, "queue the WordPress rewrite", "site", site.Name, "err", err)

		return
	}

	s.kickRewrites()
}

// followRewrite moves a due rewrite on; last is the site's last task,
// which is not running. A rewrite task started after the rewrite was
// stored is its result: success removes it and empties the page cache, a
// failure stays on it with the dump. Otherwise the task starts.
func (s *Service) followRewrite(ctx context.Context, site store.Site, rw store.WordPressRewrite, last agentapi.WPTaskStatus) error {
	if last.Kind == agentapi.WPTaskRewrite && !last.Started.Before(rw.RequestedAt) {
		detail := map[string]string{"from": rw.From, "url": rw.URL}

		if last.State == agentapi.DeploySucceeded {
			if _, err := s.st.DeleteWordPressRewrite(ctx, rw); err != nil {
				return err
			}

			s.audit(ctx, rw.RequestedBy, "site.wordpress.rewrite", site.Name, detail)
			s.purgeAfterWordPress(ctx, site.Name)

			return nil
		}

		dump := ""
		if last.Update != nil {
			dump = last.Update.Dump
		}

		msg := last.Error
		if line := agentapi.LastWPCLIError([]byte(last.Log)); line != "" {
			msg = line
		}

		if msg == "" {
			msg = "the rewrite failed"
		}

		if err := s.st.FailWordPressRewrite(ctx, rw, msg, dump, s.now()); err != nil {
			return err
		}

		detail["error"], detail["dump"] = msg, dump
		s.audit(ctx, rw.RequestedBy, "site.wordpress.rewrite.failed", site.Name, detail)

		return nil
	}

	_, err := s.wptask.WPTaskStart(ctx, agentapi.WPTaskRequest{
		Site: site.Name, Kind: agentapi.WPTaskRewrite, PHP: site.PHP, WebDir: site.WebDir, From: rw.From, URL: rw.URL,
	})

	var ae *agentrpc.Error
	if errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict {
		return nil // another run; the next look tries again
	}

	return err
}

// kickRewrites wakes RunWordPressRewrites.
func (s *Service) kickRewrites() {
	if s.rewriteKick == nil {
		return
	}

	select {
	case s.rewriteKick <- struct{}{}:
	default:
	}
}

// RunWordPressRewrites moves the due rewrites on until ctx ends: at
// start, every minute and after a domain change.
func (s *Service) RunWordPressRewrites(ctx context.Context) {
	if s.wptask == nil || s.wp == nil {
		return
	}

	t := time.NewTicker(rewritePoll)
	defer t.Stop()

	s.stepRewrites(ctx)
	s.refreshPurgePlugins(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.rewriteKick:
		}

		s.stepRewrites(ctx)
	}
}

// refreshPurgePlugins reads the WordPress state of every active PHP site
// whose page cache has WordPress rules, once after the panel starts. A
// must-use plugin from an older Hostashi is then replaced right after an
// upgrade, not only when someone opens the site's WordPress tab.
func (s *Service) refreshPurgePlugins(ctx context.Context) {
	caches, err := s.st.AllPageCaches(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "refresh the WordPress plugins", "err", err)

		return
	}

	all, err := s.st.Sites(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "refresh the WordPress plugins", "err", err)

		return
	}

	for _, site := range all {
		if ctx.Err() != nil {
			return
		}

		pc, ok := caches[site.ID]
		if !ok || !pc.Enabled || !slices.Contains(purgePresets, pc.Preset) ||
			site.Type != store.SiteTypePHP || site.State != store.SiteActive {
			continue
		}

		if _, err := s.WordPressStatus(ctx, site.Name); err != nil {
			s.log.WarnContext(ctx, "refresh the WordPress plugins", "site", site.Name, "err", err)
		}
	}
}

func (s *Service) stepRewrites(ctx context.Context) {
	all, err := s.st.WordPressRewrites(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "WordPress rewrites", "err", err)

		return
	}

	for _, rw := range all {
		if ctx.Err() != nil {
			return
		}

		if rw.Error != "" {
			continue
		}

		if err := s.stepRewrite(ctx, rw); err != nil {
			s.log.WarnContext(ctx, "WordPress rewrite", "site", rw.Site, "err", err)
		}
	}
}

func (s *Service) stepRewrite(ctx context.Context, rw store.WordPressRewrite) error {
	site, err := s.Get(ctx, rw.Site)
	if err != nil {
		return err
	}

	if site.Type != store.SiteTypePHP || site.PHP == "" {
		_, err := s.st.DeleteWordPressRewrite(ctx, rw)

		return err
	}

	if site.State != store.SiteActive {
		return nil
	}

	st, err := s.wp.WPInstallStatus(ctx, agentapi.WPStatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil || st.State == agentapi.DeployRunning {
		return err
	}

	// No WordPress (any more): nothing to rewrite.
	if !st.Installed {
		s.log.InfoContext(ctx, "WordPress rewrite dropped: no WordPress", "site", site.Name)

		_, err := s.st.DeleteWordPressRewrite(ctx, rw)

		return err
	}

	return s.followPlugins(ctx, site, st)
}

// WordPressRewrite returns the rewrite of a site that is due or failed,
// or nil.
func (s *Service) WordPressRewrite(ctx context.Context, name string) (*store.WordPressRewrite, error) {
	rw, err := s.st.WordPressRewriteOf(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return &rw, nil
}

// RetryWordPressRewrite starts a failed rewrite again; ErrNoRewrite when
// the site has none.
func (s *Service) RetryWordPressRewrite(ctx context.Context, actor int64, name string) error {
	if _, err := s.wordPressSite(ctx, name); err != nil {
		return err
	}

	rw, err := s.st.WordPressRewriteOf(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoRewrite
	}

	if err != nil {
		return err
	}

	if err := s.st.SetWordPressRewrite(ctx, name, rw.From, rw.URL, actor, s.now()); err != nil {
		return err
	}

	s.audit(ctx, actor, "site.wordpress.rewrite.retry", name, map[string]string{"from": rw.From, "url": rw.URL})
	s.kickRewrites()

	return nil
}

// DismissWordPressRewrite drops the rewrite of a site; ErrNoRewrite when
// there is none.
func (s *Service) DismissWordPressRewrite(ctx context.Context, actor int64, name string) error {
	if _, err := s.wordPressSite(ctx, name); err != nil {
		return err
	}

	ok, err := s.st.DeleteWordPressRewrite(ctx, store.WordPressRewrite{Site: name})
	if err != nil {
		return err
	}

	if !ok {
		return ErrNoRewrite
	}

	s.audit(ctx, actor, "site.wordpress.rewrite.dismiss", name, nil)

	return nil
}
