// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"fmt"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// MetricsSnapshotRequest has no parameters.
type MetricsSnapshotRequest struct{}

// Validate accepts the empty request.
func (MetricsSnapshotRequest) Validate() error { return nil }

// SiteStats are the per-site numbers the panel turns into metrics
// (ADR-0022). It is a fixed struct: the agent never passes through free
// text or exposition format.
type SiteStats struct {
	Name string `json:"name"` // the site's system name
	// PHPVersion is the version of the site's FPM pool, empty without PHP.
	PHPVersion     string `json:"phpVersion,omitempty"`
	PHPUp          bool   `json:"phpUp"`
	PHPMemoryBytes uint64 `json:"phpMemoryBytes"`
	PHPMemoryKnown bool   `json:"phpMemoryKnown"`
	// DiskUsedBytes is the last measurement of the site's home; the agent
	// walks each home at most every DiskEvery. Zero DiskMeasuredAt: not yet.
	DiskUsedBytes  uint64    `json:"diskUsedBytes"`
	DiskMeasuredAt time.Time `json:"diskMeasuredAt,omitzero"`
	// CacheMB is the size of the site's object cache (ADR-0045), 0 for
	// none; the other Cache fields come from the unit's cgroup.
	CacheMB          int    `json:"cacheMb,omitempty"`
	CacheUp          bool   `json:"cacheUp,omitempty"`
	CacheMemoryBytes uint64 `json:"cacheMemoryBytes,omitempty"`
	CacheMemoryKnown bool   `json:"cacheMemoryKnown,omitempty"`
}

// DiskEvery is how often the agent measures the sites' homes [E].
const DiskEvery = 15 * time.Minute

// MetricsSnapshotResponse lists at most MaxSites sites, sorted by name.
type MetricsSnapshotResponse struct {
	Sites []SiteStats `json:"sites"`
}

// MetricsSnapshot reads the per-site numbers. It only reads and answers
// from cached disk measurements, so a scrape stays cheap.
var MetricsSnapshot = agentrpc.Op[MetricsSnapshotRequest, MetricsSnapshotResponse]{Name: "metrics.snapshot"}

// SitesStatsRequest has no parameters.
type SitesStatsRequest struct{}

// Validate accepts the empty request.
func (SitesStatsRequest) Validate() error { return nil }

// SiteUsage are the raw counters of one site's slice plus the slice of its
// SSH and SFTP sessions (ADR-0063). Counters only grow while the cgroup
// lives; the panel turns two readings into rates and treats a smaller
// value as a restart.
type SiteUsage struct {
	Name    string `json:"name"`
	CPUUsec uint64 `json:"cpuUsec"`
	// MemoryBytes is the working set: memory.current minus inactive_file.
	MemoryBytes  uint64 `json:"memoryBytes"`
	CacheBytes   uint64 `json:"cacheBytes"`
	MemoryKnown  bool   `json:"memoryKnown"`
	Tasks        uint64 `json:"tasks"`
	IOReadBytes  uint64 `json:"ioReadBytes"`
	IOWriteBytes uint64 `json:"ioWriteBytes"`
	IOKnown      bool   `json:"ioKnown"`
	// HTTP* count the site's traffic.log since the agent started: requests,
	// bytes the clients sent and bytes nginx sent.
	HTTPRequests uint64 `json:"httpRequests"`
	HTTPBytesIn  uint64 `json:"httpBytesIn"`
	HTTPBytesOut uint64 `json:"httpBytesOut"`
}

// SitesStatsResponse lists at most MaxSites sites, sorted by name.
type SitesStatsResponse struct {
	At    time.Time   `json:"at"`
	Sites []SiteUsage `json:"sites"`
}

// SitesStats reads the cgroup counters of every site. It only reads small
// files below /sys/fs/cgroup.
var SitesStats = agentrpc.Op[SitesStatsRequest, SitesStatsResponse]{Name: "sites.stats"}

// SiteMemoryRequest names the site whose memory to split.
type SiteMemoryRequest struct {
	Site string `json:"site"`
}

// Validate checks the site name.
func (r SiteMemoryRequest) Validate() error { return ValidateSiteUser(r.Site) }

// MemoryParts split a working set (memory.current minus inactive_file):
// Processes + OPcache + Shared + Cache + Kernel is InUse.
type MemoryParts struct {
	Processes uint64 `json:"processes"` // anonymous memory of the processes
	OPcache   uint64 `json:"opcache"`   // PHP's OPcache in RAM (ADR-0090), taken out of the shared memory
	Shared    uint64 `json:"shared"`    // other shared memory and tmpfs: the unit's /tmp
	Cache     uint64 `json:"cache"`     // active file cache
	Kernel    uint64 `json:"kernel"`    // kernel memory and the rest
}

// MemoryUnitKind tells what a unit of a site is.
type MemoryUnitKind string

