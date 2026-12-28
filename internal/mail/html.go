// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/maki-it/hostashi/internal/branding"
)

// The HTML part of an email (ADR-0044 Addendum 1). It is rendered from the
// plain text at send time, so both parts always say the same thing and the
// templates keep one source of wording. The layout is fixed: tables,
// inline styles, no images, no external resources, no tracking.
//
// Rules for the text:
//   - "\n-- \n" starts the footer.
//   - Paragraphs are split by an empty line; lines inside one stay lines.
//   - A paragraph that is only an http(s) link becomes a button labeled
//     with Message.Action (or a generic label), with the link written out
//     below it.
//   - A paragraph "Label: link" becomes a button labeled Label.
//
// Every value is escaped by html/template; only http and https links
// become href attributes.

//go:embed html.tmpl
var htmlSource string

var htmlTemplate = template.Must(template.New("mail").Parse(htmlSource))

// htmlWords are the fixed words of the HTML part.
type htmlWords struct {
	open     string // label of a button without its own
	fallback string // above the written-out link
}

var htmlText = map[Lang]htmlWords{
	English: {open: "Open link", fallback: "If the button does not work, copy this link into your browser:"},
	German:  {open: "Link öffnen", fallback: "Wenn der Button nicht funktioniert, kopiere diesen Link in deinen Browser:"},
}

// htmlBlock is one paragraph or one button.
type htmlBlock struct {
	Lines []string
	Label string
	Link  string
}

type htmlData struct {
	Lang      string
	Title     string
	Preheader string
	Blocks    []htmlBlock
	Fallback  string
	Footer    []string
	Name      string
	Initial   string
	Tile      string // background of the tile with the initial
	OnTile    string
	Accent    string // buttons and links in a light client; white text
	AccentAlt string // the same in a dark client; dark text
}

// The look without an own brand: the tile and the accents of the panel.
const (
	defaultTile      = "#ff6f61"
	defaultOnTile    = "#0d1f1a"
	defaultAccent    = "#1f6b55"
	defaultAccentAlt = "#5cbc9d"
)

// brandedData fills in the header and the colors. Only a valid "#rrggbb"
// reaches the template.
func brandedData(d htmlData, m Message) htmlData {
	d.Name = branding.Brand{Settings: branding.Settings{Name: m.Name}}.DisplayName()
	first, _ := utf8.DecodeRuneInString(d.Name)
	d.Initial = strings.ToUpper(string(first))
	d.Tile, d.OnTile, d.Accent, d.AccentAlt = defaultTile, defaultOnTile, defaultAccent, defaultAccentAlt

	if s, err := branding.Clean(branding.Settings{Color: m.Color}); err == nil && s.Color != "" {
		c := branding.Derive(s.Color)
		d.Tile, d.OnTile, d.Accent, d.AccentAlt = c.Brand, c.OnBrand, c.Light, c.Dark
	}

	return d
}

// linkOf returns s as a link when it is a plain http or https URL.
func linkOf(s string) (string, bool) {
	if s == "" || strings.ContainsAny(s, " \t\"'<>") || len(s) > 2048 {
		return "", false
	}

	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", false
	}

	return s, true
}

// blocksOf splits the main text into paragraphs and buttons.
func blocksOf(text, action string) []htmlBlock {
	var out []htmlBlock

	for para := range strings.SplitSeq(text, "\n\n") {
		para = strings.Trim(para, "\n")
		if strings.TrimSpace(para) == "" {
			continue
		}

		lines := strings.Split(para, "\n")
		last := lines[len(lines)-1]

		if link, ok := linkOf(strings.TrimSpace(last)); ok && len(lines) == 1 {
			out = append(out, htmlBlock{Label: action, Link: link})

			continue
		}

		if label, rest, ok := strings.Cut(last, ": "); ok && len(lines) == 1 && utf8.RuneCountInString(label) <= 60 {
			if link, ok := linkOf(strings.TrimSpace(rest)); ok {
				out = append(out, htmlBlock{Label: label, Link: link})

				continue
			}
		}

		out = append(out, htmlBlock{Lines: lines})
	}

	return out
}

// preheaderOf is the line a mail client shows next to the subject: the
// first paragraph after the greeting.
func preheaderOf(blocks []htmlBlock) string {
	for i, b := range blocks {
		if i == 0 && len(b.Lines) == 1 && strings.HasSuffix(b.Lines[0], ",") {
			continue // the greeting
		}

		if len(b.Lines) > 0 {
			return clean(strings.Join(b.Lines, " "), 140)
		}
	}

	return ""
}

// renderHTML returns the HTML part of m, or "" when m has no language
// (a message queued before HTML existed stays plain text).
func renderHTML(m Message) (string, error) {
	if m.Lang == "" {
		return "", nil
	}

	m = m.named()

	w, ok := htmlText[m.Lang]
	if !ok {
		w, m.Lang = htmlText[English], English
	}

	main, footer, _ := strings.Cut(m.Body, "\n-- \n")

	action := clean(m.Action, 60)
	if action == "" {
		action = w.open
	}

	blocks := blocksOf(main, action)

	var foot []string

	for l := range strings.SplitSeq(strings.TrimSpace(footer), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			foot = append(foot, l)
		}
	}

	var b bytes.Buffer

	err := htmlTemplate.Execute(&b, brandedData(htmlData{
		Lang: string(m.Lang), Title: m.Subject, Preheader: preheaderOf(blocks),
		Blocks: blocks, Fallback: w.fallback, Footer: foot,
	}, m))
	if err != nil {
		return "", err
	}

	return b.String(), nil
}
