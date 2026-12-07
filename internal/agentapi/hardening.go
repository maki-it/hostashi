// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// WebHardening are the hardening rules of a site (ADR-0017 Part 4,
// ADR-0069): typed switches and path lists that nginx answers with 404
// before the site's files or PHP see the request. Hidden files (dot paths
// except /.well-known/) always answer 404 and need no switch.
//
// Every path is relative to the site's document root, without a leading or
// trailing slash, with the rules of ValidateWebDir for each segment.
type WebHardening struct {
	// ConfigFiles answers 404 for dump, backup, log and editor files
	// (ConfigFileSuffixes), wherever they are below the document root.
	ConfigFiles bool `json:"configFiles,omitempty"`
	// NoPHPDirs are folders in which PHP never runs: a PHP file there
	// answers 404 instead of reaching PHP-FPM, for example
	// "wp-content/uploads". They need PHP.
	NoPHPDirs []string `json:"noPhpDirs,omitempty"`
	// DenyDirs are folders that are never served (404), with everything in
	// them.
	DenyDirs []string `json:"denyDirs,omitempty"`
	// DenyFiles are files that are never served (404), for example
	// "xmlrpc.php".
	DenyFiles []string `json:"denyFiles,omitempty"`
	// LimitFiles are PHP files that answer at most LimitRate requests per
	// minute and client address, with a burst of LimitBurst, and 429 above
	// it, for example "wp-login.php". They need PHP.
	LimitFiles []string `json:"limitFiles,omitempty"`
	// DenyExtensions are file name endings that are never served (404),
	// wherever they are below the document root, for example ".sh" or
	// ".tar.gz" (ADR-0017 Addendum 2). Lowercase; nginx compares them
	// without case.
	DenyExtensions []string `json:"denyExtensions,omitempty"`
	// AICrawlers is what nginx does with the AI crawlers of
	// AICrawlerAgents (ADR-0095): AICrawlersOff, AICrawlersLimit or
	// AICrawlersBlock.
	AICrawlers string `json:"aiCrawlers,omitempty"`
}

// Values of WebHardening.AICrawlers (ADR-0095).
const (
	// AICrawlersOff treats AI crawlers like every other visitor.
	AICrawlersOff = ""
	// AICrawlersLimit lets all AI crawlers together make AICrawlerRate
	// requests per minute to the site, with a burst of AICrawlerBurst,
	// and answers 429 above it.
	AICrawlersLimit = "limit"
	// AICrawlersBlock answers 403 to AI crawlers.
	AICrawlersBlock = "block"
)

// Rate limit of AICrawlersLimit: requests per minute for all AI crawlers
// of a site together, and the requests above the rate let through at once.
const (
	AICrawlerRate  = 60
	AICrawlerBurst = 10
)

// AICrawlerAgents are the User-Agent tokens of AI crawlers that
// WebHardening.AICrawlers acts on (ADR-0095), from the vendors'
// documentation. nginx matches them as whole words, without case.
// Google-Extended and Applebot-Extended are robots.txt tokens only and
// never appear in a request, so they are not here.
var AICrawlerAgents = []string{
	// OpenAI
	"GPTBot", "OAI-SearchBot", "ChatGPT-User",
	// Anthropic
	"ClaudeBot", "Claude-User", "Claude-SearchBot", "anthropic-ai",
	// Perplexity
	"PerplexityBot", "Perplexity-User",
	// Common Crawl, ByteDance, Amazon
	"CCBot", "Bytespider", "Amazonbot",
	// Meta
	"meta-externalagent", "meta-externalfetcher",
	// Others
	"cohere-ai", "Diffbot", "DuckAssistBot", "MistralAI-User", "YouBot",
}

// MaxHardeningPaths bounds each path list of WebHardening.
const MaxHardeningPaths = 20

// Rate limit of WebHardening.LimitFiles: requests per minute per client
// address, and the requests above the rate that are let through at once.
const (
	LimitRate  = 12
	LimitBurst = 10
)

// ConfigFileSuffixes are the file name endings that WebHardening.ConfigFiles
// answers with 404: database dumps (also compressed), backups and editor
// copies, logs and environment or ini files. Lowercase; nginx compares
// them without case.
var ConfigFileSuffixes = []string{
	".sql", ".sql.gz", ".sql.bz2", ".sql.xz", ".sql.zst", ".dump",
	".bak", ".backup", ".old", ".orig", ".save", ".swp", ".swo", "~",
	".log", ".env", ".ini",
	// SQLite databases and private keys (ADR-0017 Addendum 2).
	".sqlite", ".sqlite3", ".db",
	".pem", ".key", ".p12", ".pfx",
}

