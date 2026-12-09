// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"testing"
	"time"
)

// The panel's certificate lives on the System page's Panel tab, a site's
// certificate on the site.
func TestCertEventFragments(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	w := &Watcher{Now: func() time.Time { return now }}

	for _, tc := range []struct {
		cert Cert
		want string
	}{
		{Cert{Name: "panel.example.com", NotAfter: now.Add(2 * 24 * time.Hour)}, "system?tab=panel"},
		{Cert{Site: "shop", Name: "shop.example.com", NotAfter: now.Add(2 * 24 * time.Hour)}, "sites/shop"},
		{Cert{Name: "panel.example.com", NotAfter: now.Add(20 * 24 * time.Hour), Error: "rate limited", FailedAt: now.Add(-time.Hour)}, "system?tab=panel"},
	} {
		evs := w.certEvents(tc.cert)
		if len(evs) == 0 {
			t.Fatalf("%+v: no event", tc.cert)
		}

		for _, ev := range evs {
			if ev.Fragment != tc.want {
				t.Errorf("%+v: fragment %q, want %q", tc.cert, ev.Fragment, tc.want)
			}
		}
	}
}
