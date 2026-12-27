// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// Comparing WordPress and its plugins with the originals (ADR-0103). The
// agent reads which versions a site has from its files as text; the panel
// gets the checksums of those versions from WordPress.org and hands them
// to the agent; the site's scan unit compares, as the site user.

// The operations of the comparison.
var (
	ScanInventoryOp = agentrpc.Op[ScanInventoryRequest, ScanInventory]{Name: "site.scan.inventory"}
	ScanOriginalsOp = agentrpc.Op[ScanOriginalsRequest, ScanOriginals]{Name: "site.scan.originals"}
	ScanReplaceOp   = agentrpc.Op[ScanReplaceRequest, ScanReplaced]{Name: "site.scan.replace"}
)

// Signatures of the comparison.
const (
	// SignatureModified: a file of WordPress or of a plugin is not what
	// WordPress.org published for this version.
	SignatureModified = "Hostashi.WordPress.Modified"
	// SignatureAdded: a PHP file with code in a folder of WordPress or of
	// a plugin that WordPress.org did not publish.
	SignatureAdded = "Hostashi.WordPress.Added"
)

// Bounds of the comparison.
const (
	// MaxOriginalFiles is how many files one site.scan.originals carries;
	// a larger plugin needs several.
	MaxOriginalFiles = 10000
	// maxOriginalSums: WordPress.org lists several checksums for a file
	// that was published in more than one form.
	maxOriginalSums = 16
	// MaxReplaceSize bounds the content of site.scan.replace, which must
	// fit into one message with its base64.
	MaxReplaceSize = 5 << 19
)

// ScanInventoryRequest asks what WordPress a site has. WebDir is the
// site's document root below htdocs.
type ScanInventoryRequest struct {
	Site   string `json:"site"`
	WebDir string `json:"webDir,omitempty"`
}

// Validate implements agentrpc's request check.
func (r ScanInventoryRequest) Validate() error {
	return errors.Join(ValidateSiteUser(r.Site), ValidateWebDir(r.WebDir))
}

// ScanInventory is the WordPress in a site's document root, as its files
// say. The site user writes them: none of it is trusted.
type ScanInventory struct {
	Site string `json:"site"`
	// Dir is WordPress's folder relative to the home, "" when there is no
	// WordPress.
	Dir string `json:"dir,omitempty"`
	// Version and Locale are of WordPress itself. Version is "" when the
	// files do not name a valid one; Locale is "" for English.
	Version string `json:"version,omitempty"`
	Locale  string `json:"locale,omitempty"`
	// Plugins are what is in wp-content/plugins, at most MaxWPPlugins.
	Plugins []ScanPlugin `json:"plugins,omitempty"`
}

// ScanPlugin is a plugin's folder, or a PHP file next to those folders,
// which never has a Version here.
type ScanPlugin struct {
	// Slug is the folder's name, which is the plugin's name on
	// WordPress.org.
	Slug string `json:"slug"`
	// Version is "" when the folder has no plugin header with a valid one.
	Version string `json:"version,omitempty"`
	// Elsewhere: the plugin says it is updated from somewhere else.
	Elsewhere bool `json:"elsewhere,omitempty"`
}

var (
	wpLocaleRe     = regexp.MustCompile(`^[a-z]{2,3}(_[A-Z]{2})?(_[a-z0-9]{1,20})?$`)
	originalSumsRe = regexp.MustCompile(`^([0-9a-f]{32}|[0-9a-f]{64})$`)
)

// ValidWPLocale reports whether s can be a language of WordPress.
func ValidWPLocale(s string) bool { return wpLocaleRe.MatchString(s) }

// OriginalFile is one published file: its path in the component and the
// MD5 or SHA-256 it may have, as hex.
type OriginalFile struct {
	Path string   `json:"p"`
	Sums []string `json:"s"`
}

