// SPDX-License-Identifier: AGPL-3.0-or-later

package branding

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Backgrounds the accent color is hardest to read on, and the ink, from
// web/src/ui/tokens.css: the darkest light surface and the lightest dark one.
const (
	lightGround = "#eef3ef"
	darkGround  = "#1a2c22"
	ink         = "#0d1f1a"
	white       = "#ffffff"
	minContrast = 4.5 // WCAG 2.2 AA for text
)

// Colors are the colors the panel draws, derived from the chosen one. The
// panel's settings page derives the same in web/src/branding.ts for its
// preview; testdata/colors.json keeps the two equal.
type Colors struct {
	Brand   string `json:"brand"`   // the chosen color, for the tile without a logo
	OnBrand string `json:"onBrand"` // text on it
	Light   string `json:"light"`   // accent, focus and main actions, light scheme
	Dark    string `json:"dark"`    // the same in the dark scheme
}

type rgb [3]float64 // 0..1

func parseHex(s string) (rgb, bool) {
	if len(s) != 7 || s[0] != '#' {
		return rgb{}, false
	}

	var c rgb

	for i := range c {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return rgb{}, false
		}

		c[i] = float64(v) / 255
	}

	return c, true
}

func (c rgb) hex() string {
	var b strings.Builder

	b.WriteByte('#')

	for _, v := range c {
		fmt.Fprintf(&b, "%02x", int(math.Floor(v*255+0.5)))
	}

	return b.String()
}

func luminance(c rgb) float64 {
	lin := func(v float64) float64 {
		if v <= 0.03928 {
			return v / 12.92
		}

		return math.Pow((v+0.055)/1.055, 2.4)
	}

	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func contrast(a, b string) float64 {
	ca, _ := parseHex(a)
	cb, _ := parseHex(b)
	x, y := luminance(ca), luminance(cb)

	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// shift mixes the color with black or white in steps of 2 % until it
// reads on ground. Mixing keeps the hue; the last step is black or white.
func shift(color, ground string, to float64) string {
	c, _ := parseHex(color)

	for step := range 51 {
		t := float64(step) / 50

		var m rgb
		for i := range m {
			m[i] = c[i]*(1-t) + to*t
		}

		if h := m.hex(); contrast(h, ground) >= minContrast {
			return h
		}
	}

	return color // not reached: black and white read on their grounds
}

// Derive returns the colors for a valid "#rrggbb".
func Derive(color string) Colors {
	on := ink
	if contrast(white, color) > contrast(ink, color) {
		on = white
	}

	return Colors{Brand: color, OnBrand: on, Light: shift(color, lightGround, 0), Dark: shift(color, darkGround, 1)}
}

// ThemeCSS is the stylesheet that overrides the tokens of the panel. It
// holds nothing but the hex values of Derive. The doubled :root outranks
// tokens.css in whatever order the two load.
func ThemeCSS(color string) string {
	c := Derive(color)
	set := func(accent, on string) string {
		return "--accent:" + accent + ";--focus:" + accent + ";--primary:" + accent + ";--on-primary:" + on +
			";--active-bar:" + accent + ";--brand:" + c.Brand + ";--on-brand:" + c.OnBrand
	}

	const root = `:root:root[data-theme="default"]`

	dark := set(c.Dark, ink)

	return root + "{" + set(c.Light, white) + "}\n" +
		root + `[data-scheme="dark"]{` + dark + "}\n" +
		"@media (prefers-color-scheme:dark){" + root + `:not([data-scheme="light"]){` + dark + "}}\n"
}
