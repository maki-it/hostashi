// SPDX-License-Identifier: AGPL-3.0-or-later

package certs

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Adopt makes a live pair of another Hostashi server the live pair of
// name here, for an instance migration (ADR-0094): the key must match the
// leaf, the leaf must be valid now and name only valid host names. Trust
// is not checked, so an own certificate the admin accepted untrusted
// moves as it is; Info.Trusted says what it is. An older pair of name is
// replaced, a pending key or CSR is not touched. Nothing changes when a
// check fails.
func (s *Store) Adopt(name string, keyPEM, chainPEM []byte) (Info, error) {
	dir, err := s.siteDir(name)
	if err != nil {
		return Info{}, err
	}

	if len(chainPEM) == 0 || len(chainPEM) > agentapi.MaxCertChain || len(keyPEM) == 0 || len(keyPEM) > agentapi.MaxCertKey {
		return Info{}, fmt.Errorf("%w: size", ErrInvalid)
	}

	all, _, err := parseChain(chainPEM)
	if err != nil {
		return Info{}, err
	}

	key, err := parseAnyKey(keyPEM)
	if err != nil {
		return Info{}, err
	}

	if err := checkKey(key); err != nil {
		return Info{}, err
	}

	chain, err := orderChain(all, key)
	if err != nil {
		return Info{}, err
	}

	leaf := chain[0]

	now := s.now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return Info{}, fmt.Errorf("%w: certificate is not valid now", ErrInvalid)
	}

	names := hostNames(leaf)
	if err := checkDomains(names); err != nil {
		return Info{}, err
	}

	info := describe(chain, names)
	info.Trusted = s.verify(chain, now) == ""

	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Info{}, fmt.Errorf("certs: %w", err)
	}

	var clean []byte
	for _, c := range chain {
		clean = append(clean, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("certs: %w", err)
	}

	// As in Install: nginx reads the pair only on the next reload.
	if err := writeAtomic(s.KeyPath(name), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return Info{}, err
	}

	if err := writeAtomic(s.CertPath(name), clean); err != nil {
		return Info{}, err
	}

	return info, nil
}
