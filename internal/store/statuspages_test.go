// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStatusPagesAndMaintenance(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)
	digest := strings.Repeat("a", 64)

	id, err := s.CreateStatusPage(ctx, "Our maintenance", "maintenance", digest, map[string][]byte{"index.html": []byte("<h1>x</h1>"), "css/a.css": {}}, now)
	if err != nil {
		t.Fatal(err)
	}

	p, err := s.StatusPageByID(ctx, id)
	if err != nil || p.Name != "Our maintenance" || p.Kind != "maintenance" || len(p.Files) != 2 || p.Files[0].Path != "css/a.css" || p.Files[1].Size != 10 || len(p.Sites) != 0 {
		t.Fatalf("%+v %v", p, err)
	}

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetSiteMaintenance(ctx, "blog", true, id, []string{"10.0.0.0/8", "2001:db8::1"}, now); err != nil {
		t.Fatal(err)
	}

	site, err := s.SiteByName(ctx, "blog")
	if err != nil || !site.Maintenance || site.MaintenancePage != id || !slices.Equal(site.MaintenanceAllow, []string{"10.0.0.0/8", "2001:db8::1"}) {
		t.Fatalf("%+v %v", site, err)
	}

	if err := s.SetSiteMaintenance(ctx, "blog", false, id+100, nil, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown page: %v", err)
	}

	if err := s.SetSiteMaintenance(ctx, "nosuch", true, 0, nil, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	// Off, but the page is still named.
	if err := s.SetSiteMaintenance(ctx, "blog", false, id, nil, now); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteStatusPage(ctx, id); !errors.Is(err, ErrPageInUse) {
		t.Fatalf("delete in use: %v", err)
	}

	if p, _ := s.StatusPageByID(ctx, id); !slices.Equal(p.Sites, []string{"blog"}) {
		t.Fatalf("sites %v", p.Sites)
	}

	newDigest := strings.Repeat("b", 64)
	if err := s.UpdateStatusPage(ctx, id, "", "", newDigest, map[string][]byte{"index.html": []byte("new")}, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if b, err := s.StatusPageFile(ctx, id, newDigest, "index.html"); err != nil || string(b) != "new" {
		t.Fatalf("file: %q %v", b, err)
	}

	for _, try := range [][2]string{{digest, "index.html"}, {newDigest, "css/a.css"}} {
		if _, err := s.StatusPageFile(ctx, id, try[0], try[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v: %v", try, err)
		}
	}

	files, err := s.StatusPageFiles(ctx, id)
	if err != nil || len(files) != 1 || string(files["index.html"]) != "new" {
		t.Fatalf("%v %v", files, err)
	}

	if err := s.UpdateStatusPage(ctx, id, "Renamed", "", "", nil, now); err != nil {
		t.Fatal(err)
	}

	// The kind changes only while nothing names the page; the same kind is
	// no change.
	if err := s.UpdateStatusPage(ctx, id, "", "parking", "", nil, now); !errors.Is(err, ErrPageInUse) {
		t.Fatalf("kind of a page in use: %v", err)
	}

	if err := s.UpdateStatusPage(ctx, id, "", "maintenance", "", nil, now); err != nil {
		t.Fatalf("same kind: %v", err)
	}

	if err := s.UpdateStatusPage(ctx, id+100, "x", "", "", nil, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown page: %v", err)
	}

	if p, _ := s.StatusPageByID(ctx, id); p.Name != "Renamed" || p.Digest != newDigest || len(p.Files) != 1 {
		t.Fatalf("%+v", p)
	}

	if err := s.SetSiteMaintenance(ctx, "blog", false, 0, nil, now); err != nil {
		t.Fatal(err)
	}

	if err := s.UpdateStatusPage(ctx, id, "", "parking", "", nil, now); err != nil {
		t.Fatal(err)
	}

	if p, _ := s.StatusPageByID(ctx, id); p.Kind != "parking" || p.Name != "Renamed" {
		t.Fatalf("%+v", p)
	}

	if err := s.DeleteStatusPage(ctx, id); err != nil {
		t.Fatal(err)
	}

	if files, _ := s.StatusPageFiles(ctx, id); len(files) != 0 {
		t.Fatal("files left behind")
	}

	if err := s.DeleteStatusPage(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestDefaultStatusPage(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)
	files := map[string][]byte{"index.html": []byte("<h1>x</h1>")}

	m, err := s.CreateStatusPage(ctx, "M", "maintenance", strings.Repeat("a", 64), files, now)
	if err != nil {
		t.Fatal(err)
	}

	p, err := s.CreateStatusPage(ctx, "P", "parking", strings.Repeat("b", 64), files, now)
	if err != nil {
		t.Fatal(err)
	}

	if id, err := s.DefaultStatusPage(ctx, "maintenance"); err != nil || id != 0 {
		t.Fatalf("no default: %d %v", id, err)
	}

	if err := s.SetDefaultStatusPage(ctx, "maintenance", p); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong kind: %v", err)
	}

	if err := s.SetDefaultStatusPage(ctx, "maintenance", m+100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown page: %v", err)
	}

	if err := s.SetDefaultStatusPage(ctx, "maintenance", m); err != nil {
		t.Fatal(err)
	}

	if err := s.SetDefaultStatusPage(ctx, "parking", p); err != nil {
		t.Fatal(err)
	}

	if id, _ := s.DefaultStatusPage(ctx, "maintenance"); id != m {
		t.Fatalf("maintenance default %d", id)
	}

	if id, _ := s.DefaultStatusPage(ctx, "parking"); id != p {
		t.Fatalf("parking default %d", id)
	}

	// A new kind drops the page as default; the other kind keeps its own.
	if err := s.UpdateStatusPage(ctx, m, "", "parking", "", nil, now); err != nil {
		t.Fatal(err)
	}

	if id, _ := s.DefaultStatusPage(ctx, "maintenance"); id != 0 {
		t.Fatalf("after kind change %d", id)
	}

	if id, _ := s.DefaultStatusPage(ctx, "parking"); id != p {
		t.Fatalf("other kind lost its default: %d", id)
	}

	// Deleting the default page falls back to the built-in page.
	if err := s.DeleteStatusPage(ctx, p); err != nil {
		t.Fatal(err)
	}

	if id, _ := s.DefaultStatusPage(ctx, "parking"); id != 0 {
		t.Fatalf("after delete %d", id)
	}

	if _, ok, _ := s.Setting(ctx, defaultPageKey("parking")); ok {
		t.Fatal("setting of a deleted page left behind")
	}

	// Back to the built-in page.
	if err := s.SetDefaultStatusPage(ctx, "parking", m); err != nil {
		t.Fatal(err)
	}

	if err := s.SetDefaultStatusPage(ctx, "parking", 0); err != nil {
		t.Fatal(err)
	}

	if id, _ := s.DefaultStatusPage(ctx, "parking"); id != 0 {
		t.Fatalf("reset %d", id)
	}
}
