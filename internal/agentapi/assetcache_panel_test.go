// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestAssetCacheDefaultsMatchPanel keeps the panel's copy of the default
// file types in the same order as DefaultAssetCacheExts. The server reports
// this list for a site without its own; a different order in the panel makes
// "Use the defaults" reorder the list and mark the form as changed.
func TestAssetCacheDefaultsMatchPanel(t *testing.T) {
	src, err := os.ReadFile("../../web/src/sites.ts")
	if err != nil {
		t.Fatal(err)
	}

	m := regexp.MustCompile(`(?s)export const assetCacheDefaults = \{.*?seconds: (\d+) \* (\d+) \* (\d+),\s*exts: \[([^\]]*)\]`).FindSubmatch(src)
	if m == nil {
		t.Fatal("assetCacheDefaults not found in web/src/sites.ts")
	}

	secs := 1

	for _, f := range m[1:4] {
		n, _ := strconv.Atoi(string(f))
		secs *= n
	}

	if secs != DefaultAssetCacheSeconds {
		t.Errorf("panel default seconds %d, agent %d", secs, DefaultAssetCacheSeconds)
	}

	var exts []string
	for _, e := range strings.Split(string(m[4]), ",") {
		exts = append(exts, strings.Trim(strings.TrimSpace(e), `"`))
	}

	if got, want := strings.Join(exts, " "), strings.Join(DefaultAssetCacheExts, " "); got != want {
		t.Errorf("panel default file types\n got %s\nwant %s", got, want)
	}
}
