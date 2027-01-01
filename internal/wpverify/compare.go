// SPDX-License-Identifier: AGPL-3.0-or-later

package wpverify

import (
	"bufio"
	"crypto/md5" // #nosec G501 -- WordPress.org publishes MD5 only for WordPress itself
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/phpcode"
)

const (
	// Prefix begins every line Main prints. The scan log's other lines
	// begin with a path or a word of ClamAV.
	Prefix = "hostashi-compare: "
	// maxPHP is how much of an added file is read to see whether it runs
	// code; one that is undecided there is reported.
	maxPHP = 1 << 20
	// maxFindings bounds the findings of a comparison.
	maxFindings = agentapi.MaxScanFindings
	// A component with at least differsMin published files of which fewer
	// than one in differsPart match is another plugin of the same name. A
	// small plugin is always compared, so changing its only file does not
	// hide it.
	differsMin  = 10
	differsPart = 10
)

// dockerConfigName is the wp-config.php of the official Docker image of
// WordPress. It stays behind when such a site moves here.
const dockerConfigName = "wp-config-docker.php"

// dockerConfigSums are the SHA-256 of every wp-config-docker.php in the
// images of WordPress 5.7 to 7.2. WordPress.org publishes no checksum for
// the file. An unknown version is reported, like any other added file.
var dockerConfigSums = []string{
	"7b994353fef528b6959d6332df0ed0757ae36b8c89a7a0ade8df3f38ac351d6f", // 5.7.0
	"4f566280d28602e9147b631333134708b6775a9453eda16f85bac72565fd806b", // 5.7.2
	"f8e340583c456306b37cea44e76840a0f5c068ab5339c5a2da5b63b24ad78fdd", // 5.8.1
	"c91790d6ab26836b75c0f65acd9a69abdd8f855b775bb203301841088862d4fc", // 5.8.2
	"df368ec1b31ca1d7fdb6bada3531557e9887cf7c7ba1ade9b9602acaa3c58c82", // 6.1.1
	"ae6dcd60ec344ff42bee35264ec90ea5661625804bd7cbd0c7db84f93ebc5ea3", // 6.4.1
	"11a8d9861581221f9b47a71595d872aad9ed794f522f555d58ff6a2251d72400", // 6.4.3
	"2ac1cb9f2156500f267ac140d514250defbd252e26c4b1f8c8af60db869c6c39", // 6.6.2
	"1513f88b7252f29790f0acad201b1ef0d442f0d80e88c33e4a6d473615084162", // 6.8.2
	"ca0600c4959428e305952d998837d52599fe8ca57fd75dbd94c1178d167f63e8", // 7.1.4
}

// ErrRoot: the comparison runs as the site user only.
var ErrRoot = errors.New("wpverify: must not run as root")

// Originals is one record of the file the agent stores for Main: the
// folder of WordPress and some published files of a component. A component
// may take several records in a row.
type Originals struct {
	Dir     string                  `json:"dir"`
	Slug    string                  `json:"slug,omitempty"`
	Version string                  `json:"version"`
	Files   []agentapi.OriginalFile `json:"files"`
}

// line is one line of Main's output.
type line struct {
	Path string `json:"path,omitempty"`
	// Added: the file is not a published one; else it is a changed one.
	Added bool `json:"added,omitempty"`
	// Done is the last line.
	Done *agentapi.ScanCompared `json:"done,omitempty"`
}

// Main is `hostashi wp-compare HOME ORIGINALS`.
func Main(args []string, euid int, out io.Writer) error {
	if euid == 0 {
		return ErrRoot
	}

	if len(args) != 2 {
		return errors.New("wpverify: usage: hostashi wp-compare HOME ORIGINALS")
	}

	// The site's own processes run as the same user: a hacked one must not
	// reach into this process and change what it reports.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("wpverify: %w", err)
	}

	f, err := os.Open(args[1])
	if err != nil {
		return fmt.Errorf("wpverify: %w", err)
	}
	defer f.Close()

	return Compare(args[0], f, out)
}

