// SPDX-License-Identifier: AGPL-3.0-or-later

package scan

import (
	"strconv"
	"strings"
)

// A tiny reader for the PHP configuration files of web applications
// (wp-config.php, TYPO3 settings.php). It never runs anything: it splits the
// source into tokens and understands only literal strings, numbers and array
// literals. Everything else (getenv(), constants, concatenation) is an
// unknown value, so a name the application computes at run time is never
// guessed.

type phpTokKind int

const (
	tokStr   phpTokKind = iota // a literal string, value unescaped
	tokNum                     // a number
	tokIdent                   // a name or keyword (array, define, return, ...)
	tokVar                     // a variable ($GLOBALS)
	tokPunct                   // one operator or bracket; "=>" is one token
	tokOther                   // a string with interpolation, heredoc, ...
)

type phpTok struct {
	kind phpTokKind
	s    string
}

// phpTokens splits PHP source into tokens. Comments and whitespace are
// dropped, text outside <?php ... ?> is ignored.
func phpTokens(src string) []phpTok {
	var out []phpTok

	inPHP := false

	for i := 0; i < len(src); {
		if !inPHP {
			j := strings.Index(src[i:], "<?php")
			if j < 0 {
				break
			}

			i += j + len("<?php")
			inPHP = true

			continue
		}

		c := src[i]

		switch {
		case strings.HasPrefix(src[i:], "?>"):
			inPHP = false
			i += 2
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case strings.HasPrefix(src[i:], "//") || (c == '#' && !strings.HasPrefix(src[i:], "#[")):
			// A line comment ends at the line or at "?>".
			j := i
			for j < len(src) && src[j] != '\n' && !strings.HasPrefix(src[j:], "?>") {
				j++
			}

			i = j
		case strings.HasPrefix(src[i:], "/*"):
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				return out
			}

			i += 2 + j + 2
		case c == '\'':
			s, n, ok := singleQuoted(src[i:])
			if !ok {
				return out
			}

			out = append(out, phpTok{tokStr, s})
			i += n
		case c == '"':
			s, n, ok, lit := doubleQuoted(src[i:])
			if !ok {
				return out
			}

			if lit {
				out = append(out, phpTok{tokStr, s})
			} else {
				out = append(out, phpTok{tokOther, ""})
			}

			i += n
		case c == '$':
			j := i + 1
			for j < len(src) && isIdentByte(src[j]) {
				j++
			}

			out = append(out, phpTok{tokVar, src[i+1 : j]})
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(src) && (isIdentByte(src[j]) || src[j] == '.') {
				j++
			}

			out = append(out, phpTok{tokNum, src[i:j]})
			i = j
		case isIdentByte(c) || c == '\\':
			j := i
			for j < len(src) && (isIdentByte(src[j]) || src[j] == '\\') {
				j++
			}

			out = append(out, phpTok{tokIdent, src[i:j]})
			i = j
		case strings.HasPrefix(src[i:], "=>"), strings.HasPrefix(src[i:], "??"), strings.HasPrefix(src[i:], "?:"), strings.HasPrefix(src[i:], "::"):
			out = append(out, phpTok{tokPunct, src[i : i+2]})
			i += 2
		default:
			out = append(out, phpTok{tokPunct, string(c)})
			i++
		}
	}

	return out
}

func isIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}

// singleQuoted reads '...' at the start of s: only \' and \\ are escapes.
func singleQuoted(s string) (string, int, bool) {
	var b strings.Builder

	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) && (s[i+1] == '\'' || s[i+1] == '\\') {
				_ = b.WriteByte(s[i+1])
				i++

				continue
			}

			_ = b.WriteByte('\\')
		case '\'':
			return b.String(), i + 1, true
		default:
			_ = b.WriteByte(s[i])
		}
	}

	return "", 0, false
}

// doubleQuoted reads "..." at the start of s. lit is false if the string
// interpolates a variable or uses an escape other than the simple ones.
func doubleQuoted(s string) (val string, n int, ok, lit bool) {
	var b strings.Builder

	lit = true

	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 >= len(s) {
				return "", 0, false, false
			}

			switch s[i+1] {
			case '"', '\\', '$':
				_ = b.WriteByte(s[i+1])
			default:
				lit = false
			}

			i++
		case '$':
			lit = false
		case '"':
			return b.String(), i + 1, true, lit
		default:
			_ = b.WriteByte(s[i])
		}
	}

	return "", 0, false, false
}

// phpVal is a value in a configuration file: a literal (str), an array
// (keys in order) or unknown.
type phpVal struct {
	known bool
	str   string
	arr   map[string]*phpVal
	keys  []string
}