// ScanOriginalsRequest hands the agent the published files of WordPress
// (Slug "") or of one plugin for the run ID. Seq counts the requests of a
// run from 0; 0 starts over. The files of one component may take several
// requests in a row.
type ScanOriginalsRequest struct {
	Site    string         `json:"site"`
	ID      int64          `json:"id"`
	WebDir  string         `json:"webDir,omitempty"`
	Seq     int            `json:"seq"`
	Slug    string         `json:"slug,omitempty"`
	Version string         `json:"version"`
	Files   []OriginalFile `json:"files"`
}

// Validate implements agentrpc's request check.
func (r ScanOriginalsRequest) Validate() error {
	errs := []error{ValidateSiteUser(r.Site), ValidateWebDir(r.WebDir)}

	if r.ID <= 0 || r.Seq < 0 {
		errs = append(errs, fmt.Errorf("invalid scan id %d or number %d", r.ID, r.Seq))
	}

	if r.Slug != "" {
		errs = append(errs, ValidateWPSlug(r.Slug))
	}

	if !ValidWPVersion(r.Version) {
		errs = append(errs, fmt.Errorf("invalid version %q", r.Version))
	}

	if len(r.Files) == 0 || len(r.Files) > MaxOriginalFiles {
		errs = append(errs, fmt.Errorf("1 to %d files, got %d", MaxOriginalFiles, len(r.Files)))
	}

	for _, f := range r.Files {
		if err := ValidateOriginalFile(f); err != nil {
			errs = append(errs, err)

			break
		}
	}

	return errors.Join(errs...)
}

// ValidateOriginalFile checks one published file.
func ValidateOriginalFile(f OriginalFile) error {
	if err := ValidateScanPath(f.Path); err != nil {
		return err
	}

	if len(f.Sums) == 0 || len(f.Sums) > maxOriginalSums {
		return fmt.Errorf("%q has %d checksums", f.Path, len(f.Sums))
	}

	for _, s := range f.Sums {
		if !originalSumsRe.MatchString(s) {
			return fmt.Errorf("%q has the invalid checksum %q", f.Path, s)
		}
	}

	return nil
}

// ScanOriginals answers site.scan.originals.
type ScanOriginals struct {
	// Next is the Seq the agent expects next.
	Next int `json:"next"`
}

// The results for a component.
const (
	// CompareDone: compared; what differs is a finding.
	CompareDone = "compared"
	// CompareDiffers: hardly any file is the published one, so this is
	// another plugin with the same name and version.
	CompareDiffers = "differs"
	// CompareChanged: the version changed while the files were compared.
	CompareChanged = "changed"
)

// ScanCompared is what a finished comparison covered.
type ScanCompared struct {
	Components []ComparedComponent `json:"components"`
	// Skipped counts files that could not be compared: unreadable ones
	// and links out of the home.
	Skipped int `json:"skipped,omitempty"`
}

// ComparedComponent is WordPress (Slug "") or a plugin.
type ComparedComponent struct {
	Slug    string `json:"slug,omitempty"`
	Version string `json:"version"`
	// Result is CompareDone, CompareDiffers or CompareChanged.
	Result string `json:"result"`
}

// ScanReplaceRequest puts the published content in place of a changed file
// (site.scan.replace), only while the file still has the SHA-256 of the
// finding. The changed file goes to the quarantine.
type ScanReplaceRequest struct {
	Site    string `json:"site"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Content []byte `json:"content"`
}

// Validate implements agentrpc's request check.
func (r ScanReplaceRequest) Validate() error {
	var size error
	if len(r.Content) > MaxReplaceSize {
		size = fmt.Errorf("the file is larger than %d bytes", MaxReplaceSize)
	}

	return errors.Join(ValidateSiteUser(r.Site), ValidateScanPath(r.Path), ValidateSHA256(r.SHA256), size)
}

// ScanReplaced answers site.scan.replace.
type ScanReplaced struct {
	// Item is the changed file in the quarantine.
	Item QuarantineItem `json:"item"`
	// SHA256 is of the content that is there now.
	SHA256 string `json:"sha256"`
}
