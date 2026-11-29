// SPDX-License-Identifier: AGPL-3.0-or-later

package cpmigrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/plan"
)

// Scanner runs scans of the old server over SFTP in the agent (ADR-0026
// Addendum 1). RPCCloudPanelScans in internal/serve implements it.
type Scanner interface {
	Start(ctx context.Context, req agentapi.CloudPanelScanRequest) (agentapi.CloudPanelScan, error)
	Get(ctx context.Context, id string) (agentapi.CloudPanelScan, error)
	Read(ctx context.Context, id string, off int64) (agentapi.CloudPanelScanChunk, error)
	Remove(ctx context.Context, id string) (agentapi.CloudPanelScan, error)
	List(ctx context.Context) ([]agentapi.CloudPanelScan, error)
}

// Errors of the scan.
var (
	ErrNoScanner  = errors.New("cpmigrate: scanning the old server is not available on this panel")
	ErrScanState  = errors.New("cpmigrate: the scan has not finished or has no report")
	ErrScanReport = errors.New("cpmigrate: the scan report cannot be used")
)

// ConnectScanner lets the panel scan the old server itself.
func (s *Service) ConnectScanner(sc Scanner) { s.scanner = sc }

// StartScan starts a scan of the old server.
func (s *Service) StartScan(ctx context.Context, actor int64, skipUsage bool) (agentapi.CloudPanelScan, error) {
	if s.scanner == nil {
		return agentapi.CloudPanelScan{}, ErrNoScanner
	}

	sc, err := s.scanner.Start(ctx, agentapi.CloudPanelScanRequest{SkipUsage: skipUsage})
	if err != nil {
		return agentapi.CloudPanelScan{}, err
	}

	s.audit(ctx, actor, "cloudpanel.scan.start", sc.ID, nil)

	return sc, nil
}

// Scan returns one scan.
func (s *Service) Scan(ctx context.Context, id string) (agentapi.CloudPanelScan, error) {
	if s.scanner == nil {
		return agentapi.CloudPanelScan{}, ErrNoScanner
	}

	if !agentapi.ValidImportID(id) {
		return agentapi.CloudPanelScan{}, ErrNotFound
	}

	return s.scanner.Get(ctx, id)
}

// Scans returns the recorded scans, newest first.
func (s *Service) Scans(ctx context.Context) ([]agentapi.CloudPanelScan, error) {
	if s.scanner == nil {
		return nil, ErrNoScanner
	}

	all, err := s.scanner.List(ctx)
	if err != nil {
		return nil, err
	}

	if all == nil {
		all = []agentapi.CloudPanelScan{}
	}

	return all, nil
}

// CollectScan stores the report of a finished scan like an upload and
// removes it from the agent, where it was the only other copy. A report
// that cannot be used (no sites, wrong format) is removed as well; one
// that only does not fit (too many reports) stays for another try.
func (s *Service) CollectScan(ctx context.Context, actor int64, id string) (Report, error) {
	if s.scanner == nil {
		return Report{}, ErrNoScanner
	}

	if !agentapi.ValidImportID(id) {
		return Report{}, ErrNotFound
	}

	s.collectMu.Lock()
	defer s.collectMu.Unlock()

	sc, err := s.scanner.Get(ctx, id)
	if err != nil {
		return Report{}, err
	}

	if sc.State != agentapi.ImportDone || sc.Collected {
		return Report{}, ErrScanState
	}

	if sc.Size <= 0 || sc.Size > plan.MaxReportBytes {
		return Report{}, fmt.Errorf("%w: %d bytes", ErrScanReport, sc.Size)
	}

	buf := make([]byte, 0, sc.Size)

	for {
		c, err := s.scanner.Read(ctx, id, int64(len(buf)))
		if err != nil {
			return Report{}, err
		}

		if len(c.Data) > agentapi.MaxScanChunk || int64(len(buf)+len(c.Data)) > sc.Size {
			return Report{}, fmt.Errorf("%w: the report is longer than the scan said", ErrScanReport)
		}

		buf = append(buf, c.Data...)

		if c.EOF {
			break
		}

		if len(c.Data) == 0 {
			return Report{}, fmt.Errorf("%w: the report ends early", ErrScanReport)
		}
	}

	rep, err := s.Upload(ctx, actor, bytes.NewReader(buf))

	switch {
	case errors.Is(err, ErrTooMany):
		return Report{}, err
	case errors.Is(err, ErrInvalid):
		if _, rerr := s.scanner.Remove(ctx, id); rerr != nil {
			s.log.WarnContext(ctx, "remove unusable scan report", "id", id, "err", rerr)
		}

		return Report{}, fmt.Errorf("%w: %w", ErrScanReport, err)
	case err != nil:
		return Report{}, err
	}

	if _, err := s.scanner.Remove(ctx, id); err != nil {
		// The report is stored; the agent's copy goes after a day anyway.
		s.log.WarnContext(ctx, "remove collected scan report", "id", id, "err", err)
	}

	return rep, nil
}