func (v *phpVal) get(path ...string) *phpVal {
	for _, k := range path {
		if v == nil || v.arr == nil {
			return nil
		}

		v = v.arr[k]
	}

	return v
}

// literal returns the string of a known scalar.
func (v *phpVal) literal() (string, bool) {
	if v == nil || !v.known || v.arr != nil {
		return "", false
	}

	return v.str, true
}

func (v *phpVal) set(k string, x *phpVal) {
	if _, ok := v.arr[k]; !ok {
		v.keys = append(v.keys, k)
	}

	v.arr[k] = x
}

// merge puts the entries of src over dst, recursively for arrays, like
// array_replace_recursive.
func merge(dst, src *phpVal) *phpVal {
	if dst == nil || dst.arr == nil || src == nil || src.arr == nil {
		return src
	}

	for _, k := range src.keys {
		dst.set(k, merge(dst.arr[k], src.arr[k]))
	}

	return dst
}

func newArr() *phpVal { return &phpVal{known: true, arr: map[string]*phpVal{}} }

// phpParser reads values from a token list. maxDepth bounds nesting.
type phpParser struct {
	t []phpTok
	i int
}

const maxPHPDepth = 32

func (p *phpParser) peek() phpTok {
	if p.i < len(p.t) {
		return p.t[p.i]
	}

	return phpTok{tokOther, ""}
}

func (p *phpParser) is(kind phpTokKind, s string) bool {
	t := p.peek()
	return p.i < len(p.t) && t.kind == kind && (s == "" || strings.EqualFold(t.s, s))
}

// value reads one expression up to a ",", ";", "]" or ")" at depth 0. A
// lone literal or array literal is known; any other expression is unknown.
func (p *phpParser) value(depth int) *phpVal {
	start := p.i

	var v *phpVal

	switch t := p.peek(); {
	case depth > maxPHPDepth:
	case t.kind == tokStr || t.kind == tokNum:
		p.i++
		v = &phpVal{known: true, str: t.s}
	case t.kind == tokIdent && (strings.EqualFold(t.s, "true") || strings.EqualFold(t.s, "false") || strings.EqualFold(t.s, "null")):
		p.i++
		v = &phpVal{known: true, str: strings.ToLower(t.s)}
	case t.kind == tokPunct && t.s == "[":
		p.i++
		v = p.array("]", depth)
	case t.kind == tokIdent && strings.EqualFold(t.s, "array") && p.i+1 < len(p.t) && p.t[p.i+1].kind == tokPunct && p.t[p.i+1].s == "(":
		p.i += 2
		v = p.array(")", depth)
	}

	if v != nil && p.atEnd() {
		return v
	}

	// Anything else: skip to the end of the expression.
	p.i = start
	p.skipExpr()

	return &phpVal{}
}

func (p *phpParser) atEnd() bool {
	if p.i >= len(p.t) {
		return true
	}

	t := p.t[p.i]

	return t.kind == tokPunct && (t.s == "," || t.s == ";" || t.s == "]" || t.s == ")" || t.s == "=>")
}

// skipExpr moves past one expression, keeping track of brackets.
func (p *phpParser) skipExpr() {
	depth := 0

	for ; p.i < len(p.t); p.i++ {
		t := p.t[p.i]
		if t.kind != tokPunct {
			continue
		}

		switch t.s {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth == 0 {
				return
			}

			depth--
		case ",", ";", "=>":
			if depth == 0 {
				return
			}
		}
	}
}

// array reads the elements of an array literal up to end. Elements
// without a key get the next integer key.
func (p *phpParser) array(end string, depth int) *phpVal {
	a := newArr()
	next := 0

	for p.i < len(p.t) {
		if p.is(tokPunct, end) {
			p.i++
			return a
		}

		k := p.value(depth + 1)

		var key string

		if p.is(tokPunct, "=>") {
			p.i++

			ks, ok := k.literal()
			if !ok {
				p.value(depth + 1)

				a = nil // an unknown key makes the whole array unreliable

				break
			}

			key = ks
			k = p.value(depth + 1)
		} else {
			key = strconv.Itoa(next)
			next++
		}

		a.set(key, k)

		switch {
		case p.is(tokPunct, ","):
			p.i++
		case p.is(tokPunct, end):
		default:
			a = nil
		}

		if a == nil {
			break
		}
	}

	// Not understood: skip to the closing bracket of this array.
	for p.i < len(p.t) {
		p.skipExpr()

		if p.is(tokPunct, end) {
			p.i++

			break
		}

		if p.i < len(p.t) {
			p.i++ // "," or "=>" or a bracket of the other kind
		}
	}

	return nil
}
