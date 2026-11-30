// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// The output of hostashi doctor -checkmk is a Checkmk local check
// (ADR-0083): one line per service,
//
//	<state> "<service>" <metrics> <summary>\n<details>
//
// with state 0 (OK), 1 (WARN) or 2 (CRIT). Each check ID becomes one
// service on the host, and a per-site check one service per site, so a
// new site shows up at the next service discovery. Checks that share an
// ID and site, such as the free space of several file systems, are one
// service with the worst state.

// checkMKPrefix starts every service name, so the services sort together
// and a rule in Checkmk can match them.
const checkMKPrefix = "Hostashi "

var checkMKState = map[string]int{agentapi.DoctorOK: 0, agentapi.DoctorWarn: 1, agentapi.DoctorFail: 2}

// checkMKMetrics maps a check ID to the metric it reports and the
// parameter that holds the value.
var checkMKMetrics = map[string]struct{ name, param string }{
	"site.tls":      {"cert_days_left", "days"},
	"system.backup": {"backup_age_hours", "hours"},
}

type checkMKService struct {
	name    string
	state   int
	summary []string
	details []string
	metric  string
}

func printCheckMK(w io.Writer, r agentapi.DoctorReport) {
	var (
		order []string
		svc   = map[string]*checkMKService{}
	)

	for _, c := range r.Checks {
		name := checkMKPrefix + c.ID
		if c.Site != "" {
			name += " " + c.Site
		}

		name = checkMKName(name)

		s, ok := svc[name]
		if !ok {
			s = &checkMKService{name: name}
			svc[name] = s
			order = append(order, name)
		}

		state, known := checkMKState[c.Status]
		if !known {
			state = 3 // UNKNOWN: an agent newer than this command
		}

		if checkMKRank(state) > checkMKRank(s.state) {
			s.state = state
		}

		s.summary = append(s.summary, checkMKText(c.Summary))

		if c.Hint != "" {
			s.details = append(s.details, checkMKText(c.Hint))
		}

		if m, ok := checkMKMetrics[c.ID]; ok && s.metric == "" {
			if v := c.Params[m.param]; v != "" && isNumber(v) {
				s.metric = m.name + "=" + v
			}
		}
	}

	for _, name := range order {
		s := svc[name]

		metric := s.metric
		if metric == "" {
			metric = "-"
		}

		text := strings.Join(s.summary, "; ")
		if len(s.details) > 0 {
			text += `\n` + strings.Join(s.details, `\n`)
		}

		fmt.Fprintf(w, "%d \"%s\" %s %s\n", s.state, s.name, metric, text)
	}
}

// checkMKRank orders the states from good to bad: CRIT is worse than
// UNKNOWN.
func checkMKRank(state int) int {
	return [...]int{0, 1, 3, 2}[state]
}

// printCheckMKDown reports that the agent did not answer, as one
// critical service.
func printCheckMKDown(w io.Writer, err error) {
	fmt.Fprintf(w, "2 \"%sagent\" - the agent does not answer: %s\\nCheck it with: systemctl status hostashi-agent\n", checkMKPrefix, checkMKText(err.Error()))
}

// checkMKName keeps a service name to characters that need no quoting
// in Checkmk: check IDs and site names already are.
func checkMKName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ', r == '.', r == '-', r == '_', r == '@':
			return r
		}

		return '_'
	}, s)
}

// checkMKText keeps a text on one line and away from Checkmk's markup: a
// pipe would start metrics and a backslash an escape.
func checkMKText(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t':
			return ' '
		case '|', '\\':
			return '/'
		}

		return r
	}, strings.TrimSpace(s))
}

func isNumber(s string) bool {
	for i, r := range s {
		if (r < '0' || r > '9') && (i != 0 || r != '-') {
			return false
		}
	}

	return s != "" && s != "-"
}
