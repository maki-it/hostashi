// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/emersion/go-msgauth/dkim"
)

// The DKIM selector (ADR-0097 point 8). Only RSA: every receiver checks
// it, while Ed25519 (RFC 8463) is still ignored by large mailbox
// providers and would cost customers a second DNS record (Kim,
// 2026-12-09).
const (
	SelectorRSA = "hostashi"
	rsaBits     = 2048
)

// signedHeaders are the header fields a signature covers.
var signedHeaders = []string{
	"From", "Reply-To", "Subject", "Date", "To", "Cc", "Message-ID", "In-Reply-To", "References",
	"MIME-Version", "Content-Type", "Content-Transfer-Encoding",
}

// KeyPair is a domain's DKIM key, PKCS #8 DER.
type KeyPair struct {
	RSA []byte
}

// NewKeyPair creates the key of a domain.
func NewKeyPair() (KeyPair, error) {
	rk, err := rsa.GenerateKey(rand.Reader, rsaBits)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	r, err := x509.MarshalPKCS8PrivateKey(rk)
	if err != nil {
		return KeyPair{}, fmt.Errorf("sitemail: %w", err)
	}

	return KeyPair{RSA: r}, nil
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

// Sign adds the RSA signature of domain to a CRLF message.
func Sign(data []byte, domain string, keys KeyPair) ([]byte, error) {
	s, err := signer(keys.RSA)
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer

	err = dkim.Sign(&out, bytes.NewReader(data), &dkim.SignOptions{
		Domain: domain, Selector: SelectorRSA, Signer: s, Hash: crypto.SHA256,
		HeaderCanonicalization: dkim.CanonicalizationRelaxed, BodyCanonicalization: dkim.CanonicalizationRelaxed,
		HeaderKeys: signedHeaders,
	})
	if err != nil {
		return nil, fmt.Errorf("sitemail: DKIM: %w", err)
	}

	return out.Bytes(), nil
}

// Record is a DNS TXT record to publish.
type Record struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DKIMRecords returns the TXT record of a domain's key.
func DKIMRecords(domain string, keys KeyPair) ([]Record, error) {
	s, err := signer(keys.RSA)
	if err != nil {
		return nil, err
	}

	pub, err := x509.MarshalPKIXPublicKey(s.Public())
	if err != nil {
		return nil, fmt.Errorf("sitemail: %w", err)
	}

	return []Record{{
		Name:  SelectorRSA + "._domainkey." + domain,
		Value: "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(pub),
	}}, nil
}
