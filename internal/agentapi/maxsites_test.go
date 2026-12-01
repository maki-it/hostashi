// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// TestWebApplyMaxSitesFitsFrame: web.apply with MaxSites typical sites fits
// one agent frame with room to spare. With the old 64 KiB frame a run
// stopped at about 200 simple sites (docs/performance-baseline.md).
func TestWebApplyMaxSitesFitsFrame(t *testing.T) {
	req := WebApplyRequest{Sites: make([]WebSite, 0, MaxSites)}

	for i := range MaxSites {
		d := fmt.Sprintf("customer-site-%04d.example-agency.com", i)
		req.Sites = append(req.Sites, WebSite{
			User:        fmt.Sprintf("site%04d", i),
			Domains:     []string{d, "www." + d, "shop." + d},
			PHP:         "8.4",
			PHPWorkers:  10,
			TLS:         true,
			HSTS:        true,
			WWWRedirect: WWWRedirectToWWW,
			Headers: &WebHeaders{
				NoSniff: true, FrameOptions: "SAMEORIGIN", ReferrerPolicy: "strict-origin-when-cross-origin",
				PermissionsPolicy: "camera=(), microphone=(), geolocation=()",
			},
			Hardening: &WebHardening{ConfigFiles: true, NoPHPDirs: []string{"wp-content/uploads"}},
		})
	}

	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	// The request travels inside the envelope {"op":…,"params":…}; keep
	// half the frame free for snippets and longer domain lists.
	if len(b) > agentrpc.MaxFrame/2 {
		t.Errorf("web.apply with %d sites is %d bytes, more than half of the %d byte frame", MaxSites, len(b), agentrpc.MaxFrame)
	}
}
