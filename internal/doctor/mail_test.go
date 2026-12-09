// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestMailChecks(t *testing.T) {
	if _, ok := Mail(agentapi.MailEngineStatus{State: agentapi.ScanEngineOff}, nil); ok {
		t.Fatal("off is checked")
	}

	for _, c := range []struct {
		st   agentapi.MailEngineStatus
		want string
	}{
		{agentapi.MailEngineStatus{State: "on", Firewall: true, Running: true, Version: "3.10"}, agentapi.DoctorOK},
		{agentapi.MailEngineStatus{State: "on", Firewall: false, Running: true}, agentapi.DoctorFail},
		{agentapi.MailEngineStatus{State: "on", Firewall: true}, agentapi.DoctorFail},
		{agentapi.MailEngineStatus{State: "failed", Error: "E: x"}, agentapi.DoctorFail},
		{agentapi.MailEngineStatus{State: "installing"}, agentapi.DoctorWarn},
	} {
		got, ok := Mail(c.st, nil)
		if !ok || got.Status != c.want {
			t.Errorf("%+v: %+v", c.st, got)
		}
	}

	if c := MailQueue(MailQueueWarn, nil); c.Status != agentapi.DoctorWarn {
		t.Fatalf("queue: %+v", c)
	}

	a := netip.MustParseAddr("203.0.113.5")
	if c := MailPTR([]PTR{{Addr: a, Names: []string{"web.example"}, Confirmed: []string{"web.example"}}}); c.Status != agentapi.DoctorOK || !strings.Contains(c.Summary, "web.example") {
		t.Fatalf("ptr ok: %+v", c)
	}

	if c := MailPTR([]PTR{{Addr: a, Err: errors.New("NXDOMAIN")}}); c.Status != agentapi.DoctorWarn {
		t.Fatalf("ptr missing: %+v", c)
	}
}
