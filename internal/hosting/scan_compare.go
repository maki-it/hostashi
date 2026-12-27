// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/wporg"
)

// Comparing WordPress and its plugins with the originals (ADR-0103). It is
// part of every scan of a whole site and the only part while ClamAV is
// off. Before the scan starts, the panel asks the agent what is installed,
// gets the published checksums and hands them to the agent.

// Errors of restoring an original.
var (
	// ErrNotModified: the finding is not a changed file of WordPress or a
	// plugin.
	ErrNotModified = errors.New("hosting: only a changed file of WordPress or a plugin has an original")
	// ErrNoOriginal: WordPress.org does not have the file for the version
	// that is installed now.
	ErrNoOriginal = errors.New("hosting: WordPress.org has no original of this file")
	// ErrOriginalSize: the original is too large to be sent to the agent.
	ErrOriginalSize = errors.New("hosting: the original of this file is too large")
	// ErrWordPressOrg: WordPress.org did not answer.
	ErrWordPressOrg = errors.New("hosting: WordPress.org could not be reached")
)

// CompareAgent is the part of the agent the comparison uses.
type CompareAgent interface {
	ScanInventory(ctx context.Context, req agentapi.ScanInventoryRequest) (agentapi.ScanInventory, error)
	ScanOriginals(ctx context.Context, req agentapi.ScanOriginalsRequest) (agentapi.ScanOriginals, error)
	ScanReplace(ctx context.Context, req agentapi.ScanReplaceRequest) (agentapi.ScanReplaced, error)
}

// WordPressOriginals is what WordPress.org published (wporg.Source).
type WordPressOriginals interface {
	Files(ctx context.Context, v wporg.Version) ([]agentapi.OriginalFile, error)
	File(ctx context.Context, v wporg.Version, name string, limit int64) ([]byte, error)
}

// ScanInventory calls site.scan.inventory.
func (a RPCAgent) ScanInventory(ctx context.Context, req agentapi.ScanInventoryRequest) (agentapi.ScanInventory, error) {
	return agentapi.ScanInventoryOp.Call(ctx, a.C, req)
}

// ScanOriginals calls site.scan.originals.
func (a RPCAgent) ScanOriginals(ctx context.Context, req agentapi.ScanOriginalsRequest) (agentapi.ScanOriginals, error) {
	return agentapi.ScanOriginalsOp.Call(ctx, a.C, req)
}

// ScanReplace calls site.scan.replace.
func (a RPCAgent) ScanReplace(ctx context.Context, req agentapi.ScanReplaceRequest) (agentapi.ScanReplaced, error) {
	return agentapi.ScanReplaceOp.Call(ctx, a.C, req)
}

// EnableCompare makes the scans compare WordPress with the originals.
func (s *Service) EnableCompare(a CompareAgent, o WordPressOriginals) { s.compare, s.originals = a, o }

// wordPressSeen remembers for a short time which sites have a WordPress,
// because the scan page asks every second while a scan runs.
type wordPressSeen struct {
	mu sync.Mutex
	at map[string]wordPressSeenAt
}

type wordPressSeenAt struct {
	found bool
	when  time.Time
}

const wordPressSeenFor = 30 * time.Second

// inventory asks the agent what WordPress a site has.
func (s *Service) inventory(ctx context.Context, site store.Site) (agentapi.ScanInventory, error) {
	if s.compare == nil || site.Type != store.SiteTypePHP {
		return agentapi.ScanInventory{}, nil
	}

	inv, err := s.compare.ScanInventory(ctx, agentapi.ScanInventoryRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return agentapi.ScanInventory{}, err
	}

	s.wpSeen.mu.Lock()
	defer s.wpSeen.mu.Unlock()

	if s.wpSeen.at == nil {
		s.wpSeen.at = map[string]wordPressSeenAt{}
	}

	s.wpSeen.at[site.Name] = wordPressSeenAt{found: inv.Dir != "", when: s.now()}

	return inv, nil
}

