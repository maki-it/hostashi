// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// neverBanKey is the settings key of fail2ban's never-block list (ADR-0078
// addendum 2), the JSON of []agentapi.NeverBanEntry; missing is empty.
const neverBanKey = "fail2ban.neverban"

// NeverBan returns the never-block list in the order the admin saved it.
func (s *Service) NeverBan(ctx context.Context) ([]agentapi.NeverBanEntry, error) {
	v, ok, err := s.st.Setting(ctx, neverBanKey)
	if err != nil || !ok {
		return []agentapi.NeverBanEntry{}, err
	}

	out := []agentapi.NeverBanEntry{}
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("hosting: %s: %w", neverBanKey, err)
	}

	return out, nil
}

// neverBanAddresses is the list as web.apply sends it: the addresses only.
func (s *Service) neverBanAddresses(ctx context.Context) ([]string, error) {
	list, err := s.NeverBan(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.Address)
	}

	return out, nil
}

// SetNeverBan replaces the never-block list, applies the web state (which
// writes fail2ban's ignoreip) and restores the old list if that fails. The
// addresses are stored in canonical form and the notes trimmed. Only
// admins reach it. An error for invalid input matches ErrInvalid and
// agentapi.ErrNeverBanRejected.
func (s *Service) SetNeverBan(ctx context.Context, actor int64, list []agentapi.NeverBanEntry) ([]agentapi.NeverBanEntry, error) {
	clean := make([]agentapi.NeverBanEntry, 0, len(list))
	for _, e := range list {
		clean = append(clean, agentapi.NeverBanEntry{Address: strings.TrimSpace(e.Address), Note: strings.TrimSpace(e.Note)})
	}

	if err := agentapi.ValidateNeverBanEntries(clean); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	for i := range clean {
		clean[i].Address = agentapi.CanonicalNeverBan(clean[i].Address)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.NeverBan(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.saveNeverBan(ctx, clean); err != nil {
		return nil, err
	}

	if err := s.applyWeb(ctx); err != nil {
		if rerr := s.saveNeverBan(context.WithoutCancel(ctx), old); rerr != nil {
			s.log.ErrorContext(ctx, "restore the never-block list after failed change", "err", rerr)
		}

		return nil, err
	}

	s.auditChange(ctx, actor, "firewall.never_block", "", nil, neverBanFields(old), neverBanFields(clean))

	return s.NeverBan(ctx)
}

func (s *Service) saveNeverBan(ctx context.Context, list []agentapi.NeverBanEntry) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}

	return s.st.SetSetting(ctx, neverBanKey, string(b))
}

// neverBanFields is the list for the audit diff: one line per entry.
func neverBanFields(list []agentapi.NeverBanEntry) map[string]string {
	lines := make([]string, 0, len(list))

	for _, e := range list {
		if e.Note != "" {
			lines = append(lines, e.Address+" ("+e.Note+")")
		} else {
			lines = append(lines, e.Address)
		}
	}

	return map[string]string{"entries": strings.Join(lines, ", ")}
}
