// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/deployunit"
)

func TestDeployFits(t *testing.T) {
	live := deployunit.Usage{Bytes: 300 << 20, Entries: 5000}

	for _, tc := range []struct {
		name string
		sp   backup.Space
		ok   bool
		why  string
	}{
		{"room left", backup.Space{Limited: true, BytesLimit: 1 << 30, FreeBytes: 500 << 20, InodesLimit: 100000, FreeInodes: 50000}, true, ""},
		{"exactly enough", backup.Space{Limited: true, BytesLimit: 1 << 30, FreeBytes: 300 << 20}, true, ""},
		{"too few bytes", backup.Space{Limited: true, BytesLimit: 1 << 30, FreeBytes: 100 << 20}, false, "takes 300 MiB, the site has 100 MiB left"},
		{"too few files", backup.Space{Limited: true, InodesLimit: 10000, FreeInodes: 4000}, false, "has 5000, the site has 4000 left"},
		// FreeBytes is 0 when bytes are unlimited: only the file limit counts.
		{"bytes unlimited", backup.Space{Limited: true, InodesLimit: 10000, FreeInodes: 9000}, true, ""},
		{"files unlimited", backup.Space{Limited: true, BytesLimit: 1 << 30, FreeBytes: 400 << 20}, true, ""},
	} {
		ok, why := deployFits(tc.sp, live)
		if ok != tc.ok || !strings.Contains(why, tc.why) {
			t.Errorf("%s: %v %q", tc.name, ok, why)
		}
	}

	if got := mib(1); got != "1 MiB" {
		t.Errorf("mib rounds up: %s", got)
	}
}
