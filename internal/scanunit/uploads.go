// SPDX-License-Identifier: AGPL-3.0-or-later

package scanunit

import (
	"bufio"
	"io"
	"os"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/phpcode"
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

	return phpcode.File(p)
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

		if runs, err := uploadRuns(root, rel); err != nil || !runs {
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

func uploadRuns(root *os.Root, rel string) (bool, error) {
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
		return phpcode.Runs(string(b[:maxUploadPHP]), true), nil
	}

	return phpcode.Runs(string(b), false), nil
}
