// SPDX-License-Identifier: AGPL-3.0-or-later

// Package acmeerr reads the error of a failed certificate attempt, as lego
// writes it, and says in a few words what went wrong. The panel's web UI
// does the same in web/src/certProblem.ts; both read the same messages and
// share their test cases, so the two stay alike.
package acmeerr

import (
	"net/url"
	"regexp"
	"strings"
)

// Kind names a failure the panel can explain.
type Kind string

// The kinds of failure; Other for the rest.
const (
	Elsewhere   Kind = "elsewhere"
	NotFound    Kind = "notFound"
	DNS         Kind = "dns"
	Connection  Kind = "connection"
	TLS         Kind = "tls"
	RateLimited Kind = "rateLimited"
	CAA         Kind = "caa"
	Rejected    Kind = "rejected"
	TXT         Kind = "txt"
	Unreachable Kind = "unreachable"
	Other       Kind = "other"
)

// Problem is what a stored error says.
type Problem struct {
	Kind   Kind
	Domain string // the name the problem is about, where the error names one
	IP     string // the address Let's Encrypt connected to
	Host   string // the host that answered, where it is not the domain
	Status string // the HTTP status of that answer
	More   int    // how many more names failed in the same attempt
}

var (
	typeRe     = regexp.MustCompile(`urn:ietf:params:acme:error:([A-Za-z]+)\s*::\s*`)
	domainRe   = regexp.MustCompile(`(?i)\[([a-z0-9*][a-z0-9.*-]*\.[a-z0-9-]+): `)
	ipRe       = regexp.MustCompile(`(?i)^((?:\d{1,3}\.){3}\d{1,3}|[0-9a-f]*:[0-9a-f:]*[0-9a-f]):\s`)
	responseRe = regexp.MustCompile(`(?i)Invalid response from (\S+?):? "?(\d{3})`)
	fetchRe    = regexp.MustCompile(`(?i)Fetching (https?://\S+?):`)
	lookupRe   = regexp.MustCompile(`(?i)looking up (?:A|AAAA|CAA|TXT) for (\S+)`)
	detailEnd  = regexp.MustCompile(`\] \[|\]$|, url: `)
	txtRe      = regexp.MustCompile(`(?i)TXT record`)
	propRe     = regexp.MustCompile(`(?i)propagation|TXT record`)
	unreachRe  = regexp.MustCompile(`(?i)acme-v02\.api\.letsencrypt\.org|acme-staging|directory|dial tcp|i/o timeout|no such host`)
)

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	return strings.ToLower(u.Hostname())
}

// sameSite reports whether host is the domain or its www twin.
func sameSite(host, domain string) bool {
	strip := func(s string) string { return strings.TrimPrefix(strings.ToLower(s), "www.") }

	return strip(host) == strip(domain)
}

// Explain reads a stored certificate error. Unknown text is Other.
func Explain(raw string) Problem {
	var p Problem

	domains := domainRe.FindAllStringSubmatch(raw, -1)
	if len(domains) > 0 {
		p.Domain = strings.ToLower(domains[0][1])
		p.More = len(domains) - 1
	}

	typ, detail := "", raw
	if m := typeRe.FindStringSubmatchIndex(raw); m != nil {
		typ, detail = raw[m[2]:m[3]], raw[m[1]:]
	}

	if loc := detailEnd.FindStringIndex(detail); loc != nil {
		detail = detail[:loc[0]]
	}

	detail = strings.TrimSpace(detail)

	if m := ipRe.FindStringSubmatch(detail); m != nil {
		p.IP = m[1]
	}

	resp := responseRe.FindStringSubmatch(detail)
	link := ""

	if resp != nil {
		p.Status, link = resp[2], resp[1]
	} else if m := fetchRe.FindStringSubmatch(detail); m != nil {
		link = m[1]
	}

	answered := ""
	if link != "" {
		answered = hostOf(link)
	}

	if p.Domain == "" {
		if m := lookupRe.FindStringSubmatch(detail); m != nil {
			p.Domain = strings.ToLower(strings.TrimSuffix(m[1], "."))
		} else if resp == nil {
			p.Domain = answered
		}
	}

	switch typ {
	case "unauthorized", "incorrectResponse":
		switch {
		case txtRe.MatchString(detail):
			p.Kind = TXT
		case resp != nil && answered != "" && p.Domain != "" && !sameSite(answered, p.Domain):
			p.Kind, p.Host = Elsewhere, answered
		default:
			p.Kind = NotFound
		}
	case "dns":
		p.Kind = DNS
		if strings.Contains(strings.ToUpper(detail), "TXT") {
			p.Kind = TXT
		}
	case "connection":
		p.Kind = Connection
	case "tls":
		p.Kind = TLS
	case "rateLimited":
		p.Kind = RateLimited
	case "caa":
		p.Kind = CAA
	case "rejectedIdentifier", "invalidContact":
		p.Kind = Rejected
	default:
		switch {
		case propRe.MatchString(raw):
			p.Kind = TXT
		case typ == "" && unreachRe.MatchString(raw):
			p.Kind = Unreachable
		default:
			p.Kind = Other
		}
	}

	return p
}

// short holds the few words for each kind, English and German, as the web
// UI says them (certificate.problem.short).
var short = map[Kind][2]string{
	Elsewhere:   {"the domain points to another server", "die Domain zeigt auf einen anderen Server"},
	NotFound:    {"check file not found", "Prüfdatei nicht gefunden"},
	DNS:         {"no DNS record", "kein DNS-Eintrag"},
	Connection:  {"no connection on port 80", "keine Verbindung auf Port 80"},
	TLS:         {"the redirect to HTTPS failed", "die Weiterleitung auf HTTPS ist fehlgeschlagen"},
	RateLimited: {"Let's Encrypt rate limit reached", "Limit von Let's Encrypt erreicht"},
	CAA:         {"a CAA record forbids Let's Encrypt", "ein CAA-Eintrag verbietet Let's Encrypt"},
	Rejected:    {"Let's Encrypt refuses this name", "Let's Encrypt lehnt diesen Namen ab"},
	TXT:         {"TXT record not found (DNS check)", "TXT-Eintrag nicht gefunden (DNS-Prüfung)"},
	Unreachable: {"Let's Encrypt could not be reached", "Let's Encrypt war nicht erreichbar"},
	Other:       {"no certificate was issued", "es wurde kein Zertifikat ausgestellt"},
}

// Short is the problem in a few words, lower case to follow a colon, with
// the address and status where they help.
func (p Problem) Short(german bool) string {
	words, ok := short[p.Kind]
	if !ok {
		words = short[Other]
	}

	s := words[0]
	if german {
		s = words[1]
	}

	var extra []string

	switch p.Kind {
	case NotFound:
		extra = []string{p.Status, p.IP}
	case Elsewhere, Connection:
		extra = []string{p.IP}
	case DNS, TLS, RateLimited, CAA, Rejected, TXT, Unreachable, Other:
		// The words say it all.
	}

	var tail []string

	for _, e := range extra {
		if e != "" {
			tail = append(tail, e)
		}
	}

	if len(tail) > 0 {
		s += " (" + strings.Join(tail, ", ") + ")"
	}

	return s
}
