// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/emersion/go-msgauth/dkim"
)

// The DKIM selectors (ADR-0097 point 8): RSA, which every receiver
// checks, and Ed25519 (RFC 8463) next to it.
const (
	SelectorRSA     = "hostashi"
	SelectorEd25519 = "hostashi-ed"
	rsaBits         = 2048
)

// signedHeaders are the header fields a signature covers.
var signedHeaders = []string{
	"From", "Reply-To", "Subject", "Date", "To", "Cc", "Message-ID", "In-Reply-To", "References",
	"MIME-Version", "Content-Type", "Content-Transfer-Encoding",
}

// KeyPair is a domain's DKIM keys, PKCS #8 DER.
type KeyPair struct {
	RSA, Ed25519 []byte
}

// NewKeyPair creates the keys of a domain.
func NewKeyPair() (KeyPair, error) {
	rk, err := rsa.GenerateKey(rand.Reader, rsaBits)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	_, ek, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	r, err := x509.MarshalPKCS8PrivateKey(rk)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	e, err := x509.MarshalPKCS8PrivateKey(ek)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	return KeyPair{RSA: r, Ed25519: e}, nil
}

func signer(der []byte) (crypto.Signer, error) {
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	s, ok := k.(crypto.Signer)
	if !ok {
		return nil, errors.New("sitemail: not a signing key")
	}

	return s, nil
}

// Sign adds the RSA and the Ed25519 signature of domain to a CRLF
// message.
func Sign(data []byte, domain string, keys KeyPair) ([]byte, error) {
	for _, k := range []struct {
		der      []byte
		selector string
	}{{keys.Ed25519, SelectorEd25519}, {keys.RSA, SelectorRSA}} {
		s, err := signer(k.der)
		if err != nil {
			return nil, err
		}

		var out bytes.Buffer

		err = dkim.Sign(&out, bytes.NewReader(data), &dkim.SignOptions{
			Domain: domain, Selector: k.selector, Signer: s, Hash: crypto.SHA256,
			HeaderCanonicalization: dkim.CanonicalizationRelaxed, BodyCanonicalization: dkim.CanonicalizationRelaxed,
			HeaderKeys: signedHeaders,
		})
		if err != nil {
			return nil, fmt.Errorf("sitemail: DKIM: %w", err)
		}

		data = out.Bytes()
	}

	return data, nil
}

// Record is a DNS TXT record to publish.
type Record struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DKIMRecords returns the two TXT records of a domain's keys.
func DKIMRecords(domain string, keys KeyPair) ([]Record, error) {
	out := make([]Record, 0, 2)

	for _, k := range []struct {
		der      []byte
		selector string
		alg      string
	}{{keys.RSA, SelectorRSA, "rsa"}, {keys.Ed25519, SelectorEd25519, "ed25519"}} {
		s, err := signer(k.der)
		if err != nil {
			return nil, err
		}

		var pub []byte

		switch p := s.Public().(type) {
		case ed25519.PublicKey:
			pub = p
		default:
			pub, err = x509.MarshalPKIXPublicKey(p)
			if err != nil {
				return nil, fmt.Errorf("sitemail: %w", err)
			}
		}

		out = append(out, Record{
			Name:  k.selector + "._domainkey." + domain,
			Value: "v=DKIM1; k=" + k.alg + "; p=" + base64.StdEncoding.EncodeToString(pub),
		})
	}

	return out, nil
}
