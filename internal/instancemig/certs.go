// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/pkg/sftp"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/certs"
)

// RemoteCertsDir is the old agent's certificate store (certs.Store.Dir).
const RemoteCertsDir = "/var/lib/hostashi-agent/tls"

// certsDir holds the fetched pairs below the agent's record directory,
// root-only, until instance.certs.adopt takes them.
const certsDir = "tls"

// Names of a live pair in the certificate store.
const (
	pairKey  = "key.pem"
	pairCert = "cert.pem"
)

// ErrNoCerts means no fetched certificate pairs wait.
var ErrNoCerts = errors.New("instancemig: no certificates fetched from the old server")

// fetchCerts copies the live pairs of the old agent's certificate store,
// byte for byte, into dir (replaced, root, 0700). It runs as root before
// the drop: the private keys must stay root-only on this server too. It
// parses nothing: names are checked as strings, sizes are bounded, and
// only regular files are read; the agent checks the pairs when it adopts
// them, as it checks an uploaded certificate. A name without a complete
// pair is skipped. A missing store is no error.
func fetchCerts(ctx context.Context, c *sftp.Client, remote, dir string) (int, error) {
	if err := os.RemoveAll(dir); err != nil {
		return 0, fmt.Errorf("instancemig: %w", err)
	}

	if err := os.Mkdir(dir, 0o700); err != nil {
		return 0, fmt.Errorf("instancemig: %w", err)
	}

	entries, err := c.ReadDir(remote)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("the old server's certificates: %w", err)
	}

	if len(entries) > 2*agentapi.MaxInstanceCerts {
		return 0, fmt.Errorf("the old server's certificate store has %d entries, more than %d", len(entries), 2*agentapi.MaxInstanceCerts)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, fmt.Errorf("instancemig: %w", err)
	}
	defer root.Close()

	n := 0

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return n, err
		}

		name := e.Name()
		if !e.IsDir() || agentapi.ValidateCertName(name) != nil {
			continue
		}

		key, kerr := readPairFile(c, path.Join(remote, name, pairKey), agentapi.MaxCertKey)
		chain, cerr := readPairFile(c, path.Join(remote, name, pairCert), agentapi.MaxCertChain)

		if kerr != nil || cerr != nil {
			clear(key)

			continue
		}

		err := writePair(root, name, key, chain)
		clear(key)

		if err != nil {
			return n, err
		}

		n++
	}

	return n, nil
}

// readPairFile reads one file of a pair; a missing, special or too large
// file is an error the caller skips.
func readPairFile(c *sftp.Client, p string, limit int64) ([]byte, error) {
	fi, err := c.Lstat(p)
	if err != nil {
		return nil, err
	}

	if !fi.Mode().IsRegular() || fi.Size() == 0 || fi.Size() > limit {
		return nil, fmt.Errorf("%s is not a certificate file", p)
	}

	return readRemote(c, p, limit)
}

func writePair(root *os.Root, name string, key, chain []byte) error {
	if err := root.Mkdir(name, 0o700); err != nil {
		return fmt.Errorf("instancemig: %w", err)
	}

	for file, b := range map[string][]byte{pairKey: key, pairCert: chain} {
		if err := root.WriteFile(name+"/"+file, b, 0o600); err != nil {
			return fmt.Errorf("instancemig: %w", err)
		}
	}

	return nil
}

// AdoptCerts makes the fetched pairs of names live in st (ADR-0094) and
// then removes every fetched pair. It answers ErrNoCerts when none wait,
// and ErrBusy while an import runs.
func (a *ImportAgent) AdoptCerts(st *certs.Store, names []string) (agentapi.InstanceCertsAdopted, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if held(filepath.Join(a.Dir, lockName)) {
		return agentapi.InstanceCertsAdopted{}, ErrBusy
	}

	dir := filepath.Join(a.Dir, certsDir)

	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return agentapi.InstanceCertsAdopted{}, ErrNoCerts
	}

	if err != nil {
		return agentapi.InstanceCertsAdopted{}, fmt.Errorf("instancemig: %w", err)
	}

	out := agentapi.InstanceCertsAdopted{Certs: make([]agentapi.InstanceCert, 0, len(names))}

	for _, name := range names {
		out.Certs = append(out.Certs, adoptOne(root, st, name))
	}

	_ = root.Close()

	if err := os.RemoveAll(dir); err != nil {
		return out, fmt.Errorf("instancemig: remove the fetched certificates: %w", err)
	}

	return out, nil
}

func adoptOne(root *os.Root, st *certs.Store, name string) agentapi.InstanceCert {
	c := agentapi.InstanceCert{Name: name}

	key, err := root.ReadFile(name + "/" + pairKey)
	if err != nil {
		c.Missing = true

		return c
	}
	defer clear(key)

	chain, err := root.ReadFile(name + "/" + pairCert)
	if err != nil {
		c.Missing = true

		return c
	}

	info, err := st.Adopt(name, key, chain)
	if err != nil {
		c.Error = err.Error()

		return c
	}

	c.Domains, c.NotAfter, c.Trusted = info.Domains, info.NotAfter, info.Trusted

	return c
}
