// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestSiteDiskWarningsAPI(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	get := func() siteDiskJSON {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/settings/site-disk-warnings", cookie: c})
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}

		var out siteDiskJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}

		return out
	}

	def := agentapi.DefaultSiteDiskWarnings()
	if got := get(); got.Enabled != true || got.Warning != 80 || got.Critical != 95 || got.Mail != 90 || got.Defaults != def {
		t.Fatalf("defaults: %+v", got)
	}

	for _, body := range []string{
		`{"enabled":true,"warning":80,"critical":95}`,           // mail missing
		`{"enabled":true,"warning":96,"critical":95,"mail":90}`, // warning above critical
		`{"enabled":true,"warning":0,"critical":95,"mail":90}`,
		`{"enabled":true,"warning":80,"critical":101,"mail":90}`,
		`{"enabled":"yes","warning":80,"critical":95,"mail":90}`,
	} {
		rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/settings/site-disk-warnings", body: body, cookie: c})
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	if got := get(); got.Warning != 80 || !got.Enabled {
		t.Fatalf("changed by a bad request: %+v", got)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/settings/site-disk-warnings", body: `{"enabled":false,"warning":70,"critical":90,"mail":85}`, cookie: c})
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}

	if got := get(); got.Enabled || got.Warning != 70 || got.Critical != 90 || got.Mail != 85 {
		t.Fatalf("stored: %+v", got)
	}

	if w, err := e.st.SiteDiskWarnings(t.Context()); err != nil || w != (agentapi.SiteDiskWarnings{Warning: 70, Critical: 90, Mail: 85}) {
		t.Fatalf("store: %+v %v", w, err)
	}

	d := e.lastAuditDiff(t, c, "settings.site_disk_warnings")
	if s := func(p *string) string {
		if p == nil {
			return "<nil>"
		}

		return *p
	}; s(d["enabled"].New) != "false" || s(d["warning"].Old) != "80" || s(d["warning"].New) != "70" {
		t.Errorf("audit diff: %+v", d)
	}

	// Not for other roles.
	mc, _ := matrixLogin(t, e, c, "mona", "manager")
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/settings/site-disk-warnings", body: `{"enabled":true,"warning":80,"critical":95,"mail":90}`, cookie: mc}); rec.Code != http.StatusForbidden {
		t.Errorf("manager put: %d", rec.Code)
	}
}
