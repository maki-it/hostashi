// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/certs"
)

// pair returns a self-signed key and certificate for name, valid until na.
func pair(t *testing.T, domain string, na time.Time) ([]byte, []byte) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: na,
	}, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: domain}}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	kder, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func writeOld(t *testing.T, dir, name string, files map[string][]byte) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}

	for f, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFetchAndAdoptCerts(t *testing.T) {
	ctx := t.Context()
	old := filepath.Join(t.TempDir(), "tls")
	later := time.Now().Add(30 * 24 * time.Hour)

	shopKey, shopCert := pair(t, "shop.example.com", later)
	panelKey, panelCert := pair(t, "panel.example.com", later)
	oldKey, oldCert := pair(t, "old.example.com", time.Now().Add(time.Minute))
	otherKey, _ := pair(t, "shop.example.com", later)

	writeOld(t, old, "shop", map[string][]byte{pairKey: shopKey, pairCert: shopCert, "pending.key": otherKey})
	writeOld(t, old, agentapi.PanelCert, map[string][]byte{pairKey: panelKey, pairCert: panelCert})
	writeOld(t, old, "blog", map[string][]byte{pairKey: otherKey, pairCert: shopCert}) // key of another cert
	writeOld(t, old, "keyonly", map[string][]byte{pairKey: shopKey})
	writeOld(t, old, "Bad Name", map[string][]byte{pairKey: shopKey, pairCert: shopCert})
	writeOld(t, old, "big", map[string][]byte{pairKey: shopKey, pairCert: make([]byte, agentapi.MaxCertChain+1)})
	writeOld(t, old, "short", map[string][]byte{pairKey: oldKey, pairCert: oldCert})
	writeOld(t, old, "linked", nil)

	if err := os.Symlink(filepath.Join(old, "shop", pairKey), filepath.Join(old, "linked", pairKey)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(old, "linked", pairCert), shopCert, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(old, "stray.pem"), shopCert, 0o600); err != nil {
		t.Fatal(err)
	}

	c, closer, err := pipeSFTP(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer closer.Close()

	agentDir := t.TempDir()
	staging := filepath.Join(agentDir, certsDir)

	// A run before left a pair behind; it goes.
	writeOld(t, staging, "gone", map[string][]byte{pairKey: shopKey, pairCert: shopCert})

	n, err := fetchCerts(ctx, c, old, staging)
	if err != nil || n != 4 {
		t.Fatalf("fetched %d: %v", n, err)
	}

	if fi, err := os.Stat(staging); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("staging %v %v", fi, err)
	}

	for _, name := range []string{"gone", "keyonly", "big", "linked"} {
		if _, err := os.Stat(filepath.Join(staging, name)); !os.IsNotExist(err) {
			t.Errorf("%s fetched: %v", name, err)
		}
	}

	if fi, err := os.Stat(filepath.Join(staging, "shop", pairKey)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key %v %v", fi, err)
	}

	if _, err := os.Stat(filepath.Join(staging, "shop", "pending.key")); !os.IsNotExist(err) {
		t.Fatalf("pending key fetched: %v", err)
	}

	// Short validity is no reason to leave a certificate behind; the
	// renewal after close replaces it.
	a := &ImportAgent{Dir: agentDir}
	st := &certs.Store{Dir: filepath.Join(t.TempDir(), "tls")}

	got, err := a.AdoptCerts(st, []string{"shop", agentapi.PanelCert, "blog", "short", "nocert"})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"shop": "ok", agentapi.PanelCert: "ok", "blog": "error", "short": "ok", "nocert": "missing"}

	for _, r := range got.Certs {
		state := "ok"

		switch {
		case r.Missing:
			state = "missing"
		case r.Error != "":
			state = "error"
		}

		if state != want[r.Name] {
			t.Errorf("%s: %s (%+v)", r.Name, state, r)
		}
	}

	if len(got.Certs) != 5 || got.Certs[0].Domains[0] != "shop.example.com" || got.Certs[0].NotAfter.IsZero() {
		t.Fatalf("certs %+v", got.Certs)
	}

	if ok, err := st.Covers("shop", []string{"shop.example.com"}); err != nil || !ok {
		t.Fatalf("shop not live: %v %v", ok, err)
	}

	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf("staging left: %v", err)
	}

	if _, err := a.AdoptCerts(st, []string{"shop"}); !errors.Is(err, ErrNoCerts) {
		t.Fatalf("second adopt: %v", err)
	}
}

func TestFetchCertsWithoutStore(t *testing.T) {
	c, closer, err := pipeSFTP(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	defer closer.Close()

	staging := filepath.Join(t.TempDir(), certsDir)

	if n, err := fetchCerts(t.Context(), c, filepath.Join(t.TempDir(), "none"), staging); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}

	if _, err := os.Stat(staging); err != nil {
		t.Fatalf("empty staging missing: %v", err)
	}
}
