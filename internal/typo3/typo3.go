// SPDX-License-Identifier: AGPL-3.0-or-later

// Package typo3 finds the TYPO3 of a site and reads its version from files
// (ADR-0102). The files belong to the site user, so they are data that may
// be wrong or hostile: every path stays inside the site's home, reads are
// bounded, and nothing is executed.
package typo3

import (
	"io"
	"os"
	"path"
	"regexp"
	"syscall"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sites"
)

// maxVersionFile bounds Typo3Version.php, which has about 1 KB.
const maxVersionFile = 64 << 10

// Paths below the project folder.
const (
	composerCore = "vendor/typo3/cms-core"
	classicCore  = "typo3/sysext/core"
	versionFile  = "Classes/Information/Typo3Version.php"

	composerScheduler = "vendor/typo3/cms-scheduler/composer.json"
	classicScheduler  = "typo3/sysext/scheduler/composer.json"
	// packageStates lists the active extensions in classic mode, where
	// every core extension's files are always there.
	packageStates = "typo3conf/PackageStates.php"

	lockName = "LOCK_BACKEND"
)

// maxConfig bounds PackageStates.php and the settings files.
const maxConfig = 1 << 20

// versionRe finds the constant TYPO3 10 and newer keep the version in.
var versionRe = regexp.MustCompile(`(?m)^\s*(?:(?:public|protected|private|final)\s+)*const\s+(?:string\s+)?VERSION\s*=\s*'([0-9.]{5,11})'\s*;`)

var schedulerRe = regexp.MustCompile(`(?m)^\s*'scheduler'\s*=>`)

// lockFileRe finds TYPO3_CONF_VARS[BE][lockBackendFile] in settings.php
// (TYPO3 13 and newer).
var lockFileRe = regexp.MustCompile(`'lockBackendFile'\s*=>\s*'([A-Za-z0-9._/-]{1,255})'`)

// Project is a TYPO3 found in a site's home.
type Project struct {
	// Dir is the project folder, relative to the home.
	Dir string
	// Mode is agentapi.TYPO3Composer or agentapi.TYPO3Classic.
	Mode string
	// Version is "" when it could not be read.
	Version string
	// Scheduler: the scheduler extension is installed.
	Scheduler bool
	// Locked: the backend is locked (backend:lock).
	Locked bool
}

// Find looks for TYPO3 in the project folder of a site: the parent of a
// document root below htdocs (public/ of a Composer project), then the
// document root itself. ok is false when there is none, or when the home
// cannot be read. A link that leaves the home is not followed.
func Find(home, webDir string) (p Project, ok bool) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return Project{}, false
	}
	defer root.Close()

	for _, dir := range projectDirs(webDir) {
		if isDir(root, path.Join(dir, composerCore)) {
			return Project{
				Dir: dir, Mode: agentapi.TYPO3Composer, Version: version(root, path.Join(dir, composerCore, versionFile)),
				Scheduler: regular(root, path.Join(dir, composerScheduler)),
				Locked: locked(root, dir, path.Join(dir, "config/system/settings.php"),
					path.Join(dir, "var/lock", lockName), path.Join(sites.WebRootName, webDir, "typo3conf", lockName)),
			}, true
		}

		if isDir(root, path.Join(dir, classicCore)) {
			return Project{
				Dir: dir, Mode: agentapi.TYPO3Classic, Version: version(root, path.Join(dir, classicCore, versionFile)),
				Scheduler: regular(root, path.Join(dir, classicScheduler)) && schedulerRe.Match(read(root, path.Join(dir, packageStates), maxConfig)),
				Locked:    locked(root, dir, path.Join(dir, "typo3conf/system/settings.php"), path.Join(dir, "typo3conf", lockName)),
			}, true
		}
	}

	return Project{}, false
}

// locked looks for the lock file of the backend: at the place the settings
// name, relative to the project folder, else at TYPO3's default places
// (TYPO3 12 uses typo3conf in both modes).
func locked(root *os.Root, dir, settings string, defaults ...string) bool {
	if m := lockFileRe.FindSubmatch(read(root, settings, maxConfig)); m != nil {
		defaults = []string{path.Join(dir, string(m[1]))}
	}

	for _, name := range defaults {
		if regular(root, name) {
			return true
		}
	}

	return false
}

// projectDirs are the folders to look in, relative to the home.
func projectDirs(webDir string) []string {
	if webDir == "" {
		return []string{sites.WebRootName}
	}

	doc := path.Join(sites.WebRootName, webDir)

	return []string{path.Dir(doc), doc}
}

func isDir(root *os.Root, name string) bool {
	fi, err := root.Stat(name)

	return err == nil && fi.IsDir()
}

func regular(root *os.Root, name string) bool {
	fi, err := root.Stat(name)

	return err == nil && fi.Mode().IsRegular()
}

func version(root *os.Root, name string) string {
	m := versionRe.FindSubmatch(read(root, name, maxVersionFile))
	if m == nil || !agentapi.ValidTYPO3Version(string(m[1])) {
		return ""
	}

	return string(m[1])
}

// read returns at most limit bytes of a regular file, nil when it cannot
// be read.
func read(root *os.Root, name string, limit int64) []byte {
	// O_NONBLOCK: a FIFO in place of the file does not block the agent.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()

	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil
	}

	b, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil
	}

	return b
}
