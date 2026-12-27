// SPDX-License-Identifier: AGPL-3.0-or-later

package scanunit

import (
	"bufio"
	"io"
	"os"
	"path"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// PHP in the upload folder of WordPress (ADR-0103). WordPress keeps images
// and documents there; a PHP file with code is the usual place of a web
// shell. Plugins do put PHP files there that run nothing: an empty
// index.php against directory listings, or a data file that begins with
// exit. Those are not reported.
//
// The agent reads these files itself. It compares bytes and never runs or
// unpacks anything.

const (
	// uploadsDir is the upload folder of WordPress, anywhere in a home.
	uploadsDir = "/wp-content/uploads/"
	// maxUploadPHP is how much of a file is read to see whether it runs
	// code. One that is still undecided there is reported.
	maxUploadPHP = 1 << 20
)

// harmlessUploads are the SHA-256 of files that popular plugins put there
// and that do run code, but only answer 404.
var harmlessUploads = map[string]bool{
	"76e7cd6781911a19d14c02f36b30ef35ebf891c9bcff7bdce70b366f66d06c6f": true, // WPForms, wpforms/cache/index.php
}

// uploadPHP reports whether a path (absolute or relative to a home) is a
// PHP file below an upload folder of WordPress.
func uploadPHP(p string) bool {
	if !strings.Contains("/"+p, uploadsDir) {
		return false
	}

	ext := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	switch ext {
	case "phtml", "phar", "pht":
		return true
	}

	version, ok := strings.CutPrefix(ext, "php")

	return ok && strings.Trim(version, "0123456789") == ""
}

// addUploads appends the PHP files with code that the list of a scan names
// below an upload folder. Files that findings already name are left out,
// so one file is one finding. dropped counts files over
// agentapi.MaxScanFindings; a file that is gone or cannot be read is
// skipped, as the scanner reports on it.
func addUploads(list io.Reader, home string, findings []agentapi.ScanFinding) (all []agentapi.ScanFinding, dropped int) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return findings, 0
	}
	defer root.Close()

	seen := make(map[string]bool, len(findings))
	for _, f := range findings {
		seen[f.Path] = true
	}

	sc := bufio.NewScanner(list)
	sc.Buffer(make([]byte, 4096), maxLogLine)

	for sc.Scan() {
		rel, ok := strings.CutPrefix(sc.Text(), home+"/")
		if !ok || !uploadPHP(rel) || seen[rel] || agentapi.ValidateScanPath(rel) != nil {
			continue
		}

		seen[rel] = true

		if runs, err := uploadRunsPHP(root, rel); err != nil || !runs {
			continue
		}

		sum, size, err := hashFile(root, rel)
		if err != nil || harmlessUploads[sum] {
			continue
		}

		if len(findings) >= agentapi.MaxScanFindings {
			dropped++

			continue
		}

		findings = append(findings, agentapi.ScanFinding{Path: rel, Signature: agentapi.SignatureUploadPHP, SHA256: sum, Size: size})
	}

	return findings, dropped
}

func uploadRunsPHP(root *os.Root, rel string) (bool, error) {
	f, _, err := openRegular(root, rel)
	if err != nil {
		return false, err
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, maxUploadPHP+1))
	if err != nil {
		return false, err
	}

	if len(b) > maxUploadPHP {
		return runsPHP(string(b[:maxUploadPHP]), true), nil
	}

	return runsPHP(string(b), false), nil
}

// runsPHP reports whether PHP would run any code of src. It knows only
// what harmless files consist of: text outside of PHP tags, whitespace,
// comments, and a first statement that ends the script at once. Anything
// else counts as code. cut says that src is only the beginning of a file.
func runsPHP(src string, cut bool) bool {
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
