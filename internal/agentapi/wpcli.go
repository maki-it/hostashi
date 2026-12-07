// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

// WPCLIRelease is the pinned WP-CLI build (ADR-0069). Hostashi downloads
// the phar of the GitHub release, from its mirror on get.hostashi.com
// first (addendum 2), and checks it against SHA512 before it is moved
// into place; nothing it downloads is run as root.
type WPCLIRelease struct {
	Version string
	// SHA512 of wp-cli-<Version>.phar, from the release's .sha512 file.
	SHA512 string
}

// WPCLI is the WP-CLI release Hostashi installs. Checked on 2026-12-07
// against wp-cli-3.0.1.phar.sha512 of the GitHub release, which matches
// the stable build in wp-cli/builds.
var WPCLI = WPCLIRelease{
	Version: "3.0.1",
	SHA512:  "1483f4d6e463633adf961044b8dee3d231e74a5b44351cc37705ae42d48314262bd8f026218347211fab8b515d270f678d9665b97359de90c050403c70b6b66d",
}
