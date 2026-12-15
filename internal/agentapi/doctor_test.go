// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import "testing"

func TestSiteDiskWarningsValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    SiteDiskWarnings
		ok   bool
	}{
		{"defaults", DefaultSiteDiskWarnings(), true},
		{"off keeps its numbers", SiteDiskWarnings{Warning: 80, Critical: 95, Mail: 90}, true},
		{"equal", SiteDiskWarnings{Enabled: true, Warning: 90, Critical: 90, Mail: 90}, true},
		{"full range", SiteDiskWarnings{Enabled: true, Warning: 1, Critical: 100, Mail: 100}, true},
		{"zero", SiteDiskWarnings{Enabled: true, Warning: 0, Critical: 95, Mail: 90}, false},
		{"above 100", SiteDiskWarnings{Enabled: true, Warning: 80, Critical: 101, Mail: 90}, false},
		{"negative mail", SiteDiskWarnings{Enabled: true, Warning: 80, Critical: 95, Mail: -1}, false},
		{"warning above critical", SiteDiskWarnings{Enabled: true, Warning: 96, Critical: 95, Mail: 90}, false},
	} {
		if err := tc.w.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}

		if err := (DoctorRequest{SiteDisk: &tc.w}).Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: request %v", tc.name, err)
		}
	}

	if err := (DoctorRequest{}).Validate(); err != nil {
		t.Errorf("no thresholds: %v", err)
	}
}

func TestSiteDiskWarningsLevelAndMail(t *testing.T) {
	w := DefaultSiteDiskWarnings()

	for pct, want := range map[uint64]string{0: DoctorOK, 79: DoctorOK, 80: DoctorWarn, 94: DoctorWarn, 95: DoctorFail, 400: DoctorFail} {
		if got := w.Level(pct); got != want {
			t.Errorf("%d %%: %s, want %s", pct, got, want)
		}
	}

	if w.Mails(89) || !w.Mails(90) {
		t.Error("mail from 90 %")
	}

	w.Enabled = false
	if w.Level(100) != DoctorOK || w.Mails(100) {
		t.Error("off still warns")
	}
}