// The kinds of MemoryUnitKind.
const (
	MemoryUnitPHP      MemoryUnitKind = "php"
	MemoryUnitCache    MemoryUnitKind = "cache"
	MemoryUnitApp      MemoryUnitKind = "app"
	MemoryUnitSessions MemoryUnitKind = "sessions"
	MemoryUnitCron     MemoryUnitKind = "cron"
	MemoryUnitFiles    MemoryUnitKind = "files"
	MemoryUnitDeploy   MemoryUnitKind = "deploy"
	// MemoryUnitEnded is what units that ended left in the site's slice:
	// mostly file cache and shared memory the kernel moved up to it.
	MemoryUnitEnded MemoryUnitKind = "ended"
	MemoryUnitOther MemoryUnitKind = "other"
)

// MemoryUnit is one unit in the site's slice, or the slice of the site
// user's SSH and SFTP sessions.
type MemoryUnit struct {
	MemoryParts

	Kind  MemoryUnitKind `json:"kind"`
	Unit  string         `json:"unit"`
	InUse uint64         `json:"inUse"`
	// OPcacheMax is the size of the OPcache of a PHP unit's master
	// (opcache.memory_consumption), 0 when it could not be read.
	OPcacheMax uint64 `json:"opcacheMax,omitempty"`
	// OPcacheCapped is set when the OPcache held more than the unit's
	// shared memory, so part of it is charged elsewhere and OPcache shows
	// only the unit's share.
	OPcacheCapped bool `json:"opcacheCapped,omitempty"`
}

// MemoryRole is what a process does in its unit.
type MemoryRole string

// The roles of MemoryRole.
const (
	MemoryRoleMaster  MemoryRole = "master"
	MemoryRoleWorker  MemoryRole = "worker"
	MemoryRoleProcess MemoryRole = "process"
)

// MemoryProcess is one process of the site.
type MemoryProcess struct {
	PID       int            `json:"pid"`
	Kind      MemoryUnitKind `json:"kind"`
	Role      MemoryRole     `json:"role"`
	Name      string         `json:"name"` // comm: printable ASCII, at most 15 bytes
	Private   uint64         `json:"private"`
	Pss       uint64         `json:"pss"`
	Rss       uint64         `json:"rss"`
	Swap      uint64         `json:"swap"`
	StartedAt time.Time      `json:"startedAt,omitzero"`
}

// MaxMemoryProcesses bounds the process list, the largest first.
const MaxMemoryProcesses = 100

// SiteMemoryResponse splits a site's memory right now.
type SiteMemoryResponse struct {
	MemoryParts

	At          time.Time       `json:"at"`
	InUse       uint64          `json:"inUse"`
	Reclaimable uint64          `json:"reclaimable"` // inactive file cache, not in InUse
	Units       []MemoryUnit    `json:"units"`
	ProcessList []MemoryProcess `json:"processList"`
	Truncated   bool            `json:"truncated"`
}

// SiteMemory reads the cgroups of one site and the memory maps of its
// processes (/proc/<pid>/smaps_rollup), and the OPcache segment of each
// PHP master (/proc/<pid>/maps and map_files, ADR-0090). It only reads.
var SiteMemory = agentrpc.Op[SiteMemoryRequest, SiteMemoryResponse]{Name: "sites.memory"}

// PHPRequestWindows are the time windows sites.php.requests reads, in
// seconds (ADR-0096).
var PHPRequestWindows = []int64{3600, 86400}

// PHPRequestsRequest names the site and the window, in seconds, of the
// requests to read.
type PHPRequestsRequest struct {
	Site          string `json:"site"`
	WindowSeconds int64  `json:"windowSeconds"`
}

// Validate implements agentrpc's validation.
func (r PHPRequestsRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if !slices.Contains(PHPRequestWindows, r.WindowSeconds) {
		return fmt.Errorf("windowSeconds: must be one of %v", PHPRequestWindows)
	}

	return nil
}

// PHPRequest is one finished PHP request from the pool's request log. The
// site's own code can write to that log, so the values are the site's
// data, bounded by the agent.
type PHPRequest struct {
	At             time.Time `json:"at"`
	Method         string    `json:"method"`
	Path           string    `json:"path"` // without query string; "" when unknown
	Status         int       `json:"status"`
	DurationMicros uint64    `json:"durationMicros"`
	MemoryBytes    uint64    `json:"memoryBytes"` // PHP's peak memory, what memory_limit counts
	CPUPercent     float64   `json:"cpuPercent"`
}

// PHPRequestsResponse sums up the PHP requests of a site in a window and
// lists the ones with the highest peak memory.
type PHPRequestsResponse struct {
	At            time.Time    `json:"at"`
	WindowSeconds int64        `json:"windowSeconds"`
	Count         int          `json:"count"`
	MedianBytes   uint64       `json:"medianBytes"`
	MaxBytes      uint64       `json:"maxBytes"`
	Top           []PHPRequest `json:"top"`
	// Skipped counts lines that did not parse.
	Skipped int `json:"skipped"`
	// Truncated is true when the log held more than one read takes; the
	// oldest requests of the window are then missing.
	Truncated bool `json:"truncated"`
}

// SitePHPRequests reads the request log of a site's PHP pool (ADR-0096).
// It only reads.
var SitePHPRequests = agentrpc.Op[PHPRequestsRequest, PHPRequestsResponse]{Name: "sites.php.requests"}
