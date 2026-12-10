// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import "github.com/maki-it/hostashi/internal/agentrpc"

// HostStatsRequest has no parameters.
type HostStatsRequest struct{}

// Validate accepts the empty request.
func (HostStatsRequest) Validate() error { return nil }

// CPUTimes are the counters of the "cpu" line of /proc/stat, in clock
// ticks since boot. The panel turns two samples into percentages.
type CPUTimes struct {
	User    uint64 `json:"user"`
	Nice    uint64 `json:"nice"`
	System  uint64 `json:"system"`
	Idle    uint64 `json:"idle"`
	IOWait  uint64 `json:"iowait"`
	IRQ     uint64 `json:"irq"`
	SoftIRQ uint64 `json:"softirq"`
	Steal   uint64 `json:"steal"`
}

// Total is the sum of all counters.
func (c CPUTimes) Total() uint64 {
	return c.User + c.Nice + c.System + c.Idle + c.IOWait + c.IRQ + c.SoftIRQ + c.Steal
}

// HostMemory is from /proc/meminfo, in bytes.
type HostMemory struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
	SwapTotalBytes uint64 `json:"swapTotalBytes"`
	SwapFreeBytes  uint64 `json:"swapFreeBytes"`
}

// HostDisk is one mount the panel shows: "/" and the storage pools
// (ADR-0016). Name is "root" or the pool's name, never a path.
type HostDisk struct {
	Name       string `json:"name"`
	TotalBytes uint64 `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"` // available to unprivileged users
	// Inodes, for the warning when a file system runs out of them.
	TotalInodes uint64 `json:"totalInodes"`
	FreeInodes  uint64 `json:"freeInodes"`
	// IO are the counters of the block device the file system is on
	// (ADR-0052 addendum 2); nil when it has none, as for btrfs, ZFS or
	// tmpfs.
	IO *HostDiskIO `json:"io,omitempty"`
}

// HostDiskIO are the counters of one block device from /proc/diskstats,
// since boot.
type HostDiskIO struct {
	ReadBytes  uint64 `json:"readBytes"`
	WriteBytes uint64 `json:"writeBytes"`
	// BusyMs is the time the device had requests in flight (io_ticks).
	BusyMs uint64 `json:"busyMs"`
}

// HostNet is one interface of /proc/net/dev, counters since boot.
type HostNet struct {
	Name      string `json:"name"`
	RxBytes   uint64 `json:"rxBytes"`
	TxBytes   uint64 `json:"txBytes"`
	RxPackets uint64 `json:"rxPackets"`
	TxPackets uint64 `json:"txPackets"`
}

// Limits on the answer of host.stats.
const (
	MaxHostDisks = 1 + 16
	MaxHostNets  = 16
)

// HostStats are raw counters of the server (ADR-0052). The agent reads
// them on every call and keeps nothing.
type HostStats struct {
	CPUs          int        `json:"cpus"`
	CPU           CPUTimes   `json:"cpu"`
	Load1         float64    `json:"load1"`
	Load5         float64    `json:"load5"`
	Load15        float64    `json:"load15"`
	UptimeSeconds float64    `json:"uptimeSeconds"`
	Memory        HostMemory `json:"memory"`
	Disks         []HostDisk `json:"disks"`
	Net           []HostNet  `json:"net"`
	// Self are the cgroups of Hostashi's own units (ADR-0052 addendum 4):
	// panel, agent, database tool and background jobs, not the sites.
	Self []SelfUnit `json:"self,omitempty"`
}

// Parts of Hostashi a SelfUnit belongs to (ADR-0052 addendum 4).
const (
	SelfPanel   = "panel"   // hostashi.service
	SelfAgent   = "agent"   // hostashi-agent.service
	SelfAdminer = "adminer" // hostashi-adminer.service, the database tool
	SelfJobs    = "jobs"    // backups, scans, imports, installs and other one-off units
)

// MaxSelfUnits bounds the units host.stats lists; more running jobs than
// this are not counted [E: a server runs a handful at once].
const MaxSelfUnits = 256

// SelfUnit are the raw counters of one of Hostashi's own units. CPUUsec
// only grows while the cgroup lives; the panel turns two readings into a
// rate per unit, so a job that ends does not look like a counter reset.
type SelfUnit struct {
	Part    string `json:"part"`
	Unit    string `json:"unit"`
	CPUUsec uint64 `json:"cpuUsec"`
	// MemoryBytes is the working set: memory.current minus inactive_file.
	MemoryBytes uint64 `json:"memoryBytes"`
	MemoryKnown bool   `json:"memoryKnown"`
}

// HostStatsOp reads the server's counters. It only reads small files in
// /proc and calls statfs.
var HostStatsOp = agentrpc.Op[HostStatsRequest, HostStats]{Name: "host.stats"}
