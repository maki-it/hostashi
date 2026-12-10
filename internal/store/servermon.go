// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Kinds of service events (ADR-0052).
const (
	ServiceEventCrashRestart = "crash-restart"
	ServiceEventStarted      = "started"
	ServiceEventFailed       = "failed"
	ServiceEventAction       = "action"
	// ServiceEventRecovered: a failed unit is active again (ADR-0055).
	ServiceEventRecovered = "recovered"
)

// Retention of service events.
const (
	ServiceEventsKeep    = 30 * 24 * time.Hour
	ServiceEventsMaxRows = 10000
)

// ServiceEvent is one row of service_events. UserID is set for actions and
// nil once that account is gone; UserName is its name then, else empty.
type ServiceEvent struct {
	ID       int64
	At       time.Time
	Service  string
	Site     string
	Kind     string
	Detail   string
	Restarts int
	UserID   *int64
	UserName string
}

// AddServiceEvent stores an event.
func (s *Store) AddServiceEvent(ctx context.Context, e ServiceEvent) error {
	_, err := s.w.ExecContext(ctx,
		`INSERT INTO service_events (at, service, site, kind, detail, restarts, user_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.At.Unix(), e.Service, e.Site, e.Kind, e.Detail, e.Restarts, e.UserID)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// ServiceEventFilter narrows ServiceEvents. Empty Service means all; Site
// is only compared when Service is set. Limit defaults to 100, at most 1000.
type ServiceEventFilter struct {
	Service string
	Site    string
	Since   time.Time
	Limit   int
}

// ServiceEvents returns events, newest first.
func (s *Store) ServiceEvents(ctx context.Context, f ServiceEventFilter) ([]ServiceEvent, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}

	limit = min(limit, 1000)

	q := `SELECT e.id, e.at, e.service, e.site, e.kind, e.detail, e.restarts, e.user_id, COALESCE(u.username, '')
		FROM service_events e LEFT JOIN users u ON u.id = e.user_id WHERE e.at >= ?`
	args := []any{f.Since.Unix()}

	if f.Service != "" {
		q += ` AND e.service = ? AND e.site = ?`

		args = append(args, f.Service, f.Site)
	}

	q += ` ORDER BY e.at DESC, e.id DESC LIMIT ?`

	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []ServiceEvent{}

	for rows.Next() {
		var (
			e  ServiceEvent
			at int64
			by sql.NullInt64
		)

		if err := rows.Scan(&e.ID, &at, &e.Service, &e.Site, &e.Kind, &e.Detail, &e.Restarts, &by, &e.UserName); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		e.At = time.Unix(at, 0).UTC()
		if by.Valid {
			e.UserID = &by.Int64
		}

		out = append(out, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// CrashRestartsSince sums the automatic restarts per service and site
// since t, keyed by "service" or "service/site".
func (s *Store) CrashRestartsSince(ctx context.Context, t time.Time) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT service, site, SUM(restarts) FROM service_events WHERE kind = ? AND at >= ? GROUP BY service, site`,
		ServiceEventCrashRestart, t.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := map[string]int{}

	for rows.Next() {
		var (
			svc, site string
			n         int
		)

		if err := rows.Scan(&svc, &site, &n); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		k := svc
		if site != "" {
			k += "/" + site
		}

		out[k] = n
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// PruneServiceEvents drops events older than before and keeps at most
// ServiceEventsMaxRows of the newest.
func (s *Store) PruneServiceEvents(ctx context.Context, before time.Time) error {
	if _, err := s.w.ExecContext(ctx, `DELETE FROM service_events WHERE at < ?`, before.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	_, err := s.w.ExecContext(ctx, `DELETE FROM service_events WHERE id NOT IN
		(SELECT id FROM service_events ORDER BY at DESC, id DESC LIMIT ?)`, ServiceEventsMaxRows)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// HostDiskSample is one file system in a host sample. Read and Write are
// bytes per second of its block device and Busy the percentage of time
// the device had requests in flight (ADR-0052 addendum 2); IO is false
// when the device has no counters (btrfs, ZFS) or the point is from
// before they were kept.
type HostDiskSample struct {
	Name     string  `json:"name"`
	Used     uint64  `json:"used"`
	Total    uint64  `json:"total"`
	IO       bool    `json:"io"`
	Read     float64 `json:"read"`
	Write    float64 `json:"write"`
	Busy     float64 `json:"busy"`
	ReadMax  float64 `json:"readMax"` // highest 15 s rate of the point's step
	WriteMax float64 `json:"writeMax"`
	BusyMax  float64 `json:"busyMax"`
}

// HostNetSample is one interface in a host sample, in bytes per second.
type HostNetSample struct {
	Name  string  `json:"name"`
	Rx    float64 `json:"rx"`
	Tx    float64 `json:"tx"`
	RxMax float64 `json:"rxMax"` // highest 15 s rate of the point's step
	TxMax float64 `json:"txMax"`
}

// HostSelfSample is one part of Hostashi in a host sample (ADR-0052
// addendum 4): its CPU in percent of one core and its working set.
type HostSelfSample struct {
	Part   string  `json:"part"`
	CPU    float64 `json:"cpu"`
	CPUMax float64 `json:"cpuMax"` // highest 15 s value of the point's step
	Mem    uint64  `json:"mem"`
	MemMax uint64  `json:"memMax"`
	// Units is how many units of the part ran; for a 5 min or 1 h point
	// the most at one time.
	Units int `json:"units"`
}

// HostSample is one point of the dashboard (ADR-0052). CPU values are
// percentages of all CPUs.
type HostSample struct {
	At        time.Time `json:"at"`
	CPUBusy   float64   `json:"cpuBusy"`
	CPUIOWait float64   `json:"cpuIowait"`
	CPUSteal  float64   `json:"cpuSteal"`
	Load1     float64   `json:"load1"`
	MemUsed   uint64    `json:"memUsed"`
	// The highest 15 s values of a 5 min or 1 h point (ADR-0052 addendum
	// 1); a 15 s point has its own values here.
	CPUBusyMax   float64          `json:"cpuBusyMax"`
	CPUIOWaitMax float64          `json:"cpuIowaitMax"`
	Load1Max     float64          `json:"load1Max"`
	MemUsedMax   uint64           `json:"memUsedMax"`
	MemTotal     uint64           `json:"memTotal"`
	SwapUsed     uint64           `json:"swapUsed"`
	SwapTotal    uint64           `json:"swapTotal"`
	Disks        []HostDiskSample `json:"disks"`
	Net          []HostNetSample  `json:"net"`
	// Self is Hostashi's own use (addendum 4); empty in points from before.
	Self []HostSelfSample `json:"self,omitempty"`
}

// FillPeaks raises every peak to at least its value: a 15 s point is its
// own peak, and a row from before the peaks were kept has none.
func (h *HostSample) FillPeaks() {
	h.CPUBusyMax = max(h.CPUBusyMax, h.CPUBusy)
	h.CPUIOWaitMax = max(h.CPUIOWaitMax, h.CPUIOWait)
	h.Load1Max = max(h.Load1Max, h.Load1)
	h.MemUsedMax = max(h.MemUsedMax, h.MemUsed)

	for i := range h.Net {
		h.Net[i].RxMax = max(h.Net[i].RxMax, h.Net[i].Rx)
		h.Net[i].TxMax = max(h.Net[i].TxMax, h.Net[i].Tx)
	}

	for i := range h.Disks {
		d := &h.Disks[i]
		d.ReadMax, d.WriteMax, d.BusyMax = max(d.ReadMax, d.Read), max(d.WriteMax, d.Write), max(d.BusyMax, d.Busy)
	}

	for i := range h.Self {
		p := &h.Self[i]
		p.CPUMax, p.MemMax = max(p.CPUMax, p.CPU), max(p.MemMax, p.Mem)
	}
}

// Tiers of host_samples, as their step in seconds.
const (
	HostTier5m = 300
	HostTier1h = 3600
)

// PutHostSample stores or replaces the sample of tier at its time.
func (s *Store) PutHostSample(ctx context.Context, tier int, h HostSample) error {
	if tier != HostTier5m && tier != HostTier1h {
		return fmt.Errorf("store: unknown host sample tier %d", tier)
	}

	// FillPeaks must not change the caller's slices.
	h.Net = append([]HostNetSample(nil), h.Net...)
	h.Disks = append([]HostDiskSample(nil), h.Disks...)
	h.Self = append([]HostSelfSample(nil), h.Self...)
	h.FillPeaks()

	self, err := json.Marshal(nonNil(h.Self))
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	disks, err := json.Marshal(nonNil(h.Disks))
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	nets, err := json.Marshal(nonNil(h.Net))
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	_, err = s.w.ExecContext(ctx, `INSERT OR REPLACE INTO host_samples
		(tier, at, cpu_busy, cpu_iowait, cpu_steal, load1, mem_used, mem_total, swap_used, swap_total, disks, net,
		cpu_busy_max, cpu_iowait_max, load1_max, mem_used_max, self)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tier, h.At.Unix(), h.CPUBusy, h.CPUIOWait, h.CPUSteal, h.Load1,
		clampInt64(h.MemUsed), clampInt64(h.MemTotal), clampInt64(h.SwapUsed), clampInt64(h.SwapTotal), string(disks), string(nets),
		h.CPUBusyMax, h.CPUIOWaitMax, h.Load1Max, clampInt64(h.MemUsedMax), string(self))
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// HostSamples returns the samples of tier since t, oldest first.
func (s *Store) HostSamples(ctx context.Context, tier int, since time.Time) ([]HostSample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, cpu_busy, cpu_iowait, cpu_steal, load1, mem_used, mem_total,
		swap_used, swap_total, disks, net, COALESCE(cpu_busy_max, 0), COALESCE(cpu_iowait_max, 0), COALESCE(load1_max, 0),
		COALESCE(mem_used_max, 0), COALESCE(self, '[]') FROM host_samples WHERE tier = ? AND at >= ? ORDER BY at`, tier, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []HostSample{}

	for rows.Next() {
		var (
			h              HostSample
			at             int64
			mu, mt, su, st int64
			disks, nets    string
			self           string
			mum            int64
		)

		if err := rows.Scan(&at, &h.CPUBusy, &h.CPUIOWait, &h.CPUSteal, &h.Load1, &mu, &mt, &su, &st, &disks, &nets,
			&h.CPUBusyMax, &h.CPUIOWaitMax, &h.Load1Max, &mum, &self); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		h.At = time.Unix(at, 0).UTC()
		h.MemUsed, h.MemTotal, h.SwapUsed, h.SwapTotal = uint64(max(mu, 0)), uint64(max(mt, 0)), uint64(max(su, 0)), uint64(max(st, 0))

		if err := json.Unmarshal([]byte(disks), &h.Disks); err != nil {
			return nil, fmt.Errorf("store: host sample disks: %w", err)
		}

		if err := json.Unmarshal([]byte(nets), &h.Net); err != nil {
			return nil, fmt.Errorf("store: host sample net: %w", err)
		}

		if err := json.Unmarshal([]byte(self), &h.Self); err != nil {
			return nil, fmt.Errorf("store: host sample self: %w", err)
		}

		if len(h.Self) == 0 {
			h.Self = nil
		}

		h.MemUsedMax = uint64(max(mum, 0))
		h.FillPeaks()

		out = append(out, h)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// PruneHostSamples drops samples of tier older than before.
func (s *Store) PruneHostSamples(ctx context.Context, tier int, before time.Time) error {
	if _, err := s.w.ExecContext(ctx, `DELETE FROM host_samples WHERE tier = ? AND at < ?`, tier, before.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}

func clampInt64(v uint64) int64 {
	if v > 1<<62 {
		return 1 << 62
	}

	return int64(v)
}
