// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"context"
	"errors"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// maxGap is the longest time between two raw samples that still gives a
// rate; after a longer pause (panel or agent down) the next sample only
// becomes the new base.
const maxGap = 5 * time.Minute

// Derive turns two raw samples into one dashboard point. ok is false when
// no rate can be computed (first sample, clock went back, too long a gap).
func Derive(prevAt time.Time, prev agentapi.HostStats, at time.Time, cur agentapi.HostStats) (store.HostSample, bool) {
	dt := at.Sub(prevAt).Seconds()
	if dt <= 0 || at.Sub(prevAt) > maxGap {
		return store.HostSample{}, false
	}

	h := store.HostSample{
		At: at, Load1: cur.Load1,
		MemTotal: cur.Memory.TotalBytes, MemUsed: sub(cur.Memory.TotalBytes, cur.Memory.AvailableBytes),
		SwapTotal: cur.Memory.SwapTotalBytes, SwapUsed: sub(cur.Memory.SwapTotalBytes, cur.Memory.SwapFreeBytes),
		Disks: make([]store.HostDiskSample, 0, len(cur.Disks)),
		Net:   []store.HostNetSample{},
	}

	if total := float64(sub(cur.CPU.Total(), prev.CPU.Total())); total > 0 && cur.CPU.Total() >= prev.CPU.Total() {
		idle := float64(sub(cur.CPU.Idle, prev.CPU.Idle))
		iowait := float64(sub(cur.CPU.IOWait, prev.CPU.IOWait))
		steal := float64(sub(cur.CPU.Steal, prev.CPU.Steal))
		h.CPUBusy = clampPct(100 * (total - idle - iowait) / total)
		h.CPUIOWait = clampPct(100 * iowait / total)
		h.CPUSteal = clampPct(100 * steal / total)
	}

	disksBefore := make(map[string]agentapi.HostDisk, len(prev.Disks))
	for _, d := range prev.Disks {
		disksBefore[d.Name] = d
	}

	for _, d := range cur.Disks {
		ds := store.HostDiskSample{Name: d.Name, Total: d.TotalBytes, Used: sub(d.TotalBytes, d.FreeBytes)}

		// A rate needs the counters of the same device in both samples;
		// after a counter reset or a remount there is none this time.
		if p := disksBefore[d.Name].IO; d.IO != nil && p != nil &&
			d.IO.ReadBytes >= p.ReadBytes && d.IO.WriteBytes >= p.WriteBytes && d.IO.BusyMs >= p.BusyMs {
			ds.IO = true
			ds.Read = float64(d.IO.ReadBytes-p.ReadBytes) / dt
			ds.Write = float64(d.IO.WriteBytes-p.WriteBytes) / dt
			ds.Busy = clampPct(float64(d.IO.BusyMs-p.BusyMs) / 10 / dt) // ms per s to percent
		}

		h.Disks = append(h.Disks, ds)
	}

	before := make(map[string]agentapi.HostNet, len(prev.Net))
	for _, n := range prev.Net {
		before[n.Name] = n
	}

	for _, n := range cur.Net {
		p, ok := before[n.Name]
		if !ok || n.RxBytes < p.RxBytes || n.TxBytes < p.TxBytes {
			continue // new interface or counter reset: no rate this time
		}

		h.Net = append(h.Net, store.HostNetSample{
			Name: n.Name, Rx: float64(n.RxBytes-p.RxBytes) / dt, Tx: float64(n.TxBytes-p.TxBytes) / dt,
		})
	}

	h.Self = deriveSelf(prev.Self, cur.Self, dt)
	h.FillPeaks()

	return h, true
}

// selfParts is the order of the parts in a point. The database tool only
// shows when it runs; the others are always there.
var selfParts = []string{agentapi.SelfPanel, agentapi.SelfAgent, agentapi.SelfAdminer, agentapi.SelfJobs}

// deriveSelf sums Hostashi's own units per part (ADR-0052 addendum 4).
// CPU is taken per unit, so a job that ends between two readings takes
// only its own counter away; a unit that is new since the last reading
// started after it, so its whole counter is new. No self in the current
// reading (an older agent) gives no parts.
func deriveSelf(prev, cur []agentapi.SelfUnit, dt float64) []store.HostSelfSample {
	if len(cur) == 0 {
		return nil
	}

	before := make(map[string]uint64, len(prev))
	for _, u := range prev {
		before[u.Unit] = u.CPUUsec
	}

	byPart := map[string]*store.HostSelfSample{}

	for _, u := range cur {
		p := byPart[u.Part]
		if p == nil {
			p = &store.HostSelfSample{Part: u.Part}
			byPart[u.Part] = p
		}

		used := u.CPUUsec
		if b, ok := before[u.Unit]; ok {
			used = delta(b, u.CPUUsec)
		}

		p.CPU += float64(used) / 1e4 / dt // µs per s to percent of one core
		p.Mem += u.MemoryBytes
		p.Units++
	}

	out := make([]store.HostSelfSample, 0, len(selfParts))

	for _, name := range selfParts {
		p := byPart[name]

		switch {
		case p != nil:
			out = append(out, *p)
		case name != agentapi.SelfAdminer:
			out = append(out, store.HostSelfSample{Part: name})
		}
	}

	return out
}

