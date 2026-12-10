// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/doctor"
)

func TestDoctorCheckMK(t *testing.T) {
	r := agentapi.DoctorReport{Checks: []agentapi.DoctorCheck{
		{ID: "system.os", Status: agentapi.DoctorOK, Summary: "Debian GNU/Linux 13 (trixie) is supported"},
		{ID: "system.disk", Status: agentapi.DoctorOK, Summary: "/: 30 GiB free of 38 GiB (80 %)"},
		{ID: "system.disk", Status: agentapi.DoctorWarn, Summary: "/srv/vol1: 9 GiB free of 100 GiB (9 %)", Hint: "The disk is filling up."},
		{ID: "system.units", Status: agentapi.DoctorWarn, Summary: "failed systemd units: freshclam-once.service", Hint: "See why with systemctl status UNIT."},
		{ID: "system.backup", Status: agentapi.DoctorFail, Summary: "no backup has finished since 2026-11-29 01:12 UTC (35 hours ago)", Hint: "Check the timer.", Params: map[string]string{"hours": "35"}},
		{ID: "service.nginx", Status: "later", Summary: "a status this command does not know"},
		{ID: "site.tls", Site: "shop", Status: agentapi.DoctorWarn, Summary: "certificate valid until 2026-12-12 (12 days)", Hint: "Renewal did not work.", Params: map[string]string{"days": "12"}},
		{ID: "site.disk", Site: "shop", Status: agentapi.DoctorOK, Summary: "disk space: 1.0 GiB of 10.0 GiB (10 %)"},
		{ID: "site.disk", Site: "shop", Status: agentapi.DoctorFail, Summary: "files: 99 of 100 (99 %)", Hint: "Free\nspace | now \\ please"},
		{ID: "site.tls", Site: "blog", Status: agentapi.DoctorOK, Summary: "certificate valid until 2027-02-01 (62 days)", Params: map[string]string{"days": "x"}},
	}}

	var out, errOut bytes.Buffer
	if code := doctorCmd(context.Background(), agentrpc.NewClient(doctorAgent(t, r)), "", doctorCheckMK, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, want 0 although a check failed", code)
	}

	want := `0 "Hostashi system.os" - Debian GNU/Linux 13 (trixie) is supported
1 "Hostashi system.disk" - /: 30 GiB free of 38 GiB (80 %); /srv/vol1: 9 GiB free of 100 GiB (9 %)\nThe disk is filling up.
1 "Hostashi system.units" - failed systemd units: freshclam-once.service\nSee why with systemctl status UNIT.
2 "Hostashi system.backup" backup_age_hours=35 no backup has finished since 2026-11-29 01:12 UTC (35 hours ago)\nCheck the timer.
3 "Hostashi service.nginx" - a status this command does not know
1 "Hostashi site.tls shop" cert_days_left=12 certificate valid until 2026-12-12 (12 days)\nRenewal did not work.
2 "Hostashi site.disk shop" - disk space: 1.0 GiB of 10.0 GiB (10 %); files: 99 of 100 (99 %)\nFree space / now / please
0 "Hostashi site.tls blog" - certificate valid until 2027-02-01 (62 days)
`
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}

	if errOut.Len() != 0 {
		t.Errorf("stderr %q", errOut.String())
	}
}

func TestDoctorCheckMKAgentDown(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := doctorCmd(context.Background(), agentrpc.NewClient(filepath.Join(t.TempDir(), "none")), "", doctorCheckMK, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}

	got := out.String()
	if !strings.HasPrefix(got, `2 "Hostashi agent" - the agent does not answer: `) || strings.Count(got, "\n") != 1 {
		t.Errorf("got %q", got)
	}
}

func TestCheckMKRankCritOverUnknown(t *testing.T) {
	for _, order := range [][]string{{"later", agentapi.DoctorFail}, {agentapi.DoctorFail, "later"}} {
		var out bytes.Buffer

		printCheckMK(&out, agentapi.DoctorReport{Checks: []agentapi.DoctorCheck{
			{ID: "system.x", Status: order[0], Summary: "a"},
			{ID: "system.x", Status: order[1], Summary: "b"},
		}})

		if !strings.HasPrefix(out.String(), "2 ") {
			t.Errorf("%v: %q", order, out.String())
		}
	}
}

func TestCheckMKName(t *testing.T) {
	if got := checkMKName(`Hostashi site.tls "x"|y`); got != "Hostashi site.tls _x__y" {
		t.Errorf("got %q", got)
	}

	if got := checkMKText("a\r\nb\tc"); got != "a  b c" {
		t.Errorf("got %q", got)
	}

	printCheckMKDown(&bytes.Buffer{}, errors.New("x"))
}

// The panel's own checks, such as reverse DNS, become services too, and a
// site's go with the agent's checks of that site.
func TestDoctorCheckMKPanelChecks(t *testing.T) {
	r := agentapi.DoctorReport{Checks: []agentapi.DoctorCheck{
		{ID: "system.os", Status: agentapi.DoctorOK, Summary: "supported"},
		{ID: "site.tls", Site: "shop", Status: agentapi.DoctorOK, Summary: "certificate valid"},
		{ID: "site.tls", Site: "blog", Status: agentapi.DoctorOK, Summary: "certificate valid"},
	}}

	panel := filepath.Join(t.TempDir(), "doctor-panel.json")
	if err := doctor.WritePanelReport(panel, doctor.PanelReport{CheckedAt: time.Now(), Checks: []agentapi.DoctorCheck{
		{ID: "site.malware", Site: "blog", Status: agentapi.DoctorWarn, Summary: "1 open virus scan finding"},
		{ID: "service.mail.ptr", Status: agentapi.DoctorOK, Summary: "reverse DNS: 192.0.2.1 → host.example.com"},
	}}); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := doctorCmd(context.Background(), agentrpc.NewClient(doctorAgent(t, r)), panel, doctorCheckMK, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}

	want := `0 "Hostashi system.os" - supported
0 "Hostashi service.mail.ptr" - reverse DNS: 192.0.2.1 → host.example.com
0 "Hostashi site.tls shop" - certificate valid
0 "Hostashi site.tls blog" - certificate valid
1 "Hostashi site.malware blog" - 1 open virus scan finding
`
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}

	// Without the file, one warning says the panel's checks are missing.
	out.Reset()

	if code := doctorCmd(context.Background(), agentrpc.NewClient(doctorAgent(t, r)), panel+".none", doctorCheckMK, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}

	if !strings.Contains(out.String(), `1 "Hostashi panel.checks" - the panel has not written its checks yet`) {
		t.Errorf("got\n%s", out.String())
	}
}
