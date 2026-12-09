// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"slices"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// PythonRelease is the pinned CPython release of one line (ADR-0061).
// Hostashi installs the install_only_stripped build of python-build-standalone
// and checks it against SHA256 before it unpacks anything. The checksums
// come from the release's SHA256SUMS; the build provenance of each archive
// was checked with Sigstore when the list was updated.
type PythonRelease struct {
	Line    string // the line, for example "3.13"
	Version string // the exact release, for example "3.13.18"
	// Tag is the python-build-standalone release, for example "20261110".
	Tag string
	// End is the line's end of life (YYYY-MM-DD) from the Python release
	// schedule.
	End string
	// SHA256 of cpython-<Version>+<Tag>-<arch>-unknown-linux-gnu-install_only_stripped.tar.gz
	// by arch (x86_64, aarch64).
	SHA256 map[string]string
}

// PythonReleases are the lines Hostashi installs, oldest first: every line
// that has not ended. Checked on 2026-12-09 against
// https://peps.python.org/api/release-cycle.json and the SHA256SUMS of
// python-build-standalone release 20261208; the build provenance of each
// new archive was verified with Sigstore.
var PythonReleases = []PythonRelease{
	{
		Line: "3.11", Version: "3.11.18", Tag: "20261208", End: "2027-10-31",
		SHA256: map[string]string{
			"x86_64":  "c1f4fc504368f6dc26d486edf0a0ba49e5dbf0edaab4de11e66ff713df8c4203",
			"aarch64": "e05b8097c9b8e772bbb51b8c92bc4b6fb8a8849ec40ff9eea452eede5d017592",
		},
	},
	{
		Line: "3.12", Version: "3.12.16", Tag: "20261208", End: "2028-10-31",
		SHA256: map[string]string{
			"x86_64":  "540c6895268822c90e4e285ce22badfce6846c3b36cf8aef62be97cd081a6b0b",
			"aarch64": "ea457787dd6b1e2eb9eb942b7a81a61a2e55c69b61cc0e7f66a36402235ba720",
		},
	},
	{
		Line: "3.13", Version: "3.13.18", Tag: "20261208", End: "2029-10-31",
		SHA256: map[string]string{
			"x86_64":  "7bbc44ee15a9fc40f164506682064d1014695a9cbec99e3c1cba7ae7e37a2f4b",
			"aarch64": "a430cb35e503b93af0722a968e98e04eeb708b088de08b5c9961efe345cd7083",
		},
	},
	{
		Line: "3.14", Version: "3.14.11", Tag: "20261208", End: "2030-10-31",
		SHA256: map[string]string{
			"x86_64":  "93d340a59969c47302e6f8e2a4fd8014d01f83996062dc3c3881a6f57ed86d3e",
			"aarch64": "21f1164afe6e7c5908b46d4b0759bb6dc7d7bb89fb8f1e5bbcdddfd9cd3adb35",
		},
	},
	{
		Line: "3.15", Version: "3.15.3", Tag: "20261208", End: "2031-10-31",
		SHA256: map[string]string{
			"x86_64":  "c2c2993b2596ecab4aeee241a61d3aa52b0420782604b3dfac499c0aa8942323",
			"aarch64": "55653115ec673794ad91536ff7f2b1dbf12dc9094fb9fe980b9528b8d434a96c",
		},
	},
}

// ErrPythonLine: not one of the lines in PythonReleases.
var ErrPythonLine = errors.New("not a Python line Hostashi installs")

// PythonReleaseOf returns the release of a line.
func PythonReleaseOf(line string) (PythonRelease, error) {
	i := slices.IndexFunc(PythonReleases, func(r PythonRelease) bool { return r.Line == line })
	if i < 0 {
		return PythonRelease{}, ErrPythonLine
	}

	return PythonReleases[i], nil
}

// ValidatePythonLine accepts the lines in PythonReleases only, so the line
// can name a unit instance and a directory.
func ValidatePythonLine(line string) error {
	_, err := PythonReleaseOf(line)

	return err
}

// Python installation (ADR-0061): python.install starts the unit
// hostashi-python-install@<line>, python.status reports the lines and the
// last installation, python.remove deletes a line no app runs on.
var (
	PythonInstall  = agentrpc.Op[PythonInstallRequest, PythonStatus]{Name: "python.install"}
	PythonStatusOp = agentrpc.Op[PythonStatusRequest, PythonStatus]{Name: "python.status"}
	PythonRemove   = agentrpc.Op[PythonRemoveRequest, PythonStatus]{Name: "python.remove"}
)

// PythonDoneMarker starts the installer's last line after a successful run.
const PythonDoneMarker = "python-install: done:"

// PythonInstallRequest installs or updates one line.
type PythonInstallRequest struct {
	Line string `json:"line"`
}

// Validate implements agentrpc's request check.
func (r PythonInstallRequest) Validate() error { return ValidatePythonLine(r.Line) }

// PythonRemoveRequest removes one installed line.
type PythonRemoveRequest struct {
	Line string `json:"line"`
}

// Validate implements agentrpc's request check.
func (r PythonRemoveRequest) Validate() error { return ValidatePythonLine(r.Line) }

// PythonStatusRequest asks for the installed lines and the last
// installation.
type PythonStatusRequest struct{}

// Validate implements agentrpc's request check.
func (PythonStatusRequest) Validate() error { return nil }

// PythonInstalled is one installed line and its release.
type PythonInstalled struct {
	Line    string `json:"line"`
	Version string `json:"version"`
	// Build is the python-build-standalone release of the build, for
	// example "20261110".
	Build string `json:"build"`
}

// PythonStatus lists the installed lines and the last installation, in the
// states of PHP installs (PHPInstallIdle and so on).
type PythonStatus struct {
	Installed []PythonInstalled `json:"installed"`
	// Last is the line of the running or last installation; "" for none.
	Last  string   `json:"last"`
	State string   `json:"state"`
	Log   []string `json:"log"`
}
