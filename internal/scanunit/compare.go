// SPDX-License-Identifier: AGPL-3.0-or-later

package scanunit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/wpverify"
)

// Comparing WordPress with the originals (ADR-0103). The panel sends the
// published checksums for a run in parts; the agent stores them where the
// scan unit, which runs as the site user, can read them. The unit runs
// `hostashi wp-compare`, whose output is part of the scan log.

// Comparison is the comparison of a scan unit.
type Comparison struct {
	// Exe is Hostashi, Originals the file with the checksums, and Log the
	// scan log both commands of the unit write to.
	Exe, Originals, Log string
	// Only: ClamAV is off.
	Only bool
}

// originals is what is stored for a run so far.
type originals struct {
	id   int64
	next int
}

// OriginalsFile holds the checksums for a site's scan.
func (m *Manager) OriginalsFile(site string) string {
	return filepath.Join(or(m.ListDir, DefaultListDir), site+".originals")
}

// Inventory reads which WordPress and plugins a site has
// (site.scan.inventory).
func (m *Manager) Inventory(req agentapi.ScanInventoryRequest) (agentapi.ScanInventory, error) {
	if err := req.Validate(); err != nil {
		return agentapi.ScanInventory{}, err
	}

	acct, err := m.Site(req.Site)
	if err != nil {
		return agentapi.ScanInventory{}, err
	}

	out := wpverify.Find(acct.Home, req.WebDir)
	out.Site = req.Site

	return out, nil
}

// Originals stores a part of the checksums for a run
// (site.scan.originals).
func (m *Manager) Originals(ctx context.Context, req agentapi.ScanOriginalsRequest) (agentapi.ScanOriginals, error) {
	if err := req.Validate(); err != nil {
		return agentapi.ScanOriginals{}, err
	}

	acct, err := m.Site(req.Site)
	if err != nil {
		return agentapi.ScanOriginals{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// A running scan reads the file.
	st, err := m.load()
	if err != nil {
		return agentapi.ScanOriginals{}, err
	}

	props, err := m.Ctl.Show(ctx, Unit(req.Site), "ActiveState")
	if err != nil {
		return agentapi.ScanOriginals{}, err
	}

	r, ok := st[req.Site]
	if m.phase(req.Site, props["ActiveState"], r, ok) == agentapi.ScanRunning {
		return agentapi.ScanOriginals{}, ErrBusy
	}

	if o := m.orig[req.Site]; req.Seq > 0 && o != (originals{id: req.ID, next: req.Seq}) {
		return agentapi.ScanOriginals{}, ErrNoOriginals
	}

	inv := wpverify.Find(acct.Home, req.WebDir)
	if inv.Dir == "" {
		return agentapi.ScanOriginals{}, fmt.Errorf("%w: no WordPress in the document root", ErrNoOriginals)
	}

	b, err := json.Marshal(wpverify.Originals{Dir: inv.Dir, Slug: req.Slug, Version: req.Version, Files: req.Files})
	if err != nil {
		return agentapi.ScanOriginals{}, fmt.Errorf("scanunit: %w", err)
	}

	if err := appendOriginals(m.OriginalsFile(req.Site), append(b, '\n'), req.Seq == 0, acct.GID); err != nil {
		// What is there may be cut: the run starts over.
		delete(m.orig, req.Site)

		return agentapi.ScanOriginals{}, err
	}

	if m.orig == nil {
		m.orig = map[string]originals{}
	}

	m.orig[req.Site] = originals{id: req.ID, next: req.Seq + 1}

	return agentapi.ScanOriginals{Next: req.Seq + 1}, nil
}

func appendOriginals(name string, b []byte, fresh bool, gid uint32) error {
	dir := filepath.Dir(name)

	// Explicit modes: the agent runs with UMask=0077, and the site user
	// must reach and read the file, as the list next to it.
	if err := errors.Join(os.MkdirAll(dir, 0o711), os.Chmod(dir, 0o711)); err != nil {
		return fmt.Errorf("scanunit: %w", err)
	}

	flags := os.O_WRONLY | os.O_APPEND

	if fresh {
		_ = os.Remove(name)
		flags |= os.O_CREATE | os.O_EXCL
	}

	f, err := os.OpenFile(name, flags, 0o600)
	if err != nil {
		return fmt.Errorf("scanunit: %w", err)
	}

	_, err = f.Write(b)
	if err = errors.Join(err, f.Chown(-1, int(gid)), f.Chmod(0o640), f.Close()); err != nil {
		return fmt.Errorf("scanunit: originals: %w", err)
	}

	return nil
}

// comparison is what the unit of a run compares, nil for nothing. Callers
// hold m.mu.
func (m *Manager) comparison(req agentapi.ScanStartRequest) (*Comparison, error) {
	only := m.Scanner != nil && !m.Scanner()

	if !req.Compare {
		if only {
			return nil, ErrEngineOff
		}

		return nil, nil //nolint:nilnil // nothing to compare is no error
	}

	if m.orig[req.Site].id != req.ID {
		return nil, ErrNoOriginals
	}

	return &Comparison{Exe: or(m.Exe, DefaultExe), Originals: m.OriginalsFile(req.Site), Log: m.LogFile(req.Site), Only: only}, nil
}

// addCompared adds what the comparison of a finished run found. A changed
// file is reported as such even when ClamAV flagged it, because that is
// what can be repaired; an added one keeps ClamAV's name for it.
func (m *Manager) addCompared(home string, out *agentapi.ScanStatus) {
	f, err := os.Open(m.LogFile(out.Site))
	if err != nil {
		return
	}
	defer f.Close()

	found, done := wpverify.ReadResult(f)
	if done == nil {
		return
	}

	out.Compared = done

	root, err := os.OpenRoot(home)
	if err != nil {
		out.Dropped += len(found)

		return
	}
	defer root.Close()

	at := make(map[string]int, len(out.Findings))
	for i, f := range out.Findings {
		at[f.Path] = i
	}

	// The unit's own sandboxed process wrote the lines, as the site user:
	// every path is checked like one of ClamAV's.
	for _, f := range found {
		sig := agentapi.SignatureModified
		if f.Added {
			sig = agentapi.SignatureAdded
		}

		if i, ok := at[f.Path]; ok {
			if !f.Added {
				out.Findings[i].Signature = sig
			}

			continue
		}

		if len(out.Findings) >= agentapi.MaxScanFindings || agentapi.ValidateScanPath(f.Path) != nil {
			out.Dropped++

			continue
		}

		sum, size, err := hashFile(root, f.Path)
		if err != nil {
			out.Dropped++

			continue
		}

		at[f.Path] = len(out.Findings)
		out.Findings = append(out.Findings, agentapi.ScanFinding{Path: f.Path, Signature: sig, SHA256: sum, Size: size})
	}
}
