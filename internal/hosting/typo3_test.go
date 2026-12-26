// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/typo3rel"
)

type fakeTYPO3 struct {
	req    agentapi.TYPO3StatusRequest
	status agentapi.TYPO3Status
	info   typo3rel.Info
	err    error
	asked  []string
}

func (f *fakeTYPO3) TYPO3Status(_ context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
	f.req = req

	return f.status, nil
}

func (f *fakeTYPO3) Info(_ context.Context, installed string) (typo3rel.Info, error) {
	f.asked = append(f.asked, installed)

	return f.info, f.err
}

func TestTYPO3(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	if _, err := s.TYPO3(ctx, "shop"); !errors.Is(err, ErrNoTYPO3) {
		t.Fatalf("without agent: %v", err)
	}

	f := &fakeTYPO3{}
	s.EnableTYPO3(f, f)

	for _, r := range []CreateRequest{
		{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}},
		{Name: "plain", Domains: []string{"plain.example.com"}},
	} {
		if _, err := s.Create(ctx, 1, r); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.TYPO3(ctx, "plain"); !errors.Is(err, ErrSiteType) {
		t.Errorf("static site: %v", err)
	}

	// No TYPO3, or one without a version: nobody asks for releases.
	for _, st := range []agentapi.TYPO3Status{{}, {Installed: true, Mode: agentapi.TYPO3Classic}} {
		f.status = st

		got, err := s.TYPO3(ctx, "shop")
		if err != nil || got.Installed != st.Installed || got.Release != nil || len(f.asked) != 0 {
			t.Errorf("%+v: %+v, %v, asked %v", st, got, err, f.asked)
		}
	}

	f.status = agentapi.TYPO3Status{Installed: true, Version: "13.4.42"}
	f.info = typo3rel.Info{Latest: "13.4.42", FreeUntil: now.Add(time.Hour)}

	got, err := s.TYPO3(ctx, "shop")
	if err != nil || got.Ended || got.Release == nil || f.req.Site != "shop" {
		t.Errorf("supported: %+v, %v", got, err)
	}

	now = now.Add(2 * time.Hour)

	if got, err = s.TYPO3(ctx, "shop"); err != nil || !got.Ended {
		t.Errorf("ended: %+v, %v", got, err)
	}

	f.err = errors.New("down")

	if got, err = s.TYPO3(ctx, "shop"); err != nil || got.Release != nil || got.Ended || got.Version != "13.4.42" {
		t.Errorf("release service down: %+v, %v", got, err)
	}
}
