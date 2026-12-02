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
// that has not ended. Checked on 2026-12-02 against
// https://peps.python.org/api/release-cycle.json and the SHA256SUMS of
// python-build-standalone release 20261201; the build provenance of each
// new archive was verified with Sigstore.
var PythonReleases = []PythonRelease{
	{
		Line: "3.11", Version: "3.11.18", Tag: "20261201", End: "2027-10-31",
		SHA256: map[string]string{
			"x86_64":  "7fd4150a294393de06f419a5b4f4b76ade73ca6f8e976efc3363e7fe5a2044b2",
			"aarch64": "ae6cd69e97d52f5332a4ee3fe163e5c212a1630183d553a219f9c55db298e713",
		},
	},
	{
		Line: "3.12", Version: "3.12.16", Tag: "20261201", End: "2028-10-31",
		SHA256: map[string]string{
			"x86_64":  "9c494efad4224aa6f6ed2e0083ff26abd2a743c6698451fd99758974b453a617",
			"aarch64": "75e8448caee1ad84d8ed3b923e7f48046da746b5f944acc9ff0834b5d27d4f67",
		},
	},
	{
		Line: "3.13", Version: "3.13.18", Tag: "20261201", End: "2029-10-31",
		SHA256: map[string]string{
			"x86_64":  "6b9a3ca15bd1a14613d89ad374d7bd2e020e7a5ac7df2ad0159fd10d8605a182",
			"aarch64": "13df21530cd9a7b6eb08dc9ee3d8a20ddfc68bf4ab8b06c209d026d59a893291",
		},
	},
	{
		Line: "3.14", Version: "3.14.10", Tag: "20261201", End: "2030-10-31",
		SHA256: map[string]string{
			"x86_64":  "5fb0ad8fb10728de5e0edc7d70b816263cbeed6760cea9d0bcd9846fd2039589",
			"aarch64": "c621a9b25eeca6cd6f5d0d7c5b555c3a5d6035703986b0e14625cc181e83a34c",
		},
	},
	{
		Line: "3.15", Version: "3.15.2", Tag: "20261201", End: "2031-10-31",
		SHA256: map[string]string{
			"x86_64":  "45b4e4173efa8ffffa57af181517e4d62fed031c26e6dcff7962b356a0e34e21",
			"aarch64": "ed8f7de4fd83959d83d58b520ef1eba66362215f391b57dc0f06e531053af66d",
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
