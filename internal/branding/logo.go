// SPDX-License-Identifier: AGPL-3.0-or-later

package branding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"image/png"
	"io"
	"strings"
)

const (
	// MaxLogoBytes bounds an uploaded logo and the stored one.
	MaxLogoBytes = 512 << 10
	// maxLogoSide bounds a PNG before it is decoded (a small file can
	// describe a huge image).
	maxLogoSide = 1024
	// maxSVGDepth bounds the nesting of an SVG.
	maxSVGDepth = 100

	typePNG = "image/png"
	typeSVG = "image/svg+xml"
	svgNS   = "http://www.w3.org/2000/svg"
)

// LogoCSP is the policy the logo is served with. An SVG is a document that
// can carry scripts; opened directly, this one runs none, loads nothing and
// has an origin of its own (ADR-0104).
const LogoCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

// Logo is a checked logo, ready to store and serve.
type Logo struct {
	Data   []byte
	Type   string
	SHA256 string
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// ParseLogo checks an uploaded PNG or SVG. The content decides, not a file
// name. A PNG is decoded and encoded again, so nothing else in the file
// survives; an SVG stays as it is, LogoCSP is its boundary.
func ParseLogo(data []byte) (Logo, error) {
	if len(data) > MaxLogoBytes {
		return Logo{}, fmt.Errorf("%w: the logo must be at most 512 KiB", ErrInvalid)
	}

	var typ string

	if bytes.HasPrefix(data, pngMagic) {
		out, err := recodePNG(data)
		if err != nil {
			return Logo{}, err
		}

		data, typ = out, typePNG
	} else {
		if err := checkSVG(data); err != nil {
			return Logo{}, err
		}

		typ = typeSVG
	}

	sum := sha256.Sum256(data)

	return Logo{Data: data, Type: typ, SHA256: hex.EncodeToString(sum[:])}, nil
}

func recodePNG(data []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: the PNG is damaged", ErrInvalid)
	}

	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxLogoSide || cfg.Height > maxLogoSide {
		return nil, fmt.Errorf("%w: a PNG logo must be at most %d x %d pixels", ErrInvalid, maxLogoSide, maxLogoSide)
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: the PNG is damaged", ErrInvalid)
	}

	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode logo: %w", err)
	}

	if out.Len() > MaxLogoBytes {
		return nil, fmt.Errorf("%w: the logo must be at most 512 KiB", ErrInvalid)
	}

	return out.Bytes(), nil
}

func checkSVG(data []byte) error {
	notSVG := fmt.Errorf("%w: the logo must be a PNG or SVG file", ErrInvalid)
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, root := 0, false

	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if !root || depth != 0 {
				return notSVG
			}

			return nil
		}

		if err != nil {
			if root {
				return fmt.Errorf("%w: the SVG is not well-formed XML in UTF-8", ErrInvalid)
			}

			return notSVG
		}

		switch t := tok.(type) {
		case xml.Directive:
			return fmt.Errorf("%w: the SVG has a DOCTYPE; save it without one", ErrInvalid)
		case xml.StartElement:
			if depth == 0 {
				if root || t.Name.Local != "svg" || t.Name.Space != svgNS {
					return notSVG
				}

				root = true
			}

			if depth++; depth > maxSVGDepth {
				return fmt.Errorf("%w: the SVG is nested too deeply", ErrInvalid)
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(strings.TrimPrefix(string(t), "\ufeff")) != "" {
				return notSVG
			}
		}
	}
}
