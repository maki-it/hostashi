// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestSiteDiskWarnings(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()

	if w, err := s.SiteDiskWarnings(ctx); err != nil || w != agentapi.DefaultSiteDiskWarnings() {
		t.Fatalf("unset: %+v %v", w, err)
	}

	off := agentapi.SiteDiskWarnings{Enabled: false, Warning: 60, Critical: 70, Mail: 65}
	if err := s.SetSiteDiskWarnings(ctx, off); err != nil {
		t.Fatal(err)
	}

	if w, err := s.SiteDiskWarnings(ctx); err != nil || w != off {
		t.Fatalf("stored: %+v %v", w, err)
	}

	if err := s.SetSiteDiskWarnings(ctx, agentapi.SiteDiskWarnings{Enabled: true, Warning: 90, Critical: 80, Mail: 90}); err == nil {
		t.Fatal("warning above critical stored")
	}

	// A row that no longer validates gives the defaults.
	if err := s.SetSetting(ctx, SiteDiskWarningsKey, `{"enabled":true,"warning":0}`); err != nil {
		t.Fatal(err)
	}

	if w, err := s.SiteDiskWarnings(ctx); err != nil || w != agentapi.DefaultSiteDiskWarnings() {
		t.Fatalf("bad row: %+v %v", w, err)
	}
}
