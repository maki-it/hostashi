// SPDX-License-Identifier: AGPL-3.0-or-later

package updates

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const status = `Package: nginx
Status: install ok installed
Version: 1.26.3-3

Package: hostashi
Status: install ok installed
Priority: optional
Architecture: amd64
Version: 0.1.0
Description: Hostashi
 a hosting panel
`

const packagesList = "get.hostashi.com_apt_dists_stable_main_binary-amd64_Packages"

const sources = `# Hostashi (ADR-0050). Signed by X.
Types: deb
URIs: https://get.hostashi.com/apt
Suites: stable
Components: main
Signed-By: /usr/share/keyrings/hostashi-archive-keyring.asc
`

const packages = `Package: hostashi
Version: 0.1.0
Architecture: amd64

Package: hostashi
Version: 0.10.0
Architecture: amd64

Package: hostashi
Version: 0.9.1
Architecture: amd64
`

func write(t *testing.T, path, s string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) Paths {
	t.Helper()

	d := t.TempDir()
	p := Paths{
		DpkgStatus: filepath.Join(d, "status"),
		Sources:    filepath.Join(d, "hostashi.sources"),
		Lists:      filepath.Join(d, "lists"),
		Unattended: filepath.Join(d, "52hostashi-unattended-upgrades"),
	}
	write(t, p.DpkgStatus, status)
	write(t, p.Sources, sources)
	write(t, filepath.Join(p.Lists, packagesList), packages)
	write(t, p.Unattended, "Unattended-Upgrade::Origins-Pattern {\n\t\"origin=Debian,codename=${distro_codename}-security,label=Debian-Security\";\n};\n")

	return p
}

func TestRead(t *testing.T) {
	p := setup(t)

	st, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}

	when := changed(t, filepath.Join(p.Lists, packagesList))

	want := Status{Installed: "0.1.0", Available: "0.10.0", Update: true, Repository: "https://get.hostashi.com/apt", ListedAt: when}
	if st != want {
		t.Fatalf("Read = %+v, want %+v", st, want)
	}

	// The suite runtimes (ADR-0077) is not --auto-update.
	write(t, p.Unattended, "\t\"origin=Hostashi,codename=runtimes\";\n")

	if st, err := Read(p); err != nil || st.Auto {
		t.Fatalf("runtimes only: %+v %v", st, err)
	}

	write(t, p.Unattended, "\t\"origin=Hostashi,codename=runtimes\";\n\t\"origin=Hostashi,codename=stable\";\n")
	write(t, p.DpkgStatus, status[:len(status)-len("Version: 0.1.0\nDescription: Hostashi\n a hosting panel\n")]+"Version: 0.10.0\n")

	st, err = Read(p)
	if err != nil {
		t.Fatal(err)
	}

	if st.Update || !st.Auto || st.Installed != "0.10.0" {
		t.Fatalf("newest installed: %+v", st)
	}
}

// apt gives its lists the server's Last-Modified as modification time, so
// weeks without a release must not look like weeks without an update.
func TestReadListedAt(t *testing.T) {
	p := setup(t)
	list := filepath.Join(p.Lists, packagesList)
	inRelease := filepath.Join(p.Lists, "get.hostashi.com_apt_dists_stable_InRelease")
	released := time.Now().Add(-30 * 24 * time.Hour)

	listedAt := func() time.Time {
		t.Helper()

		st, err := Read(p)
		if err != nil {
			t.Fatal(err)
		}

		return st.ListedAt
	}

	if err := os.Chtimes(list, released, released); err != nil {
		t.Fatal(err)
	}

	fetched := changed(t, list)
	if got := listedAt(); !got.Equal(fetched) || time.Since(got) > time.Hour {
		t.Fatalf("list only: %v, want %v", got, fetched)
	}

	// A later update without news touches InRelease only.
	time.Sleep(20 * time.Millisecond)
	write(t, inRelease, "Origin: Hostashi\n")

	if err := os.Chtimes(inRelease, released, released); err != nil {
		t.Fatal(err)
	}

	checked := changed(t, inRelease)
	if !checked.After(fetched) {
		t.Fatalf("InRelease changed at %v, not after the list at %v", checked, fetched)
	}

	if got := listedAt(); !got.Equal(checked) {
		t.Fatalf("with InRelease: %v, want %v", got, checked)
	}

	// Without the list there is nothing to compare versions with.
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}

	if got := listedAt(); !got.IsZero() {
		t.Fatalf("InRelease without a list: %v", got)
	}
}

// changed is the change time of a file that must exist.
func changed(t *testing.T, path string) time.Time {
	t.Helper()

	at, err := changedAt(path)
	if err != nil || at.IsZero() {
		t.Fatalf("change time of %s: %v %v", path, at, err)
	}

	return at
}

func TestReadWithoutPackageOrList(t *testing.T) {
	p := setup(t)

	if err := os.RemoveAll(p.Lists); err != nil {
		t.Fatal(err)
	}

	st, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}

	if st.Installed != "0.1.0" || st.Available != "" || st.Update || !st.ListedAt.IsZero() {
		t.Fatalf("without a list: %+v", st)
	}

	write(t, p.DpkgStatus, "Package: hostashi\nStatus: deinstall ok config-files\nVersion: 0.1.0\n")

	st, err = Read(p)
	if err != nil {
		t.Fatal(err)
	}

	if st != (Status{}) {
		t.Fatalf("removed package: %+v", st)
	}
}

func TestInstalled(t *testing.T) {
	p := setup(t)

	if v, err := Installed(p.DpkgStatus, Package); err != nil || v != "0.1.0" {
		t.Fatalf("Installed = %q, %v", v, err)
	}

	if v, err := Installed(p.DpkgStatus, "clamav"); err != nil || v != "" {
		t.Fatalf("not installed: %q, %v", v, err)
	}

	if v, err := Installed(filepath.Join(t.TempDir(), "missing"), Package); err != nil || v != "" {
		t.Fatalf("missing file: %q, %v", v, err)
	}
}

func TestListName(t *testing.T) {
	for _, c := range []struct{ uri, want string }{
		{"https://get.hostashi.com/apt", "get.hostashi.com_apt_dists_stable_main_binary-arm64_Packages"},
		{"http://127.0.0.1:8080/a_b~c", "127.0.0.1:8080_a%5fb%7ec_dists_stable_main_binary-arm64_Packages"},
		{"https://user:pw@mirror.example/apt", "mirror.example_apt_dists_stable_main_binary-arm64_Packages"},
	} {
		if got := listName(c.uri, "stable", "main/binary-arm64/Packages"); got != c.want {
			t.Errorf("listName(%q) = %q, want %q", c.uri, got, c.want)
		}
	}
}

// The installer writes AutoFile from packaging/apt with --auto-update; the
// panel's switch writes AutoContent. Both must be the same file.
func TestAutoContentMatchesInstaller(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "packaging", "apt", filepath.Base(AutoFile)))
	if err != nil || string(b) != AutoContent {
		t.Fatalf("packaging/apt/%s differs from AutoContent: %v", filepath.Base(AutoFile), err)
	}
}

func TestReadRuntimes(t *testing.T) {
	p := setup(t)

	write(t, p.DpkgStatus, status+"\nPackage: hostashi-runtimes\nStatus: install ok installed\nArchitecture: all\nVersion: 20261127050000\n")
	write(t, p.Unattended, "\t\"origin=Hostashi,codename=runtimes\";\n")

	st, err := Read(p)
	if err != nil || st.Runtimes != "20261127050000" || !st.RuntimesAuto || st.Auto {
		t.Fatalf("runtimes: %+v %v", st, err)
	}
}
