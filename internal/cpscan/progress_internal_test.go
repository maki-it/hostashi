// SPDX-License-Identifier: AGPL-3.0-or-later

package cpscan

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/scan"
)

func TestProgressWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p")

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	clock := time.Date(2026, 11, 29, 22, 0, 0, 0, time.UTC)
	w := &progressWriter{f: f, now: func() time.Time { return clock }}

	read := func() agentapi.CloudPanelScanProgress {
		t.Helper()

		b, err := os.ReadFile(path)
		if err != nil || len(b) != progressSize {
			t.Fatalf("progress file: %d bytes, %v", len(b), err)
		}

		var p agentapi.CloudPanelScanProgress
		if err := json.Unmarshal(bytes.TrimRight(b, " "), &p); err != nil {
			t.Fatalf("progress file: %v", err)
		}

		return p
	}

	w.set(scan.Progress{Step: scan.StepUsage, Done: 1, Total: 3, Item: "shop", Files: 10})

	if p := read(); p.Item != "shop" || p.Files != 10 {
		t.Fatalf("first write: %+v", p)
	}

	// The same home a moment later: not written yet.
	clock = clock.Add(100 * time.Millisecond)

	w.set(scan.Progress{Step: scan.StepUsage, Done: 1, Total: 3, Item: "shop", Files: 20})

	if p := read(); p.Files != 10 {
		t.Fatalf("written too often: %+v", p)
	}

	// After a second, the count is written.
	clock = clock.Add(progressEvery)

	w.set(scan.Progress{Step: scan.StepUsage, Done: 1, Total: 3, Item: "shop", Files: 30})

	if p := read(); p.Files != 30 {
		t.Fatalf("count after a second: %+v", p)
	}

	// The next home is written at once; a long or odd name is clipped.
	w.set(scan.Progress{Step: scan.StepUsage, Done: 2, Total: 3, Item: "blog\n" + strings.Repeat("x", 200)})

	if p := read(); p.Done != 2 || len(p.Item) != maxProgressItem || strings.ContainsAny(p.Item, "\n") {
		t.Fatalf("next home: %+v", p)
	}
}

func TestClip(t *testing.T) {
	for in, want := range map[string]string{
		"shop":                  "shop",
		"a b\tc\x1b[31m":        "abc[31m",
		"ünï":                   "n",
		strings.Repeat("y", 70): strings.Repeat("y", maxProgressItem),
	} {
		if got := clip(in, maxProgressItem); got != want {
			t.Errorf("clip(%q) = %q, want %q", in, got, want)
		}
	}
}
