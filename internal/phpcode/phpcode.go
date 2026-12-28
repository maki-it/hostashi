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
//
// A first statement that prints a fixed text, as in "die('Access denied.');",
// also ends the script. Unlike a bare exit it only counts when no PHP code
// follows it, so what follows must have been read to its end.
func Runs(src string, cut bool) bool {
	code, found := firstCode(src, false)
	if !found {
		return cut
	}

	rest, prints, ok := cutExit(code)
	if !ok {
		return true
	}

	if !prints {
		return false
	}

	_, found = firstCode(rest, true)

	return found || cut
}

// firstCode returns src from the first thing on that is not text outside of
// PHP tags, whitespace or a comment. in says that src begins inside of a
// PHP tag.
func firstCode(src string, in bool) (string, bool) {
	for {
		if !in {
			i := strings.Index(src, "<?")
			if i < 0 {
				return "", false
			}

			// Only "<?php": "<?=" prints a value, and what "<?" alone does
			// depends on the settings.
			tag := src[i:]
			if len(tag) < 5 || !strings.EqualFold(tag[:5], "<?php") {
				return tag, true
			}

			src = tag[5:]
			if src != "" && !strings.ContainsRune(" \t\r\n", rune(src[0])) {
				return tag, true
			}
		}

		src = skipPHPSpace(src)
		if src == "" {
			return "", false
		}

		if !strings.HasPrefix(src, "?>") {
			return src, true
		}

		src, in = src[2:], false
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

// cutExit cuts the first statement off src if it ends the script: exit, die
// or __halt_compiler, with no argument but a number or a fixed text, since
// any other argument is code that runs first. prints says that it was a text.
func cutExit(src string) (rest string, prints, ok bool) {
	word := src
	if i := strings.IndexFunc(src, func(r rune) bool { return r != '_' && (r|0x20 < 'a' || r|0x20 > 'z') }); i >= 0 {
		word = src[:i]
	}

	rest = strings.TrimLeft(src[len(word):], " \t\r\n")
	halt := strings.EqualFold(word, "__halt_compiler")

	if !halt && !strings.EqualFold(word, "exit") && !strings.EqualFold(word, "die") {
		return "", false, false
	}

	if arg, open := strings.CutPrefix(rest, "("); open {
		arg = strings.TrimLeft(arg, " \t\r\n")

		if !halt {
			if after, text := cutText(arg); text {
				arg, prints = after, true
			} else {
				arg = strings.TrimLeft(arg, "0123456789")
			}
		}

		arg, closed := strings.CutPrefix(strings.TrimLeft(arg, " \t\r\n"), ")")
		if !closed {
			return "", false, false
		}

		rest = strings.TrimLeft(arg, " \t\r\n")
	} else if halt {
		return "", false, false
	}

	if after, semicolon := strings.CutPrefix(rest, ";"); semicolon {
		return after, prints, true
	}

	return rest, prints, strings.HasPrefix(rest, "?>")
}

// cutText cuts a quoted text off src. It refuses every text with a
// backslash, and one in double quotes with a "$", which PHP may fill with
// the result of a function.
func cutText(src string) (string, bool) {
	if src == "" || src[0] != '\'' && src[0] != '"' {
		return "", false
	}

	text, rest, ok := strings.Cut(src[1:], src[:1])
	if !ok || strings.Contains(text, `\`) || src[0] == '"' && strings.Contains(text, "$") {
		return "", false
	}

	return rest, true
}
