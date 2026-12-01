// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"testing"

	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// onDemandOf returns what the last web state sent for each site.
func onDemandOf(ag *fakeAgent) map[string]bool {
	ag.mu.Lock()
	defer ag.mu.Unlock()

	out := map[string]bool{}
	for _, s := range ag.web.Sites {
		out[s.User] = s.PHPOnDemand
	}

	return out
}

func TestPHPOnDemand(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	for _, n := range []string{"blog", "shop"} {
		if _, err := s.Create(ctx, 1, CreateRequest{Name: n, PHP: "8.4", Domains: []string{n + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "docs", Domains: []string{"docs.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// Off by default.
	if on, err := s.PHPOnDemand(ctx); err != nil || on {
		t.Fatalf("default %v %v", on, err)
	}

	if got := onDemandOf(ag); got["blog"] || got["shop"] {
		t.Fatalf("sent %v", got)
	}

	// Server off: only a site set to on demand starts on demand.
	if site, err := s.SetPHPMode(ctx, 1, "blog", store.PHPModeOnDemand); err != nil || site.PHPMode != store.PHPModeOnDemand {
		t.Fatalf("on demand %+v %v", site.PHPMode, err)
	}

	if got := onDemandOf(ag); !got["blog"] || got["shop"] {
		t.Fatalf("sent %v", got)
	}

	// Server on: the shop keeps its master; a static site has none.
	if _, err := s.SetPHPMode(ctx, 1, "shop", store.PHPModeAlways); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetPHPOnDemand(ctx, 1, true); err != nil {
		t.Fatal(err)
	}

	if got := onDemandOf(ag); !got["blog"] || got["shop"] || got["docs"] {
		t.Fatalf("sent %v", got)
	}

	// The agent refuses: nothing changes.
	ag.webErr = &agentrpc.Error{Code: agentrpc.CodeInternal, Message: "php down"}

	if _, err := s.SetPHPOnDemand(ctx, 1, false); err == nil {
		t.Fatal("no error")
	}

	if on, _ := s.PHPOnDemand(ctx); !on {
		t.Fatal("failed change was stored")
	}

	if _, err := s.SetPHPMode(ctx, 1, "blog", store.PHPModeAlways); err == nil {
		t.Fatal("no error")
	}

	if site, _ := s.Get(ctx, "blog"); site.PHPMode != store.PHPModeOnDemand {
		t.Fatal("failed mode was stored")
	}

	ag.webErr = nil

	// Back to the server's setting.
	if _, err := s.SetPHPMode(ctx, 1, "shop", store.PHPModeServer); err != nil {
		t.Fatal(err)
	}

	if got := onDemandOf(ag); !got["blog"] || !got["shop"] {
		t.Fatalf("sent %v", got)
	}

	for _, tc := range []struct {
		name, mode string
		want       error
	}{
		{"nope", store.PHPModeAlways, ErrNotFound},
		{"blog", "sometimes", ErrInvalid},
		{"docs", store.PHPModeOnDemand, ErrSiteType},
	} {
		if _, err := s.SetPHPMode(ctx, 1, tc.name, tc.mode); !errors.Is(err, tc.want) {
			t.Errorf("%s %s: %v", tc.name, tc.mode, err)
		}
	}

	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('settings.php_on_demand', ?)`, "site.php_mode", &n); err != nil || n != 4 {
		t.Fatalf("audit entries %d %v", n, err)
	}
}
