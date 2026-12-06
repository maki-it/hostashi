// SPDX-License-Identifier: AGPL-3.0-or-later

package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestAdopt(t *testing.T) {
	ca := newCA(t)
	s := trustingStore(t, ca)
	now := time.Now()

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf := ca.issue(t, &key.PublicKey, leafOpts{names: []string{"shop.example.com", "www.shop.example.com"}, nb: now.Add(-time.Hour), na: now.Add(2 * time.Hour)})

	// SEC 1 key and the CA first, as an own certificate may be stored.
	ecDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	sec1 := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER})

	// Valid for two more hours only: Upload would refuse it, a move keeps it.
	info, err := s.Adopt("shop", sec1, append(ca.pem(), leaf...))
	if err != nil {
		t.Fatal(err)
	}

	if !info.Trusted || !slices.Equal(info.Domains, []string{"shop.example.com", "www.shop.example.com"}) || !info.NotAfter.Equal(now.Add(2*time.Hour).Truncate(time.Second)) {
		t.Fatalf("info %+v", info)
	}

	b, err := os.ReadFile(s.CertPath("shop"))
	if err != nil || !strings.HasPrefix(string(b), string(leaf)) {
		t.Fatalf("leaf is not first: %v", err)
	}

	if k, err := os.ReadFile(s.KeyPath("shop")); err != nil || !strings.HasPrefix(string(k), "-----BEGIN PRIVATE KEY-----") {
		t.Fatalf("key not PKCS #8: %v", err)
	}

	if ok, err := s.Covers("shop", []string{"www.shop.example.com"}); err != nil || !ok {
		t.Fatalf("covers: %v %v", ok, err)
	}

	// An untrusted certificate moves as it is.
	other := newCA(t)
	k2, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	own := other.issue(t, &k2.PublicKey, leafOpts{names: []string{"panel.example.com"}, nb: now.Add(-time.Hour), na: now.Add(time.Hour)})

	if info, err := s.Adopt(agentapi.PanelCert, pkcs8(t, k2), own); err != nil || info.Trusted {
		t.Fatalf("untrusted: %+v %v", info, err)
	}
}

func TestAdoptRejects(t *testing.T) {
	ca := newCA(t)
	s := trustingStore(t, ca)
	now := time.Now()

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	good := ca.issue(t, &key.PublicKey, leafOpts{names: []string{"shop.example.com"}, nb: now.Add(-time.Hour), na: now.Add(time.Hour)})
	expired := ca.issue(t, &key.PublicKey, leafOpts{names: []string{"shop.example.com"}, nb: now.Add(-2 * time.Hour), na: now.Add(-time.Hour)})
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	for name, c := range map[string]struct {
		name       string
		key, chain []byte
		want       error
	}{
		"bad name":     {"../etc", pkcs8(t, key), good, ErrInvalid},
		"expired":      {"shop", pkcs8(t, key), expired, ErrInvalid},
		"other key":    {"shop", pkcs8(t, other), good, ErrKeyMismatch},
		"no key":       {"shop", nil, good, ErrInvalid},
		"no chain":     {"shop", pkcs8(t, key), nil, ErrInvalid},
		"key in chain": {"shop", pkcs8(t, key), append(good, pkcs8(t, key)...), ErrInvalid},
		"huge chain":   {"shop", pkcs8(t, key), make([]byte, agentapi.MaxCertChain+1), ErrInvalid},
	} {
		if _, err := s.Adopt(c.name, c.key, c.chain); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := s.Live("shop"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a refused pair was stored: %v", err)
	}
}
