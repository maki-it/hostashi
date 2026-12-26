// SPDX-License-Identifier: AGPL-3.0-or-later

package hoststats

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestSelfPart(t *testing.T) {
	for unit, want := range map[string]string{
		"hostashi.service":                          agentapi.SelfPanel,
		"hostashi-agent.service":                    agentapi.SelfAgent,
		"hostashi-adminer.service":                  agentapi.SelfAdminer,
		"hostashi-backup.service":                   agentapi.SelfJobs,
		"hostashi-backup-site@blog.service":         agentapi.SelfJobs,
		"hostashi-scan@blog.service":                agentapi.SelfJobs,
		"hostashi-php-install@8.4.service":          agentapi.SelfJobs,
		"hostashi-php-remove@8.3.service":           agentapi.SelfJobs,
		"hostashi-mail@3-127.0.0.1:25.service":      agentapi.SelfJobs,
		"hostashi-php-8.4@blog.service":             "",
		"hostashi-valkey@blog.service":              "",
		"hostashi-node@shop.service":                "",
		"hostashi-python-venv@app.service":          "",
		"hostashi-wp-task@blog.service":             "",
		"hostashi-typo3-task@blog.service":          "",
		"hostashi-deploy@blog.service":              "",
		"hostashi-build@blog.service":               "",
		"hostashi-files@blog.service":               "",
		"hostashi-cron-blog-4.service":              "",
		"hostashi-backup.timer":                     "",
		"hostashi-panel.socket":                     "",
		"nginx.service":                             "",
		"hostashix.service":                         "",
		"system-hostashi\\x2dbackup\\x2dsite.slice": "",
	} {
		got, ok := SelfPart(unit)
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", unit, got, ok, want)
		}
	}
}

func writeCgroup(t *testing.T, dir, usec, mem string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	for name, v := range map[string]string{
		"cpu.stat":       "usage_usec " + usec + "\n",
		"memory.current": mem + "\n",
		"memory.stat":    "file 0\ninactive_file 0\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadSelf(t *testing.T) {
	root := t.TempDir()
	sys := filepath.Join(root, "system.slice")
	own := filepath.Join(root, "hostashi.slice")

	writeCgroup(t, filepath.Join(sys, "hostashi.service"), "1000", "100")
	writeCgroup(t, filepath.Join(sys, "hostashi-agent.service"), "2000", "200")
	writeCgroup(t, filepath.Join(sys, "hostashi-backup.service"), "30", "3")
	writeCgroup(t, filepath.Join(sys, `system-hostashi\x2dbackup\x2dsite.slice`, "hostashi-backup-site@blog.service"), "40", "4")
	writeCgroup(t, filepath.Join(own, "hostashi-scan.slice", "hostashi-scan@blog.service"), "50", "5")
	// Not Hostashi's own: other packages, a site's PHP before it moved
	// into its slice, and everything in the sites' slices.
	writeCgroup(t, filepath.Join(sys, "nginx.service"), "9", "9")
	writeCgroup(t, filepath.Join(sys, `system-hostashi\x2dphp\x2d8.4.slice`, "hostashi-php-8.4@blog.service"), "9", "9")
	writeCgroup(t, filepath.Join(own, "hostashi-site.slice", "hostashi-site-blog.slice", "hostashi-valkey@blog.service"), "9", "9")
	writeCgroup(t, filepath.Join(own, "hostashi-site.slice", "hostashi-scan@x.service"), "9", "9")

	got, err := ReadSelf(root)
	if err != nil {
		t.Fatal(err)
	}

	want := []agentapi.SelfUnit{
		{Part: agentapi.SelfPanel, Unit: "hostashi.service", CPUUsec: 1000, MemoryBytes: 100, MemoryKnown: true},
		{Part: agentapi.SelfAgent, Unit: "hostashi-agent.service", CPUUsec: 2000, MemoryBytes: 200, MemoryKnown: true},
		{Part: agentapi.SelfJobs, Unit: "hostashi-backup-site@blog.service", CPUUsec: 40, MemoryBytes: 4, MemoryKnown: true},
		{Part: agentapi.SelfJobs, Unit: "hostashi-backup.service", CPUUsec: 30, MemoryBytes: 3, MemoryKnown: true},
		{Part: agentapi.SelfJobs, Unit: "hostashi-scan@blog.service", CPUUsec: 50, MemoryBytes: 5, MemoryKnown: true},
	}

	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestReadSelfNoCgroups(t *testing.T) {
	got, err := ReadSelf(filepath.Join(t.TempDir(), "nope"))
	if err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestReadSelfBrokenUnit(t *testing.T) {
	root := t.TempDir()
	writeCgroup(t, filepath.Join(root, "system.slice", "hostashi.service"), "1000", "100")

	// A counter that does not parse is reported, the other units still come.
	bad := filepath.Join(root, "system.slice", "hostashi-agent.service")
	writeCgroup(t, bad, "1", "1")

	if err := os.WriteFile(filepath.Join(bad, "memory.current"), []byte("many\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ReadSelf(root)
	if err == nil || len(got) != 1 || got[0].Unit != "hostashi.service" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestReadSelfLimit(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "system.slice", `system-hostashi\x2dimport.slice`)

	for i := range agentapi.MaxSelfUnits + 5 {
		writeCgroup(t, filepath.Join(dir, "hostashi-import@s"+strconv.Itoa(i)+".service"), "1", "1")
	}

	got, err := ReadSelf(root)
	if err != nil || len(got) != agentapi.MaxSelfUnits {
		t.Fatalf("%d %v", len(got), err)
	}
}

func TestReaderReadsSelf(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root)
	writeCgroup(t, filepath.Join(root, "sys", "fs", "cgroup", "system.slice", "hostashi.service"), "7", "8")

	s, err := Reader{Root: root}.Read(nil)
	if err != nil || len(s.Self) != 1 || s.Self[0].CPUUsec != 7 || s.Self[0].MemoryBytes != 8 {
		t.Fatalf("%+v %v", s.Self, err)
	}

	// A broken cgroup does not cost the server's numbers.
	if err := os.WriteFile(filepath.Join(root, "sys", "fs", "cgroup", "system.slice", "hostashi.service", "cpu.stat"), []byte("usage_usec x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if s, err := (Reader{Root: root}).Read(nil); err != nil || s.CPUs != 2 {
		t.Fatalf("%+v %v", s, err)
	}
}
