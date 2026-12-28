// SPDX-License-Identifier: AGPL-3.0-or-later

package branding

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	got, err := Clean(Settings{Name: "  Müller & Söhne ", Color: "#AbCdEf", SupportURL: "mailto:help@example.com", ImprintURL: "https://example.com/imprint?x=1", PrivacyURL: ""})
	if err != nil || got.Name != "Müller & Söhne" || got.Color != "#abcdef" {
		t.Fatalf("%+v %v", got, err)
	}

	if _, err := Clean(Settings{}); err != nil {
		t.Fatalf("empty: %v", err)
	}

	for name, s := range map[string]Settings{
		"long name":         {Name: strings.Repeat("ä", 41)},
		"tag":               {Name: "<b>"},
		"quote":             {Name: `a"b`},
		"newline":           {Name: "a\nb"},
		"bidi":              {Name: "a\u202eb"},
		"not UTF-8":         {Name: "a\xff"},
		"color name":        {Color: "red"},
		"short color":       {Color: "#fff"},
		"css in color":      {Color: "#ff}*{x"},
		"signed color":      {Color: "#+1+1+1"},
		"javascript":        {SupportURL: "javascript:alert(1)"},
		"http":              {SupportURL: "http://example.com"},
		"no host":           {ImprintURL: "https:///x"},
		"credentials":       {ImprintURL: "https://a:b@example.com"},
		"mailto imprint":    {ImprintURL: "mailto:a@example.com"},
		"mailto privacy":    {PrivacyURL: "mailto:a@example.com"},
		"mailto parameters": {SupportURL: "mailto:a@example.com?bcc=b@example.com"},
		"mailto name":       {SupportURL: "mailto:A<a@example.com>"},
		"space":             {PrivacyURL: "https://example.com/a b"},
		"long link":         {PrivacyURL: "https://example.com/" + strings.Repeat("a", 500)},
	} {
		if _, err := Clean(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDeriveReads(t *testing.T) {
	for r := 0; r < 256; r += 51 {
		for g := 0; g < 256; g += 51 {
			for b := 0; b < 256; b += 51 {
				in := fmt.Sprintf("#%02x%02x%02x", r, g, b)
				c := Derive(in)

				for _, p := range [][2]string{
					{c.Light, "#fcfcfa"},
					{c.Light, white},
					{c.Light, lightGround},
					{c.Dark, "#0d1f1a"},
					{c.Dark, darkGround},
					{c.Dark, "#0a1814"},
					{white, c.Light},
					{ink, c.Dark},
					{c.OnBrand, c.Brand},
				} {
					// The tile's letter is large and bold: 3:1 is enough.
					want := minContrast
					if p[1] == c.Brand {
						want = 3
					}

					if got := contrast(p[0], p[1]); got < want {
						t.Errorf("%s: %s on %s only %.2f:1", in, p[0], p[1], got)
					}
				}
			}
		}
	}
}

// The panel's preview derives the same colors (web/src/branding.test.tsx).
func TestDeriveVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/colors.json")
	if err != nil {
		t.Fatal(err)
	}

	var want []Colors
	if err := json.Unmarshal(raw, &want); err != nil || len(want) == 0 {
		t.Fatal(len(want), err)
	}

	for _, w := range want {
		if got := Derive(w.Brand); got != w {
			t.Errorf("got %+v, want %+v", got, w)
		}
	}
}

func TestThemeCSS(t *testing.T) {
	css := ThemeCSS("#3355ff")
	if strings.Count(css, "{") != strings.Count(css, "}") || !regexp.MustCompile(`^[-a-z0-9#:;{}()\[\]="@\s]+$`).MatchString(css) {
		t.Fatalf("css: %s", css)
	}
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 200, A: 255})

	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}

	return b.Bytes()
}

func TestParseLogoPNG(t *testing.T) {
	in := append(testPNG(t, 32, 16), []byte("<script>trailing</script>")...)

	l, err := ParseLogo(in)
	if err != nil || l.Type != typePNG || len(l.SHA256) != 64 {
		t.Fatalf("%+v %v", l, err)
	}

	if bytes.Contains(l.Data, []byte("script")) {
		t.Fatal("bytes after the image survived")
	}

	for name, data := range map[string][]byte{
		"wide":      testPNG(t, 1025, 1),
		"truncated": in[:40],
		"magic":     pngMagic,
		"large":     append(testPNG(t, 1, 1), make([]byte, MaxLogoBytes)...),
	} {
		if _, err := ParseLogo(data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseLogoSVG(t *testing.T) {
	const ok = `<?xml version="1.0" encoding="UTF-8"?><!-- x --><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><script>1</script></svg>` + "\n"

	// A script stays in the file: LogoCSP is what stops it.
	l, err := ParseLogo([]byte("\ufeff" + ok))
	if err != nil || l.Type != typeSVG || string(l.Data) != "\ufeff"+ok {
		t.Fatalf("%+v %v", l, err)
	}

	const open = `<svg xmlns="http://www.w3.org/2000/svg">`

	for name, s := range map[string]string{
		"empty":        "",
		"text":         "hello",
		"html":         "<html></html>",
		"no namespace": "<svg></svg>",
		"doctype":      `<!DOCTYPE svg [<!ENTITY a "b">]>` + open + "</svg>",
		"unclosed":     open,
		"two roots":    open + "</svg>" + open + "</svg>",
		"text after":   open + "</svg>x",
		"broken":       open + "<g></svg>",
		"deep":         open + strings.Repeat("<g>", 200) + strings.Repeat("</g>", 200) + "</svg>",
		"gif":          "GIF89a",
	} {
		if _, err := ParseLogo([]byte(s)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzParseLogo(f *testing.F) {
	f.Add([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	f.Add(pngMagic)
	f.Fuzz(func(t *testing.T, data []byte) {
		if l, err := ParseLogo(data); err == nil && l.Type != typePNG && l.Type != typeSVG {
			t.Fatalf("type %q", l.Type)
		}
	})
}
