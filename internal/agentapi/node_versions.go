// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"slices"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// NodeRelease is the pinned Node.js release of one LTS line (ADR-0054).
// Hostashi installs the official build from nodejs.org and checks it
// against SHA256 before it unpacks anything. The checksums come from the
// release's SHASUMS256.txt, whose signature by a Node.js release key was
// checked when the list was updated.
type NodeRelease struct {
	Major    string // the line, for example "24"
	Version  string // the exact release, for example "24.22.3"
	Codename string
	// End is the line's end of life (YYYY-MM-DD) from the Node.js release
	// schedule.
	End string
	// SHA256 of node-v<Version>-linux-<arch>.tar.gz by arch (x64, arm64).
	SHA256 map[string]string
}

// NodeReleases are the LTS lines Hostashi installs, oldest first. Checked
// on 2026-12-11 against https://nodejs.org/dist/index.json and the signed
// SHASUMS256.txt of each release.
var NodeReleases = []NodeRelease{
	{
		Major: "22", Version: "22.24.0", Codename: "Jod", End: "2027-04-30",
		SHA256: map[string]string{
			"x64":   "041b90ba23e6cdf953295aa9eb437e4eba1e161eb492d52b63c1860ae428a463",
			"arm64": "c43161714546e5d65752727747aa2cec49248b03429bc26d406a8c1b097cee85",
		},
	},
	{
		Major: "24", Version: "24.24.0", Codename: "Krypton", End: "2028-04-30",
		SHA256: map[string]string{
			"x64":   "dde10a3a9dc4b3a942ecd0aef322dd9ed3ad869eebe7988cfba8101efd6ea937",
			"arm64": "b6f6681e3560e4d61ffbcd6686e25640624276f4b6b28015647bbeee0fb9a5a8",
		},
	},
	{
		Major: "26", Version: "26.15.0", Codename: "Lithium", End: "2029-04-30",
		SHA256: map[string]string{
			"x64":   "a531f5c08156828506cb0db029ef0ed4c4411482a2961763bcb1408ff2dbc0c0",
			"arm64": "7fee839b2ac4e5f1ed4cf56c2e484b317e9ca8e06b7829fa10ba465a98251e67",
		},
	},
}

// ErrNodeMajor: not one of the lines in NodeReleases.
var ErrNodeMajor = errors.New("not a Node.js line Hostashi installs")

// NodeReleaseOf returns the release of a line.
func NodeReleaseOf(major string) (NodeRelease, error) {
	i := slices.IndexFunc(NodeReleases, func(r NodeRelease) bool { return r.Major == major })
	if i < 0 {
		return NodeRelease{}, ErrNodeMajor
	}

	return NodeReleases[i], nil
}

// ValidateNodeMajor accepts the lines in NodeReleases only, so the major
// can name a unit instance and a directory.
func ValidateNodeMajor(major string) error {
	_, err := NodeReleaseOf(major)

	return err
}

// Node.js installation (ADR-0054): node.install starts the unit
// hostashi-node-install@<major>, node.status reports the lines and the last
// installation.
var (
	NodeInstall  = agentrpc.Op[NodeInstallRequest, NodeStatus]{Name: "node.install"}
	NodeStatusOp = agentrpc.Op[NodeStatusRequest, NodeStatus]{Name: "node.status"}
	// NodeRemove deletes an installed line that no app runs on.
	NodeRemove = agentrpc.Op[NodeRemoveRequest, NodeStatus]{Name: "node.remove"}
)

// NodeDoneMarker starts the installer's last line after a successful run.
const NodeDoneMarker = "node-install: done:"

// NodeInstallRequest installs or updates one line.
type NodeInstallRequest struct {
	Major string `json:"major"`
}

// Validate implements agentrpc's request check.
func (r NodeInstallRequest) Validate() error { return ValidateNodeMajor(r.Major) }

// NodeRemoveRequest removes one installed line.
type NodeRemoveRequest struct {
	Major string `json:"major"`
}

// Validate implements agentrpc's request check.
func (r NodeRemoveRequest) Validate() error { return ValidateNodeMajor(r.Major) }

// NodeStatusRequest asks for the installed lines and the last installation.
type NodeStatusRequest struct{}

// Validate implements agentrpc's request check.
func (NodeStatusRequest) Validate() error { return nil }

// NodeInstalled is one installed line and its release.
type NodeInstalled struct {
	Major   string `json:"major"`
	Version string `json:"version"`
}

// NodeStatus lists the installed lines and the last installation, in the
// states of PHP installs (PHPInstallIdle and so on).
type NodeStatus struct {
	Installed []NodeInstalled `json:"installed"`
	// Last is the line of the running or last installation; "" for none.
	Last  string   `json:"last"`
	State string   `json:"state"`
	Log   []string `json:"log"`
}
