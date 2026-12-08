// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/php"
	"github.com/maki-it/hostashi/internal/phpreq"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/siteslice"
	"github.com/maki-it/hostashi/internal/sitestats"
	"github.com/maki-it/hostashi/internal/sitetraffic"
)

// statsOps serves metrics.snapshot (ADR-0022) and sites.stats (ADR-0063).
type statsOps struct {
	h          *siteOps
	disk       *sitestats.DiskCache
	cgroupRoot string
	procRoot   string               // "" for /proc
	traffic    *sitetraffic.Counter // nil: no site logs (tests)
	requests   *phpreq.Reader       // nil: no site logs (tests)
}

func (o *statsOps) register(s *agentrpc.Server) {
	agentrpc.Handle(s, agentapi.MetricsSnapshot, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.MetricsSnapshotRequest) (agentapi.MetricsSnapshotResponse, error) {
		return o.snapshot(ctx), nil
	})
	agentrpc.Handle(s, agentapi.SitesStats, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.SitesStatsRequest) (agentapi.SitesStatsResponse, error) {
		return o.usage(ctx), nil
	})
	agentrpc.Handle(s, agentapi.SiteMemory, func(_ context.Context, _ agentrpc.Caller, req agentapi.SiteMemoryRequest) (agentapi.SiteMemoryResponse, error) {
		return o.memory(req.Site)
	})
	agentrpc.Handle(s, agentapi.SitePHPRequests, func(_ context.Context, _ agentrpc.Caller, req agentapi.PHPRequestsRequest) (agentapi.PHPRequestsResponse, error) {
		return o.phpRequests(req)
	})
}

// phpRequests reads the request log of one site's PHP pool (ADR-0096).
func (o *statsOps) phpRequests(req agentapi.PHPRequestsRequest) (agentapi.PHPRequestsResponse, error) {
	if !slices.ContainsFunc(o.h.m.List(), func(s sites.Site) bool { return s.User == req.Site }) {
		return agentapi.PHPRequestsResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	if o.requests == nil {
		return agentapi.PHPRequestsResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "no PHP logs"}
	}

	return o.requests.Read(req.Site, time.Duration(req.WindowSeconds)*time.Second, time.Now())
}

