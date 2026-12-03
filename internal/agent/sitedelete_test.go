// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/objcache"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/siteslice"
)

// killSlices ends the processes of a slice when it is stopped, or fails
// while fail is set.
type killSlices struct {
	nopReload

	mu      sync.Mutex
	running bool
	fail    bool
	stopped []string
}

func (k *killSlices) StopSlice(_ context.Context, slice string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.fail {
		return errors.New("systemctl failed")
	}

	k.stopped = append(k.stopped, slice)
	k.running = false

	return nil
}

func (k *killSlices) busy(string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.running
}

// A site whose user still has processes (a cron job, an SSH session) is
// deleted: the agent stops its slices before it removes the account.
func TestSiteDeleteStopsProcessesFirst(t *testing.T) {
	ctl := &killSlices{}
	acc := &memAccounts{users: map[string]sites.Account{}, busy: ctl.busy}
	c, _ := startSiteAgentAccounts(t, Config{Slices: &siteslice.Manager{Dir: t.TempDir(), Ctl: ctl}}, acc)
	ctx := context.Background()

	if _, err := agentapi.SiteCreate.Call(ctx, c, agentapi.SiteCreateRequest{User: "blog"}); err != nil {
		t.Fatal(err)
	}

	uid := uidOf(t, c, "blog")

	ctl.mu.Lock()
	ctl.running, ctl.fail = true, true
	ctl.mu.Unlock()

	// The slices cannot be stopped: nothing is deleted, and the delete can
	// be repeated.
	_, err := agentapi.SiteDelete.Call(ctx, c, agentapi.SiteDeleteRequest{User: "blog"})
	wantCode(t, err, agentrpc.CodePrecondition)

	if _, ok, _ := acc.Lookup("blog"); !ok {
		t.Fatal("account removed although the site's processes still run")
	}

	ctl.mu.Lock()
	ctl.fail = false
	ctl.mu.Unlock()

	if _, err := agentapi.SiteDelete.Call(ctx, c, agentapi.SiteDeleteRequest{User: "blog"}); err != nil {
		t.Fatalf("delete after the processes could be stopped: %v", err)
	}

	if _, ok, _ := acc.Lookup("blog"); ok {
		t.Error("account left after delete")
	}

	ctl.mu.Lock()
	defer ctl.mu.Unlock()

	if len(ctl.stopped) != 2 || ctl.stopped[0] != "hostashi-site-blog.slice" || ctl.stopped[1] != "user-"+uid+".slice" {
		t.Errorf("stopped slices %v", ctl.stopped)
	}
}

// valkeyCtl is a cacheCtl whose unit runs as the site user until it is
// stopped.
type valkeyCtl struct {
	cacheCtl

	running atomic.Bool
}

func (v *valkeyCtl) Start(ctx context.Context, u string) error {
	v.running.Store(true)

	return v.cacheCtl.Start(ctx, u)
}

func (v *valkeyCtl) Stop(ctx context.Context, u string) error {
	v.running.Store(false)

	return v.cacheCtl.Stop(ctx, u)
}

// A site with an object cache is deleted: its Valkey runs as the site
// user, so it must stop before the account goes. It used to stop after,
// and every such site stayed in state deleting.
func TestSiteDeleteWithObjectCache(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}

	dir := t.TempDir()
	ctl := &valkeyCtl{}
	mgr := &objcache.Manager{
		Dir: filepath.Join(dir, "valkey"), UnitDir: filepath.Join(dir, "units"),
		Slice: siteSlice, Ctl: ctl,
	}
	acc := &memAccounts{users: map[string]sites.Account{}, busy: func(string) bool { return ctl.running.Load() }}
	c, _ := startSiteAgentAccounts(t, Config{ObjectCache: mgr}, acc)
	ctx := context.Background()

	if _, err := agentapi.SiteCreate.Call(ctx, c, agentapi.SiteCreateRequest{User: "blog"}); err != nil {
		t.Fatal(err)
	}

	if _, err := agentapi.CacheApply.Call(ctx, c, agentapi.CacheApplyRequest{Site: "blog", MemoryMB: 64}); err != nil {
		t.Fatal(err)
	}

	if !ctl.running.Load() {
		t.Fatal("cache not started")
	}

	if _, err := agentapi.SiteDelete.Call(ctx, c, agentapi.SiteDeleteRequest{User: "blog"}); err != nil {
		t.Fatalf("delete a site with object cache: %v", err)
	}

	if _, ok, _ := acc.Lookup("blog"); ok {
		t.Error("account left after delete")
	}

	if _, err := os.Stat(filepath.Join(dir, "valkey", "blog.conf")); !os.IsNotExist(err) {
		t.Errorf("cache config left after delete: %v", err)
	}
}
