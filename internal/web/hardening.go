// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// hardeningSrc renders the site's hardening rules (ADR-0017 Part 4) into
// the server block that serves its files, before "location /" and the PHP
// location: nginx takes the first regular expression location that
// matches, so these come first, and a hidden PHP file such as
// /.git/x.php never reaches PHP. Every answer is 404, which does not tell
// whether the file exists. Every pattern is built in Go from paths that
// passed agentapi.WebHardening.Validate and regexp.QuoteMeta; it never
// holds a backslash followed by t, r or n, which nginx would turn into a
// control character inside quotes.
const hardeningSrc = `{{define "hardening"}}

    # Hidden files stay hidden, except /.well-known (RFC 8615).
    location ~ /\.(?!well-known/) {
        return 404;
    }
    {{- with .HD}}
    {{- with .ConfigRe}}

    # Dumps, backups, logs, databases, keys and editor copies are never served (ADR-0017).
    location ~* "{{.}}" {
        return 404;
    }
    {{- end}}
    {{- with .ExtRe}}

    # Blocked file endings (ADR-0017 Addendum 2).
    location ~* "{{.}}" {
        return 404;
    }
    {{- end}}
    {{- with .DenyDirsRe}}

    # Blocked folders (ADR-0017).
    location ~ "{{.}}" {
        return 404;
    }
    {{- end}}
    {{- with .NoPHPRe}}

    # PHP never runs in these folders (ADR-0017).
    location ~* "{{.}}" {
        return 404;
    }
    {{- end}}
    {{- range .DenyFiles}}

    location = /{{.}} {
        return 404;
    }
    {{- end}}
    {{- range .LimitFiles}}

    # At most {{$.HD.Rate}} requests per minute per address (ADR-0017).
    location = /{{.}} {
        limit_req zone={{$.HD.Zone}} burst={{$.HD.Burst}} nodelay;
        {{- if $.HD.AIZone}}
        # nginx inherits no limit_req into a location with its own (ADR-0095).
        limit_req zone={{$.HD.AIZone}} burst={{$.HD.AIBurst}} nodelay;
        {{- end}}
        limit_req_status 429;
        {{- template "phpbody" $}}
    }
    {{- end}}
    {{- end}}
{{- end}}`

// aiCrawlerSrc renders the AI crawler rule of a site (ADR-0095) at the
// level of its server block, so it applies to every location; locations
// with their own limit_req repeat the limit (hardeningSrc). The variable
// $hostashi_ai_crawler_req of the main configuration is empty for other
// visitors and for robots.txt and ACME challenges, which stay open.
const aiCrawlerSrc = `{{define "aicrawlers"}}
    {{- with .}}
    {{- if .AIBlock}}

    # AI crawlers are refused (ADR-0095).
    if ($hostashi_ai_crawler_req) {
        return 403;
    }
    {{- else if .AIZone}}

    # At most {{.AIRate}} requests per minute by all AI crawlers together (ADR-0095).
    limit_req zone={{.AIZone}} burst={{.AIBurst}} nodelay;
    limit_req_status 429;
    {{- end}}
    {{- end}}
{{- end}}`

// aiCrawlerRe matches the User-Agent of every AI crawler in
// agentapi.AICrawlerAgents as a whole word, for a case-insensitive map
// entry of the main configuration.
var aiCrawlerRe = func() string {
	alts := make([]string, 0, len(agentapi.AICrawlerAgents))
	for _, a := range agentapi.AICrawlerAgents {
		alts = append(alts, regexp.QuoteMeta(strings.ToLower(a)))
	}

	return `(?:^|[^a-z0-9_-])(?:` + strings.Join(alts, "|") + `)(?:[^a-z0-9_-]|$)`
}()

// hardeningView is what the hardening template renders for one site.
type hardeningView struct {
	ConfigRe, ExtRe, DenyDirsRe, NoPHPRe string
	DenyFiles, LimitFiles                []string
	// Zone is the site's rate limit zone, empty without LimitFiles.
	Zone        string
	Rate, Burst int
	// AIZone is the site's rate limit zone for AI crawlers, empty unless
	// they are limited; AIBlock refuses them (ADR-0095).
	AIZone          string
	AIRate, AIBurst int
	AIBlock         bool
}

// configFileRe matches the names in agentapi.ConfigFileSuffixes.
var configFileRe = func() string {
	alts := make([]string, 0, len(agentapi.ConfigFileSuffixes))
	for _, s := range agentapi.ConfigFileSuffixes {
		alts = append(alts, regexp.QuoteMeta(s))
	}

	return "(?:" + strings.Join(alts, "|") + ")$"
}()

// quotedAlts joins paths, each quoted for a regular expression.
func quotedAlts(paths []string) string {
	alts := make([]string, 0, len(paths))
	for _, p := range paths {
		alts = append(alts, regexp.QuoteMeta(p))
	}

	return "(?:" + strings.Join(alts, "|") + ")"
}

// newHardeningView returns nil when the site has no rules beyond the
// fixed hidden-file rule. Rules that need PHP are left out without it.
func newHardeningView(s Site) *hardeningView {
	h := s.Hardening
	if h.IsZero() {
		return nil
	}

	v := &hardeningView{DenyFiles: h.DenyFiles}

	if h.ConfigFiles {
		v.ConfigRe = configFileRe
	}

	if len(h.DenyExtensions) > 0 {
		v.ExtRe = quotedAlts(h.DenyExtensions) + "$"
	}

	if len(h.DenyDirs) > 0 {
		// The folder itself too: without it, nginx would answer /folder
		// with a redirect to /folder/ and so reveal it.
		v.DenyDirsRe = "^/" + quotedAlts(h.DenyDirs) + "(?:/|$)"
	}

	switch h.AICrawlers {
	case agentapi.AICrawlersBlock:
		v.AIBlock = true
	case agentapi.AICrawlersLimit:
		v.AIZone = "hostashi_ai_" + hex.EncodeToString([]byte(s.User))
		v.AIRate, v.AIBurst = agentapi.AICrawlerRate, agentapi.AICrawlerBurst
	}

	if s.PHPSocket != "" {
		if len(h.NoPHPDirs) > 0 {
			v.NoPHPRe = "^/" + quotedAlts(h.NoPHPDirs) + `/.*\.(?:php|phtml|phar)$`
		}

		if len(h.LimitFiles) > 0 {
			v.LimitFiles = h.LimitFiles
			v.Zone = "hostashi_limit_" + hex.EncodeToString([]byte(s.User))
			v.Rate, v.Burst = agentapi.LimitRate, agentapi.LimitBurst
		}
	}

	return v
}