// comparable reports whether a site has a WordPress to compare. An agent
// that does not answer counts as no.
func (s *Service) comparable(ctx context.Context, site store.Site) bool {
	s.wpSeen.mu.Lock()
	seen := s.wpSeen.at[site.Name]
	s.wpSeen.mu.Unlock()

	if age := s.now().Sub(seen.when); age >= 0 && age < wordPressSeenFor {
		return seen.found
	}

	inv, err := s.inventory(ctx, site)
	if err != nil {
		s.log.WarnContext(ctx, "look for WordPress", "site", site.Name, "err", err)
	}

	return inv.Dir != ""
}

// maxOriginalsBytes bounds one part of the checksums, which must fit into
// a message to the agent.
const maxOriginalsBytes = 2 << 20

// prepareCompare gets the originals of what a site has and hands them to
// the agent for run id. send reports whether there is anything to compare.
// The result names every part of WordPress; those the scan compares have
// the state CompareFailed until it has.
func (s *Service) prepareCompare(ctx context.Context, site store.Site, id int64) (c *store.ScanCompare, send bool, err error) {
	if s.compare == nil {
		return nil, false, nil
	}

	inv, err := s.inventory(ctx, site)
	if err != nil {
		return nil, false, err
	}

	c = &store.ScanCompare{Dir: inv.Dir, Items: []store.CompareItem{}}
	if inv.Dir == "" {
		return c, false, nil
	}

	seq, down := 0, false

	add := func(v wporg.Version, state string) error {
		if state == "" {
			state = store.CompareUnreachable

			// One plugin is enough to find out that nobody answers.
			if !down {
				files, err := s.originals.Files(ctx, v)

				switch {
				case errors.Is(err, wporg.ErrUnknown):
					state = store.CompareUnknown
				case err != nil:
					s.log.WarnContext(ctx, "checksums from WordPress.org", "plugin", v.Slug, "version", v.Version, "err", err)

					down = ctx.Err() != nil || unreachable(err)
				default:
					for _, part := range splitOriginals(files) {
						if _, err := s.compare.ScanOriginals(ctx, agentapi.ScanOriginalsRequest{
							Site: site.Name, ID: id, WebDir: site.WebDir, Seq: seq, Slug: v.Slug, Version: v.Version, Files: part,
						}); err != nil {
							return err
						}

						seq++
					}

					state = store.CompareFailed
				}
			}
		}

		c.Items = append(c.Items, store.CompareItem{Slug: v.Slug, Version: v.Version, State: state})

		return nil
	}

	state := ""
	if inv.Version == "" {
		state = store.CompareNoVersion
	}

	if err := add(wporg.Version{Version: inv.Version, Locale: inv.Locale}, state); err != nil {
		return nil, false, err
	}

	for _, p := range inv.Plugins {
		state := ""

		switch {
		case p.Elsewhere:
			state = store.CompareElsewhere
		case p.Version == "":
			state = store.CompareNoVersion
		}

		if err := add(wporg.Version{Slug: p.Slug, Version: p.Version}, state); err != nil {
			return nil, false, err
		}
	}

	return c, seq > 0, nil
}

// unreachable reports whether an error says that WordPress.org as a whole
// does not answer, and not that one answer was bad.
func unreachable(err error) bool {
	var t interface{ Timeout() bool }

	return errors.As(err, &t)
}

// splitOriginals cuts the files of a version into parts for the agent.
func splitOriginals(files []agentapi.OriginalFile) [][]agentapi.OriginalFile {
	var out [][]agentapi.OriginalFile

	start, size := 0, 0

	for i, f := range files {
		n := len(f.Path) + 16
		for _, s := range f.Sums {
			n += len(s) + 3
		}

		if i > start && (i-start == agentapi.MaxOriginalFiles || size+n > maxOriginalsBytes) {
			out = append(out, files[start:i])
			start, size = i, 0
		}

		size += n
	}

	return append(out, files[start:])
}

