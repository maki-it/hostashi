// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/maki-it/hostashi/internal/php"
)

func TestPlanSkips(t *testing.T) {
	items := Plan([]Site{{Name: "app", Home: "/home/app", Skips: []string{"/home/app/.deploy/repo", "/home/app/.deploy/releases/3"}}}, nil)

	want := []string{"/home/app/" + php.SessionDirName, "/home/app/.deploy/repo", "/home/app/.deploy/releases/3"}
	if len(items) != 1 || !reflect.DeepEqual(items[0].Excludes, want) {
		t.Fatalf("excludes %v", items[0].Excludes)
	}
}

func TestDeploySkips(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	app := filepath.Join(base, "app")
	plain := filepath.Join(base, "plain")

	for _, d := range []string{state + "/deploy", app + "/.deploy/repo", app + "/.deploy/releases/7", app + "/.deploy/releases/8", plain} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Symlink(".deploy/releases/8", app+"/htdocs"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(state+"/deploy/dirs.json", []byte(`{"app":"htdocs"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	uid := uint32(os.Getuid())
	sites := []Site{{Name: "app", Home: app}, {Name: "plain", Home: plain}, {Name: "gone", Home: base + "/gone"}}

	err := DeploySkips(sites, state, uid)
	if err == nil {
		t.Fatal("missing home not reported")
	}

	if want := []string{app + "/.deploy/repo", app + "/.deploy/releases/7"}; !reflect.DeepEqual(sites[0].Skips, want) {
		t.Fatalf("app %v", sites[0].Skips)
	}

	if sites[1].Skips != nil || sites[2].Skips != nil {
		t.Fatalf("plain %v gone %v", sites[1].Skips, sites[2].Skips)
	}

	// An unreadable list still leaves the cache out and says so.
	if err := os.Chmod(state+"/deploy/dirs.json", 0o644); err != nil {
		t.Fatal(err)
	}

	sites = []Site{{Name: "app", Home: app}}
	if err := DeploySkips(sites, state, uid); err == nil {
		t.Fatal("loose list not reported")
	}

	if want := []string{app + "/.deploy/repo"}; !reflect.DeepEqual(sites[0].Skips, want) {
		t.Fatalf("app without list %v", sites[0].Skips)
	}
}
