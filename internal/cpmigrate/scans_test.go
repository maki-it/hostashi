// SPDX-License-Identifier: AGPL-3.0-or-later

package cpmigrate_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpmigrate"
)

// fakeScanner keeps one scan with a report in memory, as the agent does.
type fakeScanner struct {
	scan    agentapi.CloudPanelScan
	report  []byte
	chunk   int
	removed int
	reads   int
	lie     bool // EOF never comes
}

func (f *fakeScanner) Start(_ context.Context, req agentapi.CloudPanelScanRequest) (agentapi.CloudPanelScan, error) {
	f.scan = agentapi.CloudPanelScan{ID: "0123456789abcdef", State: agentapi.ImportQueued, SkipUsage: req.SkipUsage}

	return f.scan, nil
}

func (f *fakeScanner) Get(_ context.Context, id string) (agentapi.CloudPanelScan, error) {
	if id != f.scan.ID {
		return agentapi.CloudPanelScan{}, errors.New("not found")
	}

	return f.scan, nil
}

func (f *fakeScanner) Read(_ context.Context, _ string, off int64) (agentapi.CloudPanelScanChunk, error) {
	f.reads++

	end := min(int(off)+f.chunk, len(f.report))
	data := f.report[off:end]

	return agentapi.CloudPanelScanChunk{Data: data, EOF: !f.lie && end == len(f.report)}, nil
}

func (f *fakeScanner) Remove(_ context.Context, _ string) (agentapi.CloudPanelScan, error) {
	f.removed++
	f.scan.Collected = true

	return f.scan, nil
}

func (f *fakeScanner) List(_ context.Context) ([]agentapi.CloudPanelScan, error) {
	if f.scan.ID == "" {
		return nil, nil
	}

	return []agentapi.CloudPanelScan{f.scan}, nil
}

func doneScanner(b []byte) *fakeScanner {
	return &fakeScanner{
		scan:   agentapi.CloudPanelScan{ID: "0123456789abcdef", State: agentapi.ImportDone, Size: int64(len(b))},
		report: b, chunk: 100,
	}
}

func TestCollectScan(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := t.Context()

	if _, err := svc.StartScan(ctx, 1, false); !errors.Is(err, cpmigrate.ErrNoScanner) {
		t.Fatalf("without scanner: %v", err)
	}

	b := report(t)
	f := doneScanner(b)
	svc.ConnectScanner(f)

	rep, err := svc.CollectScan(ctx, 1, f.scan.ID)
	if err != nil || rep.Sites != 1 || rep.Plan == nil {
		t.Fatalf("collect: %+v %v", rep, err)
	}

	if f.removed != 1 || f.reads < len(b)/f.chunk {
		t.Fatalf("removed %d, reads %d", f.removed, f.reads)
	}

	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != rep.ID {
		t.Fatalf("the collected report must be stored like an upload: %+v %v", list, err)
	}

	// Collected once: a second collect is refused.
	if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrScanState) {
		t.Fatalf("second collect: %v", err)
	}
}

func TestScans(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx := t.Context()

	if _, err := svc.Scans(ctx); !errors.Is(err, cpmigrate.ErrNoScanner) {
		t.Fatalf("without scanner: %v", err)
	}

	f := &fakeScanner{}
	svc.ConnectScanner(f)

	// No scan yet: an empty list, not null in JSON.
	all, err := svc.Scans(ctx)
	if err != nil || all == nil || len(all) != 0 {
		t.Fatalf("no scans: %#v %v", all, err)
	}

	s, err := svc.StartScan(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}

	all, err = svc.Scans(ctx)
	if err != nil || len(all) != 1 || all[0].ID != s.ID || all[0].State != agentapi.ImportQueued {
		t.Fatalf("after start: %+v %v", all, err)
	}
}

func TestCollectScanRefuses(t *testing.T) {
	t.Run("not done", func(t *testing.T) {
		svc, _ := newService(t, nil)
		ctx := t.Context()
		f := doneScanner(report(t))
		f.scan.State = agentapi.ImportRunning
		svc.ConnectScanner(f)

		if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrScanState) {
			t.Fatalf("running: %v", err)
		}
	})

	t.Run("bad id", func(t *testing.T) {
		svc, _ := newService(t, nil)
		ctx := t.Context()
		svc.ConnectScanner(doneScanner(report(t)))

		for _, id := range []string{"", "../x", "0123456789ABCDEF"} {
			if _, err := svc.CollectScan(ctx, 1, id); !errors.Is(err, cpmigrate.ErrNotFound) {
				t.Errorf("%q: %v", id, err)
			}

			if _, err := svc.Scan(ctx, id); !errors.Is(err, cpmigrate.ErrNotFound) {
				t.Errorf("get %q: %v", id, err)
			}
		}
	})

	t.Run("longer than announced", func(t *testing.T) {
		svc, _ := newService(t, nil)
		ctx := t.Context()
		f := doneScanner(report(t))
		f.scan.Size -= 10
		svc.ConnectScanner(f)

		if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrScanReport) {
			t.Fatalf("too long: %v", err)
		}
	})

	t.Run("no end", func(t *testing.T) {
		svc, _ := newService(t, nil)
		ctx := t.Context()
		f := doneScanner(report(t))
		f.lie = true
		svc.ConnectScanner(f)

		if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrScanReport) {
			t.Fatalf("no EOF: %v", err)
		}
	})

	t.Run("unusable report is removed", func(t *testing.T) {
		svc, st := newService(t, nil)
		ctx := t.Context()
		f := doneScanner([]byte(`{"format":"hostashi-cloudpanel-scan/1","sites":[],"summary":{}}`))
		svc.ConnectScanner(f)

		if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrScanReport) || f.removed != 1 {
			t.Fatalf("unusable: %v, removed %d", err, f.removed)
		}

		if list, _ := st.CloudPanelReports(ctx); len(list) != 0 {
			t.Fatalf("stored %d reports", len(list))
		}
	})

	t.Run("full list keeps the report for later", func(t *testing.T) {
		svc, _ := newService(t, nil)
		ctx := t.Context()

		for range cpmigrate.MaxReports {
			if _, err := svc.Upload(ctx, 1, bytes.NewReader(report(t))); err != nil {
				t.Fatal(err)
			}
		}

		f := doneScanner(report(t))
		svc.ConnectScanner(f)

		if _, err := svc.CollectScan(ctx, 1, f.scan.ID); !errors.Is(err, cpmigrate.ErrTooMany) || f.removed != 0 {
			t.Fatalf("too many: %v, removed %d", err, f.removed)
		}
	})
}

func TestStartScan(t *testing.T) {
	svc, _ := newService(t, nil)
	f := &fakeScanner{}
	svc.ConnectScanner(f)

	sc, err := svc.StartScan(t.Context(), 1, true)
	if err != nil || sc.ID == "" || !sc.SkipUsage {
		t.Fatalf("start: %+v %v", sc, err)
	}

	got, err := svc.Scan(t.Context(), sc.ID)
	if err != nil || got.ID != sc.ID {
		t.Fatalf("get: %+v %v", got, err)
	}
}
