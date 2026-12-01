// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"fmt"
	"strconv"

	"github.com/maki-it/hostashi/internal/store"
)

// phpOnDemandKey is the settings key of the server's switch (ADR-0085):
// "true" starts PHP pools on demand and stops idle ones; missing is off.
const phpOnDemandKey = "php.on_demand"

// PHPOnDemand reports whether the server's PHP pools start on demand.
func (s *Service) PHPOnDemand(ctx context.Context) (bool, error) {
	v, ok, err := s.st.Setting(ctx, phpOnDemandKey)
	if err != nil || !ok {
		return false, err
	}

	on, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("hosting: %s: %w", phpOnDemandKey, err)
	}

	return on, nil
}

// SetPHPOnDemand turns starting PHP pools on demand on or off for the
// whole server, applies the web state and restores the old value if that
// fails. Only admins reach it.
func (s *Service) SetPHPOnDemand(ctx context.Context, actor int64, on bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.PHPOnDemand(ctx)
	if err != nil {
		return false, err
	}

	if old == on {
		return on, nil
	}

	if err := s.st.SetSetting(ctx, phpOnDemandKey, strconv.FormatBool(on)); err != nil {
		return false, err
	}

	if err := s.applyWeb(ctx); err != nil {
		if rerr := s.st.SetSetting(context.WithoutCancel(ctx), phpOnDemandKey, strconv.FormatBool(old)); rerr != nil {
			s.log.ErrorContext(ctx, "restore the php on demand setting after failed change", "err", rerr)
		}

		return false, err
	}

	s.auditChange(ctx, actor, "settings.php_on_demand", "", nil, map[string]string{"onDemand": strconv.FormatBool(old)}, map[string]string{"onDemand": strconv.FormatBool(on)})

	return on, nil
}

// SetPHPKeepRunning keeps a site's PHP master running when the server's
// pools start on demand, or lets it stop when idle again (ADR-0085).
func (s *Service) SetPHPKeepRunning(ctx context.Context, actor int64, name string, on bool) (store.Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.Site{}, err
	}

	if site.State != store.SiteActive {
		return store.Site{}, ErrState
	}

	if noFiles(site.Type) || hasApp(site) {
		return store.Site{}, ErrSiteType
	}

	old, err := s.st.SetSitePHPKeepRunning(ctx, name, on, s.now())
	if err != nil {
		return store.Site{}, err
	}

	if old == on {
		return s.Get(ctx, name)
	}

	if err := s.applyWeb(ctx); err != nil {
		if _, rerr := s.st.SetSitePHPKeepRunning(context.WithoutCancel(ctx), name, old, s.now()); rerr != nil {
			s.log.ErrorContext(ctx, "restore php keep running after failed change", "site", name, "err", rerr)
		}

		return store.Site{}, err
	}

	s.auditChange(ctx, actor, "site.php_keep_running", name, nil, map[string]string{"keepRunning": strconv.FormatBool(old)}, map[string]string{"keepRunning": strconv.FormatBool(on)})

	return s.Get(ctx, name)
}