// compared fills in what a finished scan says about the comparison.
func compared(c *store.ScanCompare, st agentapi.ScanStatus) *store.ScanCompare {
	if c == nil {
		return nil
	}

	c.Only = st.CompareOnly

	if st.Compared == nil {
		return c
	}

	c.Skipped = st.Compared.Skipped

	for _, r := range st.Compared.Components {
		i := slices.IndexFunc(c.Items, func(it store.CompareItem) bool {
			return it.Slug == r.Slug && it.Version == r.Version && it.State == store.CompareFailed
		})
		if i < 0 {
			continue
		}

		switch r.Result {
		case agentapi.CompareDone, agentapi.CompareDiffers, agentapi.CompareChanged:
			c.Items[i].State = r.Result
		}
	}

	return c
}

// OriginalFinding puts the file WordPress.org published in place of a
// changed one. The changed file goes to the quarantine.
func (s *Service) OriginalFinding(ctx context.Context, actor int64, name string, id int64) (store.ScanFinding, error) {
	if s.scans == nil {
		return store.ScanFinding{}, ErrNoScans
	}

	site, f, err := s.scanFinding(ctx, name, id)
	if err != nil {
		return store.ScanFinding{}, err
	}

	if s.compare == nil {
		return store.ScanFinding{}, ErrNoScans
	}

	if f.Signature != agentapi.SignatureModified {
		return store.ScanFinding{}, ErrNotModified
	}

	switch f.State {
	case store.FindingOpen, store.FindingIgnored, store.FindingRestored:
	default:
		return store.ScanFinding{}, ErrFindingState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return store.ScanFinding{}, err
	}

	inv, err := s.inventory(ctx, site)
	if err != nil {
		return store.ScanFinding{}, err
	}

	v, file, ok := originalOf(inv, f.Path)
	if !ok {
		return store.ScanFinding{}, ErrNoOriginal
	}

	content, err := s.originals.File(ctx, v, file, agentapi.MaxReplaceSize)

	switch {
	case errors.Is(err, wporg.ErrUnknown), errors.Is(err, wporg.ErrNoFile):
		return store.ScanFinding{}, ErrNoOriginal
	case errors.Is(err, wporg.ErrTooLarge):
		return store.ScanFinding{}, ErrOriginalSize
	case err != nil:
		s.log.WarnContext(ctx, "original from WordPress.org", "plugin", v.Slug, "version", v.Version, "err", err)

		return store.ScanFinding{}, ErrWordPressOrg
	}

	res, err := s.compare.ScanReplace(ctx, agentapi.ScanReplaceRequest{Site: site.Name, Path: f.Path, SHA256: f.SHA256, Content: content})
	if err != nil {
		if isCode(err, agentrpc.CodePrecondition) {
			_ = s.st.SetScanFindingState(ctx, site.ID, f.ID, f.State, store.FindingGone, "", actor, s.now())
		}

		return store.ScanFinding{}, err
	}

	if err := s.st.ReplaceScanFinding(ctx, site.ID, f.ID, f.State, res.Item.ID, res.SHA256, actor, s.now()); err != nil {
		return store.ScanFinding{}, err
	}

	s.audit(ctx, actor, "site.malware_scan.original", site.Name, map[string]string{"path": f.Path, "sha256": f.SHA256, "original": res.SHA256})

	return s.st.ScanFinding(ctx, site.ID, f.ID)
}

// originalOf names the published file at a path of the home, for the
// versions that are installed now.
func originalOf(inv agentapi.ScanInventory, p string) (v wporg.Version, file string, ok bool) {
	file, ok = strings.CutPrefix(p, inv.Dir+"/")
	if inv.Dir == "" || !ok {
		return wporg.Version{}, "", false
	}

	if rest, in := strings.CutPrefix(file, "wp-content/plugins/"); in {
		if slug, sub, in := strings.Cut(rest, "/"); in {
			i := slices.IndexFunc(inv.Plugins, func(p agentapi.ScanPlugin) bool { return p.Slug == slug })
			if i < 0 || inv.Plugins[i].Version == "" || inv.Plugins[i].Elsewhere {
				return wporg.Version{}, "", false
			}

			return wporg.Version{Slug: slug, Version: inv.Plugins[i].Version}, sub, true
		}
	}

	return wporg.Version{Version: inv.Version, Locale: inv.Locale}, file, inv.Version != ""
}