func sub(a, b uint64) uint64 {
	if b > a {
		return 0
	}

	return a - b
}

func clampPct(v float64) float64 { return min(max(v, 0), 100) }

// bucket averages the points of one tier step and keeps their highest
// values (ADR-0052 addendum 1).
type bucket struct {
	start time.Time
	n     int
	sum   store.HostSample
	peak  store.HostSample // the highest values, in the *Max fields
	last  store.HostSample // disks and memory totals come from the last point
	nets  map[string][2]float64
	peaks map[string][2]float64 // highest rx and tx per interface
	order []string
	// I/O per disk: sums and highest values of read, write and busy.
	io     map[string][3]float64
	ioPeak map[string][3]float64
	// Hostashi's own parts: sums, highest values and most units at once.
	self     map[string]*store.HostSelfSample
	selfPeak map[string]*store.HostSelfSample
}

func (b *bucket) add(h store.HostSample) {
	if b.n == 0 {
		b.nets, b.peaks, b.order = map[string][2]float64{}, map[string][2]float64{}, nil
		b.io, b.ioPeak = map[string][3]float64{}, map[string][3]float64{}
		b.self, b.selfPeak = map[string]*store.HostSelfSample{}, map[string]*store.HostSelfSample{}
		b.sum, b.peak = store.HostSample{}, store.HostSample{}
	}

	h.FillPeaks()
	b.peak.CPUBusyMax = max(b.peak.CPUBusyMax, h.CPUBusyMax)
	b.peak.CPUIOWaitMax = max(b.peak.CPUIOWaitMax, h.CPUIOWaitMax)
	b.peak.Load1Max = max(b.peak.Load1Max, h.Load1Max)
	b.peak.MemUsedMax = max(b.peak.MemUsedMax, h.MemUsedMax)

	b.n++
	b.sum.CPUBusy += h.CPUBusy
	b.sum.CPUIOWait += h.CPUIOWait
	b.sum.CPUSteal += h.CPUSteal
	b.sum.Load1 += h.Load1
	b.sum.MemUsed += h.MemUsed
	b.sum.SwapUsed += h.SwapUsed
	b.last = h

	for _, n := range h.Net {
		v, ok := b.nets[n.Name]
		if !ok {
			b.order = append(b.order, n.Name)
		}

		b.nets[n.Name] = [2]float64{v[0] + n.Rx, v[1] + n.Tx}
		pk := b.peaks[n.Name]
		b.peaks[n.Name] = [2]float64{max(pk[0], n.RxMax), max(pk[1], n.TxMax)}
	}

	for _, d := range h.Disks {
		if !d.IO {
			continue
		}

		v, pk := b.io[d.Name], b.ioPeak[d.Name]
		b.io[d.Name] = [3]float64{v[0] + d.Read, v[1] + d.Write, v[2] + d.Busy}
		b.ioPeak[d.Name] = [3]float64{max(pk[0], d.ReadMax), max(pk[1], d.WriteMax), max(pk[2], d.BusyMax)}
	}

	for _, p := range h.Self {
		sum, pk := b.self[p.Part], b.selfPeak[p.Part]
		if sum == nil {
			sum, pk = &store.HostSelfSample{Part: p.Part}, &store.HostSelfSample{Part: p.Part}
			b.self[p.Part], b.selfPeak[p.Part] = sum, pk
		}

		sum.CPU += p.CPU
		sum.Mem += p.Mem
		pk.CPUMax, pk.MemMax, pk.Units = max(pk.CPUMax, p.CPUMax), max(pk.MemMax, p.MemMax), max(pk.Units, p.Units)
	}
}