// MaxExtensionLen bounds each entry of WebHardening.DenyExtensions, with
// its leading dot.
const MaxExtensionLen = 16

// phpExtensions are the endings PHP-FPM runs. Blocking them would answer
// 404 for every PHP page of the site; folders without PHP are the rule
// for that.
var phpExtensions = []string{".php", ".phtml", ".phar"}

// ValidateExtension checks one entry of WebHardening.DenyExtensions: a dot,
// then lowercase letters and digits in parts separated by single dots, at
// most MaxExtensionLen characters, and no PHP ending.
func ValidateExtension(e string) error {
	if len(e) < 2 || len(e) > MaxExtensionLen {
		return fmt.Errorf("blocked ending %q: use 2 to %d characters", e, MaxExtensionLen)
	}

	if e[0] != '.' {
		return fmt.Errorf("blocked ending %q: start with a dot, for example .sh", e)
	}

	for _, part := range strings.Split(e[1:], ".") {
		if part == "" {
			return fmt.Errorf("blocked ending %q: no empty part between dots", e)
		}

		for _, c := range part {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
				return fmt.Errorf("blocked ending %q: use lowercase letters, digits and dots only", e)
			}
		}
	}

	if slices.Contains(phpExtensions, e) {
		return fmt.Errorf("blocked ending %q: PHP files can't be blocked by ending; use folders without PHP", e)
	}

	return nil
}

// IsZero reports whether no rule beyond the fixed ones is set.
func (h WebHardening) IsZero() bool {
	return !h.ConfigFiles && len(h.NoPHPDirs) == 0 && len(h.DenyDirs) == 0 && len(h.DenyFiles) == 0 && len(h.LimitFiles) == 0 && len(h.DenyExtensions) == 0 &&
		h.AICrawlers == AICrawlersOff
}

// Validate checks every path list. php tells whether the site runs PHP,
// which NoPHPDirs and LimitFiles need.
func (h WebHardening) Validate(php bool) error {
	switch h.AICrawlers {
	case AICrawlersOff, AICrawlersLimit, AICrawlersBlock:
	default:
		return fmt.Errorf("hardening: AI crawlers %q: use %q, %q or nothing", h.AICrawlers, AICrawlersLimit, AICrawlersBlock)
	}

	if !php && (len(h.NoPHPDirs) > 0 || len(h.LimitFiles) > 0) {
		return errors.New("hardening: folders without PHP and rate limited files need PHP")
	}

	lists := []struct {
		name  string
		paths []string
	}{
		{"folder without PHP", h.NoPHPDirs},
		{"blocked folder", h.DenyDirs},
		{"blocked file", h.DenyFiles},
		{"rate limited file", h.LimitFiles},
	}

	for _, l := range lists {
		if len(l.paths) > MaxHardeningPaths {
			return fmt.Errorf("hardening: more than %d entries of %ss", MaxHardeningPaths, l.name)
		}

		seen := map[string]bool{}

		for _, p := range l.paths {
			if p == "" {
				return fmt.Errorf("hardening: empty %s", l.name)
			}

			if err := ValidateWebDir(p); err != nil {
				return fmt.Errorf("hardening: %s %q: use names of letters, digits, '.', '_' and '-', separated by '/', without a leading slash", l.name, p)
			}

			if seen[p] {
				return fmt.Errorf("hardening: %s %q is listed twice", l.name, p)
			}

			seen[p] = true
		}
	}

	if len(h.DenyExtensions) > MaxHardeningPaths {
		return fmt.Errorf("hardening: more than %d blocked endings", MaxHardeningPaths)
	}

	seenExt := map[string]bool{}

	for _, e := range h.DenyExtensions {
		if err := ValidateExtension(e); err != nil {
			return fmt.Errorf("hardening: %w", err)
		}

		if seenExt[e] {
			return fmt.Errorf("hardening: blocked ending %q is listed twice", e)
		}

		seenExt[e] = true
	}

	for _, f := range h.LimitFiles {
		if !strings.HasSuffix(f, ".php") {
			return fmt.Errorf("hardening: rate limited file %q: only PHP files can be rate limited", f)
		}

		// nginx refuses two exact locations for the same path.
		if slices.Contains(h.DenyFiles, f) {
			return fmt.Errorf("hardening: %q is blocked and rate limited; choose one", f)
		}
	}

	return nil
}