// comparer compares the components of one site.
type comparer struct {
	root     *os.Root
	dir      string
	done     agentapi.ScanCompared
	findings int
}

// Compare compares the files below home with the originals and prints one
// line per finding and a last one with what was covered.
func Compare(home string, originals io.Reader, out io.Writer) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return fmt.Errorf("wpverify: %w", err)
	}
	defer root.Close()

	c := comparer{root: root, done: agentapi.ScanCompared{Components: []agentapi.ComparedComponent{}}}
	dec := json.NewDecoder(bufio.NewReaderSize(originals, 256<<10))
	found := map[string][]line{}

	var (
		cur  Originals
		sums map[string][]string
	)

	flush := func() {
		if sums != nil {
			res, lines := c.component(cur.Slug, sums)
			c.done.Components = append(c.done.Components, agentapi.ComparedComponent{Slug: cur.Slug, Version: cur.Version, Result: res})
			found[cur.Slug] = lines
		}
	}

	for {
		var rec Originals
		if err := dec.Decode(&rec); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return fmt.Errorf("wpverify: originals: %w", err)
		}

		if sums == nil || rec.Slug != cur.Slug {
			flush()

			sums = make(map[string][]string, len(rec.Files))
		}

		c.dir, cur = rec.Dir, Originals{Slug: rec.Slug, Version: rec.Version}
		for _, f := range rec.Files {
			sums[f.Path] = f.Sums
		}
	}

	flush()

	// An update may have replaced files meanwhile: then the originals are
	// of another version, and the next scan compares again.
	now := map[string]string{}

	if inv := find(root, c.dir); inv.Dir != "" {
		now[""] = inv.Version
		for _, p := range inv.Plugins {
			now[p.Slug] = p.Version
		}
	}

	w := bufio.NewWriter(out)

	for i, comp := range c.done.Components {
		if now[comp.Slug] != comp.Version {
			c.done.Components[i].Result = agentapi.CompareChanged

			continue
		}

		for _, l := range found[comp.Slug] {
			if err := write(w, l); err != nil {
				return err
			}
		}
	}

	if err := write(w, line{Done: &c.done}); err != nil {
		return err
	}

	if err := w.Flush(); err != nil {
		return fmt.Errorf("wpverify: %w", err)
	}

	return nil
}

func write(w io.Writer, l line) error {
	b, err := json.Marshal(l)
	if err == nil {
		_, err = fmt.Fprintf(w, "%s%s\n", Prefix, b)
	}

	if err != nil {
		return fmt.Errorf("wpverify: %w", err)
	}

	return nil
}

// ignored are published files whose change means nothing: people and
// updates of the directory's texts change them, and nothing runs them.
func ignored(slug, p string) bool {
	return slug != "" && (strings.EqualFold(p, "readme.txt") || strings.EqualFold(p, "readme.md"))
}

// covered reports whether the comparison of WordPress itself looks at a
// published file. The archive also holds default themes and Akismet, which
// have their own versions once they are updated.
func covered(p string) bool {
	return !strings.HasPrefix(p, "wp-content/") || p == pluginsDir+"/hello.php"
}

// component compares WordPress (slug "") or a plugin.
func (c *comparer) component(slug string, sums map[string][]string) (string, []line) {
	base := c.dir
	if slug != "" {
		base = path.Join(c.dir, pluginsDir, slug)
	}

	var (
		out          []line
		all, matched int
	)

	names := make([]string, 0, len(sums))
	for p := range sums {
		names = append(names, p)
	}

	slices.Sort(names)

	for _, p := range names {
		if ignored(slug, p) || slug == "" && !covered(p) {
			continue
		}

		ok, err := c.same(path.Join(base, p), sums[p])
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			c.done.Skipped++

			continue
		}

		all++

		if ok {
			matched++

			continue
		}

		out = append(out, line{Path: path.Join(base, p)})
	}

	if slug != "" && all >= differsMin && matched*differsPart < all {
		return agentapi.CompareDiffers, nil
	}

	for _, p := range c.added(slug, base, sums) {
		out = append(out, line{Path: p, Added: true})
	}

	// One more than is reported lets the agent see that some are missing.
	if room := max(maxFindings+1-c.findings, 0); len(out) > room {
		out = out[:room]
	}

	c.findings += len(out)

	return agentapi.CompareDone, out
}

