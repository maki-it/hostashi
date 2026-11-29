// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// CloudPanelScanRequest starts a scan of the old server over SFTP
// (ADR-0026 Addendum 1).
type CloudPanelScanRequest struct {
	// SkipUsage leaves out measuring each home, as -no-usage does.
	SkipUsage bool `json:"skipUsage,omitempty"`
}

// Validate has nothing to check; it is here for the agent's handler.
func (CloudPanelScanRequest) Validate() error { return nil }

// CloudPanelScan is one scan run and how it went. The report itself is
// read in chunks with cloudpanel.scan.read: it is larger than a frame.
type CloudPanelScan struct {
	ID       string    `json:"id"`
	State    string    `json:"state"` // ImportQueued, ImportRunning, ImportDone, ImportFailed
	Created  time.Time `json:"created"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// SkipUsage: the homes were not measured.
	SkipUsage bool `json:"skipUsage,omitempty"`
	// Size is the size of the full report in bytes, once done.
	Size int64 `json:"size,omitempty"`
	// Collected is set once the panel removed the report from the agent.
	Collected bool   `json:"collected,omitempty"`
	Error     string `json:"error,omitempty"`
	// Progress is how far a running scan got; only set while it runs.
	Progress *CloudPanelScanProgress `json:"progress,omitempty"`
}

// Steps of a running scan.
const (
	ScanStepConnect = "connect" // opening the SSH and SFTP session
	ScanStepConfig  = "config"  // reading the vhosts and their settings
	ScanStepUsage   = "usage"   // measuring the homes
)

// CloudPanelScanProgress is how far a running scan got.
type CloudPanelScanProgress struct {
	Step string `json:"step"`
	// Done of Total vhosts (config) or homes (usage).
	Done  int `json:"done"`
	Total int `json:"total"`
	// Item is the site user whose home is being measured (usage).
	Item string `json:"item,omitempty"`
	// Bytes and Files counted in that home so far.
	Bytes int64 `json:"bytes,omitempty"`
	Files int64 `json:"files,omitempty"`
}

// CloudPanelScanGetRequest asks for one scan, or removes its report.
type CloudPanelScanGetRequest struct {
	ID string `json:"id"`
}

// Validate checks the id's form.
func (r CloudPanelScanGetRequest) Validate() error {
	if !ValidImportID(r.ID) {
		return errors.New("id: must be 16 hex digits")
	}

	return nil
}

// MaxScanChunk bounds the data of one cloudpanel.scan.read; with base64
// and the JSON around it, the answer stays below agentrpc.MaxFrame.
const MaxScanChunk = 40 << 10

// CloudPanelScanReadRequest reads the report of a finished scan from
// Offset.
type CloudPanelScanReadRequest struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset"`
}

// Validate checks the id and the offset.
func (r CloudPanelScanReadRequest) Validate() error {
	if err := (CloudPanelScanGetRequest{ID: r.ID}).Validate(); err != nil {
		return err
	}

	if r.Offset < 0 {
		return errors.New("offset: must not be negative")
	}

	return nil
}

// CloudPanelScanChunk is one part of a report. EOF is set on the last.
type CloudPanelScanChunk struct {
	Data []byte `json:"data"`
	EOF  bool   `json:"eof"`
}

// CloudPanelScanListRequest has no parameters.
type CloudPanelScanListRequest struct{}

// Validate accepts the empty request.
func (CloudPanelScanListRequest) Validate() error { return nil }

// CloudPanelScans holds the recorded scans, newest first.
type CloudPanelScans struct {
	Scans []CloudPanelScan `json:"scans"`
}

// Scan operations. The scan runs in hostashi-cpscan@<id>.service, because
// the agent has no network access.
var (
	CloudPanelScanStart  = agentrpc.Op[CloudPanelScanRequest, CloudPanelScan]{Name: "cloudpanel.scan"}
	CloudPanelScanGet    = agentrpc.Op[CloudPanelScanGetRequest, CloudPanelScan]{Name: "cloudpanel.scan.get"}
	CloudPanelScanRead   = agentrpc.Op[CloudPanelScanReadRequest, CloudPanelScanChunk]{Name: "cloudpanel.scan.read"}
	CloudPanelScanRemove = agentrpc.Op[CloudPanelScanGetRequest, CloudPanelScan]{Name: "cloudpanel.scan.remove"}
	CloudPanelScanList   = agentrpc.Op[CloudPanelScanListRequest, CloudPanelScans]{Name: "cloudpanel.scan.list"}
)
