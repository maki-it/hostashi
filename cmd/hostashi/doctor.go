// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/doctor"
)

// Exit code of hostashi doctor when at least one check failed. Warnings
// alone keep 0, so a monitoring check can tell "broken" from "not ideal".
const exitDoctorFailed = 3

// doctorFormat is how hostashi doctor prints the checks.
type doctorFormat int

const (
	doctorText    doctorFormat = iota // for a person
	doctorJSON                        // for a script
	doctorCheckMK                     // a Checkmk local check (ADR-0083)
)

// doctorCmd runs the checks through the agent, adds the panel's own checks
// from the file at panel (none if empty) and prints them. The site disk
// warnings set in the panel (ADR-0098) come from the same file.
func doctorCmd(ctx context.Context, c *agentrpc.Client, panel string, format doctorFormat, stdout, stderr io.Writer) int {
	var req agentapi.DoctorRequest
	if panel != "" {
		req.SiteDisk = doctor.PanelSiteDisk(panel)
	}

	r, err := agentapi.Doctor.Call(ctx, c, req)
	if err != nil {
		if format == doctorCheckMK {
			// Checkmk reads only stdout: say it there, as a critical
			// service, and let the agent plugin succeed.
			printCheckMKDown(stdout, err)

			return 0
		}

		fmt.Fprintf(stderr, "hostashi doctor: the agent does not answer: %v\n", err)

		return 1
	}

	if panel != "" {
		r.Checks = withPanelChecks(r.Checks, doctor.ReadPanelReport(panel, time.Now()))
	}

	if format == doctorCheckMK {
		// The states are in the output; a nonzero exit would only make
		// the Checkmk agent log the plugin as broken.
		printCheckMK(stdout, r)

		return 0
	}

	if format == doctorJSON {
		e := json.NewEncoder(stdout)
		e.SetIndent("", "  ")

		if err := e.Encode(r); err != nil {
			return 1
		}
	} else {
		printDoctor(stdout, r)
	}

	if r.Worst() == agentapi.DoctorFail {
		return exitDoctorFailed
	}

	return 0
}

func printDoctor(w io.Writer, r agentapi.DoctorReport) {
	label := map[string]string{agentapi.DoctorOK: "ok  ", agentapi.DoctorWarn: "WARN", agentapi.DoctorFail: "FAIL"}
	site, first := "", true
	counts := map[string]int{}

	for _, c := range r.Checks {
		counts[c.Status]++

		if first || c.Site != site {
			site, first = c.Site, false

			if site == "" {
				fmt.Fprintln(w, "system")
			} else {
				fmt.Fprintf(w, "\nsite %s\n", site)
			}
		}

		fmt.Fprintf(w, "  %s  %-16s %s\n", label[c.Status], c.ID, c.Summary)

		if c.Hint != "" {
			fmt.Fprintf(w, "        %-16s %s\n", "", c.Hint)
		}
	}

	fmt.Fprintf(w, "\n%d ok, %d warnings, %d failed\n", counts[agentapi.DoctorOK], counts[agentapi.DoctorWarn], counts[agentapi.DoctorFail])
}

// withPanelChecks adds the panel's checks to the agent's: the server's
// first, then each site's together, in the order the sites first appear.
func withPanelChecks(agent, panel []agentapi.DoctorCheck) []agentapi.DoctorCheck {
	out := append(slices.Clip(agent), panel...)
	rank := map[string]int{"": -1}

	for _, c := range out {
		if _, ok := rank[c.Site]; !ok {
			rank[c.Site] = len(rank)
		}
	}

	slices.SortStableFunc(out, func(a, b agentapi.DoctorCheck) int { return rank[a.Site] - rank[b.Site] })

	return out
}

// doctorPanelFile is where the panel leaves its own checks.
const doctorPanelFile = doctor.PanelReportFile
