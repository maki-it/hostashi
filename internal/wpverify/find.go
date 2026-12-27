// SPDX-License-Identifier: AGPL-3.0-or-later

// Package wpverify compares the WordPress of a site and its plugins with
// what WordPress.org published (ADR-0103). The agent reads the installed
// versions with Find and stores the checksums the panel got for them; Main
// compares in the site's scan unit, as the site user, and prints what it
// found for the agent to read back (ReadResult).
//
// The files belong to the site user, so they are data that may be wrong or
// hostile: every path stays inside the site's home, also through a link,
// reads are bounded and nothing is executed.
package wpverify

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/phpcode"
	"github.com/maki-it/hostashi/internal/sites"
)

const (
	pluginsDir = "wp-content/plugins"
	// maxHeader is where WordPress looks for a plugin's header.
	maxHeader = 8 << 10
	// maxPluginFiles bounds the files of a plugin's folder that are looked
	// at for the header.
	maxPluginFiles = 200
	maxVersionFile = 64 << 10
)

var (
	wpVersionRe = regexp.MustCompile(`(?m)^\s*\$wp_version\s*=\s*['"]([^'"\n]{1,64})['"]\s*;`)
	wpLocaleRe  = regexp.MustCompile(`(?m)^\s*\$wp_local_package\s*=\s*['"]([^'"\n]{1,32})['"]\s*;`)
	nameRe      = headerRe("Plugin Name")
	versionRe   = headerRe("Version")
	updateRe    = headerRe("Update URI")
	// wporgRe matches the Update URI of a plugin that WordPress.org does
	// update.
	wporgRe = regexp.MustCompile(`^(https?://)?(wordpress\.org|w\.org)/plugins?/`)
)

// headerRe finds one field of a plugin's header, as WordPress reads it.
func headerRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?im)^(?:[ \t]*<\?php)?[ \t/*#@]*` + name + `:(.*)$`)
}

var errNotRegular = errors.New("wpverify: not a regular file")

// Find returns the WordPress in the document root of a site; Dir is ""
// when there is none or the home cannot be read.
func Find(home, webDir string) agentapi.ScanInventory {
	root, err := os.OpenRoot(home)
	if err != nil {
		return agentapi.ScanInventory{}
	}
	defer root.Close()

	return find(root, path.Join(sites.WebRootName, webDir))
}

func find(root *os.Root, dir string) agentapi.ScanInventory {
	b := read(root, path.Join(dir, "wp-includes/version.php"), maxVersionFile)
	if b == nil {
		return agentapi.ScanInventory{}
	}

	out := agentapi.ScanInventory{Dir: dir}

	if m := wpVersionRe.FindSubmatch(b); m != nil && agentapi.ValidWPVersion(string(m[1])) {
		out.Version = string(m[1])
	}

	if m := wpLocaleRe.FindSubmatch(b); m != nil && agentapi.ValidWPLocale(string(m[1])) {
		out.Locale = string(m[1])
	}

	for _, e := range readDir(root, path.Join(dir, pluginsDir)) {
		// A name that is not valid cannot be a plugin WordPress.org knows;
		// it is still named, as one that cannot be compared.
		if strings.HasPrefix(e.Name(), ".") || agentapi.ValidateScanPath(e.Name()) != nil || e.Type().IsRegular() && !looseFile(e.Name()) {
			continue
		}

		if len(out.Plugins) == agentapi.MaxWPPlugins {
			break
		}

		p := agentapi.ScanPlugin{Slug: strings.ToValidUTF8(e.Name(), "?")}
		if e.IsDir() && agentapi.ValidateWPSlug(p.Slug) == nil {
			p.Version, p.Elsewhere = plugin(root, path.Join(dir, pluginsDir, p.Slug), p.Slug)
		}

		out.Plugins = append(out.Plugins, p)
	}

	return out
}

// looseFile reports whether a file next to the plugins' folders is worth
// naming: a plugin of a single file, or whatever else PHP runs there.
// WordPress itself brings the other two.
func looseFile(name string) bool {
	return phpcode.File(name) && name != "index.php" && name != "hello.php"
}

// plugin reads the header of the plugin in dir: of <slug>.php if that has
// one, else of the first file with one.
func plugin(root *os.Root, dir, slug string) (version string, elsewhere bool) {
	var files []string

	for _, e := range readDir(root, dir) {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".php") {
			files = append(files, e.Name())
		}
	}

	if i := slices.Index(files, slug+".php"); i > 0 {
		files[0], files[i] = files[i], files[0]
	}

	for _, name := range files[:min(len(files), maxPluginFiles)] {
		b := read(root, path.Join(dir, name), maxHeader)
		if field(nameRe, b) == "" {
			continue
		}

		if v := field(versionRe, b); agentapi.ValidWPVersion(v) {
			version = v
		}

		uri := field(updateRe, b)

		return version, uri != "" && !wporgRe.MatchString(uri)
	}

	return "", false
}

func field(re *regexp.Regexp, b []byte) string {
	m := re.FindSubmatch(b)
	if m == nil {
		return ""
	}

	v := string(m[1])
	for _, end := range []string{"*/", "?>"} {
		v, _, _ = strings.Cut(v, end)
	}

	return strings.TrimSpace(v)
}

// readDir lists a folder, nil when it cannot.
func readDir(root *os.Root, name string) []fs.DirEntry {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil
	}
	defer f.Close()

	es, err := f.ReadDir(-1)
	if err != nil {
		return nil
	}

	slices.SortFunc(es, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	return es
}

// open opens a regular file. A link inside the home counts as the file it
// points to, as it does for PHP; one that leaves the home is an error.
func open(root *os.Root, name string) (*os.File, error) {
	// O_NONBLOCK: a FIFO in place of the file does not block.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}

	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()

		return nil, errors.Join(errNotRegular, err)
	}

	return f, nil
}

// read returns at most limit bytes of a regular file, nil when it cannot
// be read.
func read(root *os.Root, name string, limit int64) []byte {
	f, err := open(root, name)
	if err != nil {
		return nil
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil
	}

	return b
}
