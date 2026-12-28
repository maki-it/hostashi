// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"

	"github.com/maki-it/hostashi/internal/branding"
)

// brandMeta is what the frontend reads from <meta name="hostashi-brand">
// before its first frame (web/src/branding.ts).
type brandMeta struct {
	Name       string `json:"name,omitempty"`
	Logo       string `json:"logo,omitempty"`
	SupportURL string `json:"supportUrl,omitempty"`
	ImprintURL string `json:"imprintUrl,omitempty"`
	PrivacyURL string `json:"privacyUrl,omitempty"`
	HideDocs   bool   `json:"hideDocs,omitempty"`
}

var (
	titleTag = []byte("<title>" + branding.DefaultName + "</title>")
	headEnd  = []byte("</head>")
	iconLink = regexp.MustCompile(`\s*<link rel="(?:icon|apple-touch-icon)"[^>]*>`)
)

// brandIndex writes the operator's brand (ADR-0104) into index.html, so the
// login page shows it without another request and nothing flashes. Without
// a brand the page stays as built. Every value is escaped.
func brandIndex(page []byte, b branding.Brand) []byte {
	if b == (branding.Brand{}) {
		return page
	}

	meta, err := json.Marshal(brandMeta{
		Name: b.Name, Logo: b.LogoPath(), SupportURL: b.SupportURL, ImprintURL: b.ImprintURL, PrivacyURL: b.PrivacyURL, HideDocs: b.HideDocs,
	})
	if err != nil {
		return page
	}

	var head strings.Builder

	head.WriteString(`<meta name="hostashi-brand" content="` + html.EscapeString(string(meta)) + `" />` + "\n")

	if css := b.ThemePath(); css != "" {
		head.WriteString(`<link rel="stylesheet" id="hostashi-theme" href="` + html.EscapeString(css) + `" />` + "\n")
	}

	if logo := b.LogoPath(); logo != "" {
		page = iconLink.ReplaceAll(page, nil)

		head.WriteString(`<link rel="icon" href="` + html.EscapeString(logo) + `" type="` + html.EscapeString(b.LogoType) + `" />` + "\n")

		if b.LogoType == "image/png" {
			head.WriteString(`<link rel="apple-touch-icon" href="` + html.EscapeString(logo) + `" />` + "\n")
		}
	}

	page = bytes.Replace(page, titleTag, []byte("<title>"+html.EscapeString(b.DisplayName())+"</title>"), 1)

	return bytes.Replace(page, headEnd, append([]byte(head.String()), headEnd...), 1)
}
