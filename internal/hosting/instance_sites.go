// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// siteLister is the agent's registry; RPCAgent has it.
type siteLister interface {
	SiteList(ctx context.Context) ([]agentapi.SiteInfo, error)
}

// MaterializeProgress is called after each site of MaterializeImported.
type MaterializeProgress func(done, total int, site string)

// MaterializeImported builds on this server what an imported panel state
// holds (ADR-0094): the Linux account of every active site with an
// account, in its storage pool, its limits, SSH keys, object cache and
// cron jobs (paused while the migration is open), then the apps and the
// complete web state with the certificates taken over. Files and
// databases follow in their own steps. It can run again: a site the agent
// already knows keeps its account, everything else is sent again. A
// failed site does not stop the others; the errors come back together,
// and the web state goes out only when every account exists.
func (s *Service) MaterializeImported(ctx context.Context, progress MaterializeProgress) error {
	sites, err := s.st.Sites(ctx)
	if err != nil {
		return err
	}

	known := map[string]bool{}

	if l, ok := s.ag.(siteLister); ok {
		list, err := l.SiteList(ctx)
		if err != nil {
			return err
		}

		for _, si := range list {
			known[si.User] = true
		}
	}

	var (
		errs    []error
		missing bool
	)

	for i, site := range sites {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if err := s.materializeSite(ctx, site, known[site.Name]); err != nil {
			errs = append(errs, fmt.Errorf("site %s: %w", site.Name, err))

			var acc *accountError
			if errors.As(err, &acc) {
				missing = true
			}
		}

		if progress != nil {
			progress(i+1, len(sites), site.Name)
		}
	}

	if missing {
		return errors.Join(errs...)
	}

	for _, site := range sites {
		if site.State != store.SiteActive || !hasApp(site) || s.apps == nil {
			continue
		}

		if _, err := s.applyApp(ctx, site); err != nil {
			errs = append(errs, fmt.Errorf("site %s: app: %w", site.Name, err))
		}
	}

	s.mu.Lock()
	err = s.applyWeb(ctx)
	s.mu.Unlock()

	if err != nil {
		errs = append(errs, fmt.Errorf("web server: %w", err))
	}

	return errors.Join(errs...)
}

// accountError is a site whose Linux account could not be created; the
// web state waits for it.
type accountError struct{ err error }

func (e *accountError) Error() string { return "account: " + e.err.Error() }
func (e *accountError) Unwrap() error { return e.err }

// materializeSite sends one site's account and settings to the agent.
func (s *Service) materializeSite(ctx context.Context, site store.Site, known bool) error {
	if site.State != store.SiteActive || !site.Account {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !known {
		if _, err := s.ag.SiteCreate(ctx, agentapi.SiteCreateRequest{User: site.Name, Pool: site.Pool}); err != nil {
			return &accountError{err: err}
		}
	}

	var errs []error

	if s.limits != nil {
		if l, ok, err := s.st.SiteLimits(ctx, site.ID); err != nil {
			errs = append(errs, err)
		} else if ok {
			if err := s.applyLimits(ctx, site, l.Limits); err != nil {
				errs = append(errs, fmt.Errorf("limits: %w", err))
			}
		}
	}

	if s.ssh != nil {
		if err := s.applySSH(ctx, site); err != nil {
			errs = append(errs, fmt.Errorf("SSH keys: %w", err))
		}
	}

	if s.cache != nil {
		if oc, err := s.st.ObjectCache(ctx, site.ID); err != nil {
			errs = append(errs, err)
		} else if oc.Enabled && !site.Disabled {
			if _, err := s.cache.CacheApply(ctx, site.Name, oc.MemoryMB); err != nil {
				errs = append(errs, fmt.Errorf("object cache: %w", err))
			}
		}
	}

	if s.cron != nil {
		if err := s.applyCron(ctx, site); err != nil {
			errs = append(errs, fmt.Errorf("cron jobs: %w", err))
		}
	}

	if err := s.materializeDatabases(ctx, site); err != nil {
		errs = append(errs, fmt.Errorf("databases: %w", err))
	}

	return errors.Join(errs...)
}

// materializeDatabases creates the site's databases on the local MariaDB,
// empty; the copy of the site fills them and creates their users with the
// old server's password hashes (ADR-0094). Databases on other servers
// stay where they are.
func (s *Service) materializeDatabases(ctx context.Context, site store.Site) error {
	dbs, err := s.st.Databases(ctx, site.Name)
	if err != nil {
		return err
	}

	var errs []error

	for _, d := range dbs {
		if d.Server != "" && d.Server != store.LocalDBServer {
			continue
		}

		var ae *agentrpc.Error
		if err := s.ag.DBCreate(ctx, site.Name, d.Name); err != nil && (!errors.As(err, &ae) || ae.Code != agentrpc.CodeConflict) {
			errs = append(errs, fmt.Errorf("%s: %w", d.Name, err))
		}
	}

	return errors.Join(errs...)
}
