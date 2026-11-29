// SPDX-License-Identifier: AGPL-3.0-or-later

package certs

import (
	"errors"
	"fmt"
	"os"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Copy makes the live pair of from also the live pair of to, so a parked
// domain keeps the certificate of the site it came from (ADR-0048
// addendum 1). The certificate must be valid now and for MinValidity, and cover every name in
// domains; otherwise nothing changes. An older pair of to is replaced, a
// pending key or CSR of to is not touched. The result is described as by
// Details.
func (s *Store) Copy(from, to string, domains []string) (Info, error) {
	if from == to {
		return Info{}, fmt.Errorf("%w: copy onto itself", ErrInvalid)
	}

	if _, err := s.siteDir(from); err != nil {
		return Info{}, err
	}

	dir, err := s.siteDir(to)
	if err != nil {
		return Info{}, err
	}

	if err := checkDomains(domains); err != nil {
		return Info{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	chain, err := s.liveChain(from)
	if err != nil {
		return Info{}, err
	}

	leaf := chain[0]

	now := s.now()
	if now.Before(leaf.NotBefore) || !now.Add(MinValidity).Before(leaf.NotAfter) {
		return Info{}, ErrValidity
	}

	if missing := agentapi.MissingNames(hostNames(leaf), domains); len(missing) > 0 {
		return Info{}, &MissingNamesError{Names: missing}
	}

	keyPEM, err := os.ReadFile(s.KeyPath(from))
	if errors.Is(err, os.ErrNotExist) {
		return Info{}, ErrNotFound
	}

	if err != nil {
		return Info{}, fmt.Errorf("certs: %w", err)
	}

	certPEM, err := os.ReadFile(s.CertPath(from))
	if err != nil {
		return Info{}, fmt.Errorf("certs: %w", err)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("certs: %w", err)
	}

	// Key first, as Install does: a crash in between leaves a mismatch
	// that nginx -t rejects, and the parked domain gets a new certificate.
	if err := writeAtomic(s.KeyPath(to), keyPEM); err != nil {
		return Info{}, err
	}

	if err := writeAtomic(s.CertPath(to), certPEM); err != nil {
		return Info{}, err
	}

	info := describe(chain, hostNames(leaf))
	info.Trusted = s.verify(chain, now) == ""

	return info, nil
}
