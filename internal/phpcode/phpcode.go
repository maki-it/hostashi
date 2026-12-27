// SPDX-License-Identifier: AGPL-3.0-or-later

// Package phpcode tells PHP files that run code from those that run
// nothing, by their text alone (ADR-0103). It never runs or unpacks
// anything, and whatever it does not understand counts as code.
package phpcode

import (
	"path"
	"strings"
)

// File reports whether PHP may run a file of this name.
func File(p string) bool {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	switch ext {
	case "phtml", "phar", "pht":
		return true
	}

	version, ok := strings.CutPrefix(ext, "php")

	return ok && strings.Trim(version, "0123456789") == ""
}

// Runs reports whether PHP would run any code of src. It knows only
// what harmless files consist of: text outside of PHP tags, whitespace,
// comments, and a first statement that ends the script at once. Anything
// else counts as code. cut says that src is only the beginning of a file.
func Runs(src string, cut bool) bool {
	for {
		i := strings.Index(src, "<?")
		if i < 0 {
			return cut
		}

		src = src[i+2:]

		// Only "<?php": "<?=" prints a value, and what "<?" alone does
		// depends on the settings.
		if len(src) < 3 || !strings.EqualFold(src[:3], "php") {
			return true
		}

		src = src[3:]
		if src != "" && !strings.ContainsRune(" \t\r\n", rune(src[0])) {
			return true
		}

		src = skipPHPSpace(src)

		switch {
		case src == "":
			return cut
		case strings.HasPrefix(src, "?>"):
			src = src[2:]
		default:
			return !endsAtOnce(src)
		}
	}
}

// skipPHPSpace drops whitespace and comments. It stops at anything it does
// not know, such as an open comment or an attribute ("#[").
func skipPHPSpace(src string) string {
	for {
		src = strings.TrimLeft(src, " \t\r\n")

		switch {
		case strings.HasPrefix(src, "/*"):
			i := strings.Index(src[2:], "*/")
			if i < 0 {
				return src
			}

			src = src[2+i+2:]
		case strings.HasPrefix(src, "//"), strings.HasPrefix(src, "#") && !strings.HasPrefix(src, "#["):
			// The comment ends with its line or with the PHP tag.
			end := len(src)
			if i := strings.IndexAny(src, "\r\n"); i >= 0 {
				end = i
			}

			if i := strings.Index(src[:end], "?>"); i >= 0 {
				end = i
			}

			src = src[end:]
		default:
			return src
		}
	}
}

// endsAtOnce reports whether the first statement of src ends the script:
// exit, die or __halt_compiler, with no argument but a number, since an
// argument is code that runs first.
func endsAtOnce(src string) bool {
	word := src
	if i := strings.IndexFunc(src, func(r rune) bool { return r != '_' && (r|0x20 < 'a' || r|0x20 > 'z') }); i >= 0 {
		word = src[:i]
	}

	rest := strings.TrimLeft(src[len(word):], " \t\r\n")
	halt := strings.EqualFold(word, "__halt_compiler")

	if !halt && !strings.EqualFold(word, "exit") && !strings.EqualFold(word, "die") {
		return false
	}

	if arg, ok := strings.CutPrefix(rest, "("); ok {
		arg = strings.TrimLeft(arg, " \t\r\n")
		if !halt {
			arg = strings.TrimLeft(arg, "0123456789")
		}

		arg, ok = strings.CutPrefix(strings.TrimLeft(arg, " \t\r\n"), ")")
		if !ok {
			return false
		}

		rest = strings.TrimLeft(arg, " \t\r\n")
	} else if halt {
		return false
	}

	return strings.HasPrefix(rest, ";") || strings.HasPrefix(rest, "?>")
}
