// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/store"
)

type fakeSource struct {
	schema  int
	sites   []store.Site
	copyErr error
	copied  []string
}

func (f *fakeSource) SchemaVersion(context.Context) (int, error) { return f.schema, nil }

func (f *fakeSource) Sites(context.Context) ([]store.Site, error) { return f.sites, nil }

func (f *fakeSource) CopyTo(_ context.Context, path string) error {
	if f.copyErr != nil {
		return f.copyErr
	}

	f.copied = append(f.copied, path)

	return os.WriteFile(path, []byte("snapshot"), 0o600)
}

func exportDir(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "export")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	return dir
}

var now = time.Date(2026, 12, 6, 10, 0, 0, 0, time.FixedZone("CET", 3600))

func TestPrepareWritesSnapshotAndManifest(t *testing.T) {
	dir := exportDir(t)
	src := &fakeSource{schema: 86, sites: []store.Site{
		{Name: "shop", Type: "php", PHP: "8.4", Pool: "default", Account: true},
		{Name: "blog", Type: "php", PHP: "8.3", Pool: "vol1", Account: true},
		{Name: "docs", Type: "redirect", Pool: "default"},
		{Name: "api", Type: "php", PHP: "8.4", Pool: "vol1", Account: true},
	}}

	m, err := Prepare(context.Background(), src, dir, "1.24.0", testPools, now)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{filepath.Join(dir, SnapshotFile)}; !reflect.DeepEqual(src.copied, want) {
		t.Fatalf("copied %v, want %v", src.copied, want)
	}

	if m.Format != Format || m.Version != "1.24.0" || m.Schema != 86 || !m.CreatedAt.Equal(now) || m.CreatedAt.Location() != time.UTC {
		t.Fatalf("manifest header %+v", m)
	}

	if want := []string{"default", "vol1"}; !reflect.DeepEqual(m.Pools, want) {
		t.Fatalf("pools %v, want %v", m.Pools, want)
	}

	if want := []string{"8.3", "8.4"}; !reflect.DeepEqual(m.PHP, want) {
		t.Fatalf("php %v, want %v", m.PHP, want)
	}

	if len(m.Sites) != 4 || m.Sites[2] != (Site{Name: "docs", Type: "redirect", Pool: "default"}) ||
		m.Sites[1].Home != "/srv/vol1/blog" || m.Sites[0].Home != "/home/shop" {
		t.Fatalf("sites %+v", m.Sites)
	}

	fi, err := os.Lstat(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	if fi.Mode() != 0o600 {
		t.Fatalf("manifest mode %v", fi.Mode())
	}

	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, m) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, m)
	}
}

func TestPrepareNoSites(t *testing.T) {
	m, err := Prepare(context.Background(), &fakeSource{schema: 1}, exportDir(t), "1.0.0", testPools, now)
	if err != nil {
		t.Fatal(err)
	}

	if m.Sites == nil || m.Pools == nil || m.PHP == nil {
		t.Fatalf("empty lists must not be null: %+v", m)
	}
}

func TestPrepareRefusesUnsafeDir(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()

	loose := filepath.Join(base, "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatal(err)
	}

	target := exportDir(t)
	link := filepath.Join(base, "link")

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	for name, dir := range map[string]string{
		"loose mode": loose,
		"symlink":    link,
		"relative":   "export",
		"unclean":    target + "/../export",
		"missing":    filepath.Join(base, "missing"),
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeSource{}
			if _, err := Prepare(ctx, src, dir, "1.0.0", testPools, now); err == nil {
				t.Fatal("no error")
			}

			if len(src.copied) != 0 {
				t.Fatal("snapshot written into an unsafe directory")
			}
		})
	}
}

func TestPrepareSnapshotFailureWritesNoManifest(t *testing.T) {
	dir := exportDir(t)
	boom := errors.New("disk full")

	if _, err := Prepare(context.Background(), &fakeSource{copyErr: boom}, dir, "1.0.0", testPools, now); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}

	if _, err := os.Lstat(filepath.Join(dir, ManifestFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest written after a failed snapshot: %v", err)
	}
}

func TestPrepareRefusesEmptyVersion(t *testing.T) {
	if _, err := Prepare(context.Background(), &fakeSource{}, exportDir(t), "", testPools, now); err == nil {
		t.Fatal("no error")
	}
}

func TestPrepareWithRealStore(t *testing.T) {
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = st.Close() }()

	dir := exportDir(t)

	m, err := Prepare(ctx, st, dir, "1.0.0", testPools, now)
	if err != nil {
		t.Fatal(err)
	}

	schema, err := st.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if m.Schema != schema || len(m.Sites) != 0 {
		t.Fatalf("manifest %+v, schema %d", m, schema)
	}

	snap, err := store.Open(ctx, filepath.Join(dir, SnapshotFile))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = snap.Close() }()

	got, err := snap.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if got != schema {
		t.Fatalf("snapshot schema %d, want %d", got, schema)
	}
}

// testPools are the storage pools of the old server in the tests.
var testPools = map[string]string{"default": "/home", "vol1": "/srv/vol1"}

func TestPrepareRefusesUnknownPool(t *testing.T) {
	src := &fakeSource{sites: []store.Site{{Name: "shop", Type: "php", Pool: "gone", Account: true}}}

	if _, err := Prepare(context.Background(), src, exportDir(t), "1.0.0", testPools, now); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseManifestRefuses(t *testing.T) {
	head := `{"format":1,"version":"1.0.0","schema":1,"createdAt":"2026-12-06T09:00:00Z","pools":[],"php":[],"sites":`

	for name, raw := range map[string]string{
		"bad site name":    head + `[{"name":"../x","type":"php","pool":"default"}]}`,
		"home of another":  head + `[{"name":"shop","type":"php","pool":"default","home":"/home/blog"}]}`,
		"relative home":    head + `[{"name":"shop","type":"php","pool":"default","home":"home/shop"}]}`,
		"home with dots":   head + `[{"name":"shop","type":"php","pool":"default","home":"/home/../etc/shop"}]}`,
		"home with spaces": head + `[{"name":"shop","type":"php","pool":"default","home":"/my home/shop"}]}`,
		"other format":     `{"format":2,"version":"1.0.0","schema":1,"createdAt":"2026-12-06T09:00:00Z","sites":[],"pools":[],"php":[]}`,
		"unknown field":    `{"format":1,"version":"1.0.0","schema":1,"createdAt":"2026-12-06T09:00:00Z","sites":[],"pools":[],"php":[],"secret":"x"}`,
		"not json":         `format=1`,
		"too large":        `{"format":1,"version":"` + strings.Repeat("x", MaxManifestSize) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(raw)); err == nil {
				t.Fatal("no error")
			}
		})
	}
}