// memory splits one site's memory right now: its slice's units, the
// slice of its SSH and SFTP sessions, and their processes.
func (o *statsOps) memory(name string) (agentapi.SiteMemoryResponse, error) {
	var (
		site  sites.Site
		found bool
	)

	for _, s := range o.h.m.List() {
		if s.User == name {
			site, found = s, true

			break
		}
	}

	if !found {
		return agentapi.SiteMemoryResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	units, err := sitestats.ReadSliceMemory(sitestats.SliceCgroup(o.cgroupRoot, site.User))
	if err != nil {
		return agentapi.SiteMemoryResponse{}, err
	}

	if site.UID >= siteslice.MinUserUID {
		u, ok, err := sitestats.ReadUnitMemory(sitestats.UserSliceCgroup(o.cgroupRoot, site.UID))
		if err != nil {
			return agentapi.SiteMemoryResponse{}, err
		}

		if ok {
			units = append(units, u)
		}
	}

	return sitestats.SplitSiteMemory(units, &sitestats.Procs{Root: o.procRoot}, time.Now()), nil
}

// usage reads the counters of every site's slice and its user slice
// (ADR-0063). A cgroup that cannot be read is logged and counts as empty,
// so one odd site never hides the others.
func (o *statsOps) usage(ctx context.Context) agentapi.SitesStatsResponse {
	all := o.h.m.List()
	if len(all) > agentapi.MaxSites {
		all = all[:agentapi.MaxSites]
	}

	out := agentapi.SitesStatsResponse{At: time.Now().UTC(), Sites: make([]agentapi.SiteUsage, 0, len(all))}
	keep := make(map[string]bool, len(all))

	for _, site := range all {
		u, err := sitestats.ReadUsage(sitestats.SliceCgroup(o.cgroupRoot, site.User))
		if err != nil {
			o.h.log.WarnContext(ctx, "usage: read site slice", "site", site.User, "err", err)
		}

		if site.UID >= siteslice.MinUserUID {
			s, err := sitestats.ReadUsage(sitestats.UserSliceCgroup(o.cgroupRoot, site.UID))
			if err != nil {
				o.h.log.WarnContext(ctx, "usage: read user slice", "site", site.User, "err", err)
			}

			u = u.Add(s)
		}

		su := agentapi.SiteUsage{
			Name: site.User, CPUUsec: u.CPUUsec, MemoryBytes: u.MemoryBytes, CacheBytes: u.CacheBytes, MemoryKnown: u.MemoryKnown,
			Tasks: u.Tasks, IOReadBytes: u.IOReadBytes, IOWriteBytes: u.IOWriteBytes, IOKnown: u.IOKnown,
		}

		if o.traffic != nil {
			keep[site.User] = true

			t, err := o.traffic.Read(site.User)
			if err != nil {
				o.h.log.WarnContext(ctx, "usage: read traffic log", "site", site.User, "err", err)
			}

			su.HTTPRequests, su.HTTPBytesIn, su.HTTPBytesOut = t.Requests, t.BytesIn, t.BytesOut
		}

		out.Sites = append(out.Sites, su)
	}

	if o.traffic != nil {
		o.traffic.Forget(keep)
	}

	return out
}

func (o *statsOps) snapshot(ctx context.Context) agentapi.MetricsSnapshotResponse {
	var pools map[string]php.Pool

	if o.h.php != nil {
		var err error
		if pools, err = o.h.php.Current(); err != nil {
			o.h.log.WarnContext(ctx, "metrics: read php state", "err", err)
		}
	}

	var caches map[string]agentapi.CacheStatus

	if o.h.objc != nil {
		var err error
		if caches, err = o.h.objc.Sites(); err != nil {
			o.h.log.WarnContext(ctx, "metrics: read object cache state", "err", err)
		}
	}

	all := o.h.m.List()
	if len(all) > agentapi.MaxSites {
		all = all[:agentapi.MaxSites]
	}

	out := agentapi.MetricsSnapshotResponse{Sites: make([]agentapi.SiteStats, 0, len(all))}

	for _, site := range all {
		st := agentapi.SiteStats{Name: site.User}

		if p, ok := pools[site.User]; ok {
			st.PHPVersion = p.Version

			v, err := sitestats.ReadPHP(o.cgroupRoot, p.Version, site.User)
			if err != nil {
				o.h.log.WarnContext(ctx, "metrics: read php cgroup", "site", site.User, "err", err)
			}

			st.PHPUp, st.PHPMemoryBytes, st.PHPMemoryKnown = v.Up, v.MemoryBytes, v.MemoryKnown
		}

		if c, ok := caches[site.User]; ok {
			st.CacheMB = c.MemoryMB

			v, err := sitestats.ReadCache(o.cgroupRoot, site.User)
			if err != nil {
				o.h.log.WarnContext(ctx, "metrics: read object cache cgroup", "site", site.User, "err", err)
			}

			st.CacheUp, st.CacheMemoryBytes, st.CacheMemoryKnown = v.Up, v.MemoryBytes, v.MemoryKnown
		}

		d := o.disk.Get(site.User)
		st.DiskUsedBytes, st.DiskMeasuredAt = d.UsedBytes, d.MeasuredAt

		out.Sites = append(out.Sites, st)
	}

	return out
}

// homes maps every registered site to its home.
func homes(m *sites.Manager) map[string]string {
	out := map[string]string{}

	for _, site := range m.List() {
		if home, ok := m.Home(site.User); ok {
			out[site.User] = home
		}
	}

	return out
}

// diskLoop measures the homes right away and then every DiskEvery.
func diskLoop(ctx context.Context, c *sitestats.DiskCache, list func() map[string]string, log *slog.Logger) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	t := time.NewTicker(agentapi.DiskEvery)
	defer t.Stop()

	for {
		if err := c.Refresh(ctx, list(), time.Now); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "metrics: measure site homes", "err", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
