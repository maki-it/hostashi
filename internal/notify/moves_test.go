// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/store"
)

func TestMoveFailed(t *testing.T) {
	m := store.SiteMove{FromPool: "default", ToPool: "vol2", Phase: store.MoveFailed, Error: "first pass: not enough free space\nmore", StartedAt: time.Unix(1700000000, 0)}

	ev := MoveFailed("shop", m)
	if ev.Category != Disk || ev.Site != "" || ev.Key != "move-failed:shop:1700000000:failed" || ev.Fragment != "sites/shop" ||
		ev.Mail.Template != "move-failed" || ev.Mail.Subject != "Moving shop to vol2 failed" {
		t.Fatalf("event %+v", ev)
	}

	if !slices.Contains(ev.Mail.Lines, "Error: first pass: not enough free space") || !strings.Contains(strings.Join(ev.Mail.Lines, " "), "runs from its home on default") {
		t.Errorf("lines %q", ev.Mail.Lines)
	}

	// A revert is its own email: the site waits in maintenance.
	m.Phase, m.Error = store.MoveReverting, ""
	ev = MoveFailed("shop", m)

	if ev.Key != "move-failed:shop:1700000000:reverting" || !strings.Contains(strings.Join(ev.Mail.German.Lines, " "), "Wartungsmodus") {
		t.Fatalf("revert %+v", ev)
	}

	for _, l := range ev.Mail.Lines {
		if strings.HasPrefix(l, "Error:") {
			t.Errorf("line %q", l)
		}
	}
}