// avg is the bucket's point, stamped with the bucket's start. Network and
// disk rates are averaged over all points, so a missing point counts as
// zero.
func (b *bucket) avg() store.HostSample {
	n := float64(b.n)
	cnt := uint64(max(b.n, 1))
	out := store.HostSample{
		At: b.start, CPUBusy: b.sum.CPUBusy / n, CPUIOWait: b.sum.CPUIOWait / n, CPUSteal: b.sum.CPUSteal / n,
		Load1: b.sum.Load1 / n, MemUsed: b.sum.MemUsed / cnt, MemTotal: b.last.MemTotal,
		SwapUsed: b.sum.SwapUsed / cnt, SwapTotal: b.last.SwapTotal, Disks: make([]store.HostDiskSample, 0, len(b.last.Disks)),
		CPUBusyMax: b.peak.CPUBusyMax, CPUIOWaitMax: b.peak.CPUIOWaitMax, Load1Max: b.peak.Load1Max, MemUsedMax: b.peak.MemUsedMax,
		Net: make([]store.HostNetSample, 0, len(b.order)),
	}

	for _, name := range b.order {
		v := b.nets[name]
		pk := b.peaks[name]
		out.Net = append(out.Net, store.HostNetSample{Name: name, Rx: v[0] / n, Tx: v[1] / n, RxMax: pk[0], TxMax: pk[1]})
	}

	for _, d := range b.last.Disks {
		d.IO, d.Read, d.Write, d.Busy, d.ReadMax, d.WriteMax, d.BusyMax = false, 0, 0, 0, 0, 0, 0
		if v, ok := b.io[d.Name]; ok {
			pk := b.ioPeak[d.Name]
			d.IO, d.Read, d.Write, d.Busy = true, v[0]/n, v[1]/n, v[2]/n
			d.ReadMax, d.WriteMax, d.BusyMax = pk[0], pk[1], pk[2]
		}

		out.Disks = append(out.Disks, d)
	}

	// A part missing from some points counts as zero there, like the
	// network rates.
	for _, name := range selfParts {
		sum, pk := b.self[name], b.selfPeak[name]
		if sum == nil {
			continue
		}

		out.Self = append(out.Self, store.HostSelfSample{
			Part: name, CPU: sum.CPU / n, Mem: sum.Mem / cnt, CPUMax: pk.CPUMax, MemMax: pk.MemMax, Units: pk.Units,
		})
	}

	return out
}

// Sample asks the agent for one raw sample and feeds the tiers.
func (m *Monitor) Sample(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, SampleEvery)
	defer cancel()

	s, err := m.Agent.HostStats(ctx)
	at := m.now()

	if err != nil {
		if !errors.Is(err, context.Canceled) {
			m.log().WarnContext(ctx, "servermon: host stats", "err", err)
		}

		return
	}

	m.mu.Lock()
	prev := m.prev
	m.prev = &raw{at: at, s: s}

	var (
		h  store.HostSample
		ok bool
	)

	if prev != nil {
		h, ok = Derive(prev.at, prev.s, at, s)
	}

	var flush []tierPoint

	if ok {
		m.ring = append(m.ring, h)
		if len(m.ring) > RingSize {
			m.ring = append(m.ring[:0], m.ring[len(m.ring)-RingSize:]...)
		}

		flush = append(flush, feed(&m.b5, store.HostTier5m, h)...)
		flush = append(flush, feed(&m.b1, store.HostTier1h, h)...)
	}
	m.mu.Unlock()

	if ok {
		if err := m.Store.PutHostLiveSample(ctx, h); err != nil {
			m.log().WarnContext(ctx, "servermon: store live sample", "err", err)
		}
	}

	for _, p := range flush {
		if err := m.Store.PutHostSample(ctx, p.tier, p.h); err != nil {
			m.log().WarnContext(ctx, "servermon: store sample", "tier", p.tier, "err", err)
		}
	}
}

type tierPoint struct {
	tier int
	h    store.HostSample
}

// feed adds h to the bucket of a tier; a point of a later step closes the
// bucket and returns its average to store. The running bucket is also
// returned (and stored again later), so a panel restart loses at most one
// sample interval of a tier.
func feed(b *bucket, tier int, h store.HostSample) []tierPoint {
	step := time.Duration(tier) * time.Second
	start := h.At.Truncate(step)

	var out []tierPoint

	if b.n > 0 && !start.Equal(b.start) {
		out = append(out, tierPoint{tier, b.avg()})
		b.n = 0
	}

	if b.n == 0 {
		b.start = start
	}

	b.add(h)

	// Keep the open bucket up to date in SQLite as well, at most once a
	// minute is enough [E]; here it is written whenever it holds a multiple
	// of four points (one minute of 15 s samples).
	if b.n%4 == 0 {
		out = append(out, tierPoint{tier, b.avg()})
	}

	return out
}

// Ranges of the dashboard.
const (
	Range1h  = "1h"
	Range24h = "24h"
	Range7d  = "7d"
	Range30d = "30d"
)

// Series returns the points of a range, oldest first, and the step
// between them in seconds.
func (m *Monitor) Series(ctx context.Context, rng string) ([]store.HostSample, int, error) {
	now := m.now()

	switch rng {
	case Range1h:
		m.mu.Lock()
		defer m.mu.Unlock()

		out := make([]store.HostSample, 0, len(m.ring))
		for _, h := range m.ring {
			if !h.At.Before(now.Add(-time.Hour)) {
				out = append(out, h)
			}
		}

		return out, int(SampleEvery / time.Second), nil
	case Range24h:
		s, err := m.Store.HostSamples(ctx, store.HostTier5m, now.Add(-24*time.Hour))

		return s, store.HostTier5m, err
	case Range7d:
		s, err := m.Store.HostSamples(ctx, store.HostTier1h, now.Add(-7*24*time.Hour))

		return s, store.HostTier1h, err
	case Range30d:
		s, err := m.Store.HostSamples(ctx, store.HostTier1h, now.Add(-30*24*time.Hour))

		return s, store.HostTier1h, err
	}

	return nil, 0, ErrRange
}

// ErrRange is returned for a range that is not one of Range*.
var ErrRange = errors.New("servermon: unknown range")