// same reports whether a file has one of the checksums.
func (c *comparer) same(name string, sums []string) (bool, error) {
	f, err := open(c.root, name)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var (
		m, s hash.Hash
		ws   []io.Writer
	)

	for _, v := range sums {
		if len(v) == hex.EncodedLen(sha256.Size) && s == nil {
			s = sha256.New()
			ws = append(ws, s)
		}
	}

	// MD5 only where there is nothing better.
	if s == nil {
		m = md5.New() // #nosec G401 -- see the import
		ws = append(ws, m)
	}

	if _, err := io.Copy(io.MultiWriter(ws...), f); err != nil {
		return false, err
	}

	h := s
	if h == nil {
		h = m
	}

	return slices.Contains(sums, hex.EncodeToString(h.Sum(nil))), nil
}

// added lists the PHP files with code that are in the component's folders
// but not published. For WordPress itself those are wp-admin, wp-includes
// and the wp-*.php files next to them.
func (c *comparer) added(slug, base string, sums map[string][]string) []string {
	var out []string

	look := func(name string) {
		rel := strings.TrimPrefix(name, base+"/")
		if _, ok := sums[rel]; ok || !phpcode.File(name) {
			return
		}

		b := read(c.root, name, maxPHP+1)

		switch {
		case b == nil:
			c.done.Skipped++
		case slug == "" && rel == dockerConfigName && isDockerConfig(b):
		case !phpcode.Runs(string(b[:min(len(b), maxPHP)]), len(b) > maxPHP):
		case agentapi.ValidateScanPath(name) != nil:
			c.done.Skipped++
		default:
			out = append(out, name)
		}
	}

	if slug != "" {
		c.walk(base, look)

		return out
	}

	for _, e := range readDir(c.root, base) {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "wp-") && e.Name() != "wp-config.php" {
			look(path.Join(base, e.Name()))
		}
	}

	c.walk(path.Join(base, "wp-admin"), look)
	c.walk(path.Join(base, "wp-includes"), look)

	return out
}

// isDockerConfig reports whether b is an unchanged wp-config-docker.php.
func isDockerConfig(b []byte) bool {
	h := sha256.Sum256(b)

	return slices.Contains(dockerConfigSums, hex.EncodeToString(h[:]))
}

// walk calls fn for everything below dir that is not a folder. A
// link to a folder is not entered.
func (c *comparer) walk(dir string, fn func(string)) {
	f, err := c.root.OpenFile(dir, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_DIRECTORY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	if err != nil {
		c.done.Skipped++

		return
	}

	es, err := f.ReadDir(-1)
	_ = f.Close()

	if err != nil {
		c.done.Skipped++
	}

	slices.SortFunc(es, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	for _, e := range es {
		name := filepath.Join(dir, e.Name())
		if e.IsDir() {
			c.walk(name, fn)
		} else {
			fn(name)
		}
	}
}

// Finding is one file of a comparison's output.
type Finding struct {
	// Path is relative to the home.
	Path  string
	Added bool
}

// ReadResult reads Main's lines out of a scan log. The result is nil when
// the last line is missing: then the comparison did not finish.
func ReadResult(log io.Reader) ([]Finding, *agentapi.ScanCompared) {
	var (
		out  []Finding
		done *agentapi.ScanCompared
	)

	r := bufio.NewReaderSize(log, 64<<10)

	for {
		b, err := r.ReadBytes('\n')
		if s, ok := strings.CutPrefix(string(b), Prefix); ok {
			var l line
			if json.Unmarshal([]byte(s), &l) == nil {
				if l.Done != nil {
					done = l.Done
				} else if l.Path != "" {
					out = append(out, Finding{Path: l.Path, Added: l.Added})
				}
			}
		}

		if err != nil {
			break
		}
	}

	if done == nil {
		return nil, nil
	}

	return out, done
}
