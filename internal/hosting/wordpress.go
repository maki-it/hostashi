// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/profile"
	"github.com/maki-it/hostashi/internal/store"
)

// WordPress quick install (ADR-0069): the panel creates a database and
// user on the local MariaDB, then asks the agent to start
// hostashi-wp@<site>, which installs WordPress as the site user.

// ErrNoWordPress: this panel runs without an agent for WordPress installs.
var ErrNoWordPress = errors.New("hosting: the WordPress install is not available")

// WordPressAgent is the part of the agent the WordPress install uses.
type WordPressAgent interface {
	WPInstallStart(ctx context.Context, req agentapi.WPInstallRequest) (agentapi.WPInstallStatus, error)
	WPInstallStatus(ctx context.Context, req agentapi.WPStatusRequest) (agentapi.WPInstallStatus, error)
	WPDBConfigStart(ctx context.Context, req agentapi.WPDBConfigRequest) (agentapi.WPInstallStatus, error)
}

// WPInstallStart calls site.wordpress.install.
func (a RPCAgent) WPInstallStart(ctx context.Context, req agentapi.WPInstallRequest) (agentapi.WPInstallStatus, error) {
	return agentapi.WPInstallStart.Call(ctx, a.C, req)
}

// WPInstallStatus calls site.wordpress.status.
func (a RPCAgent) WPInstallStatus(ctx context.Context, req agentapi.WPStatusRequest) (agentapi.WPInstallStatus, error) {
	return agentapi.WPInstallStatOp.Call(ctx, a.C, req)
}

// EnableWordPress sets the agent for WordPress installs. Without it an
// install answers ErrNoWordPress.
func (s *Service) EnableWordPress(a WordPressAgent) { s.wp = a }

// WordPressInput is what the person chooses for a quick install. An empty
// AdminPassword generates one.
type WordPressInput struct {
	Locale        string
	Title         string
	AdminUser     string
	AdminEmail    string
	AdminPassword string
	Discourage    bool
}

// WordPressStart is a started install: the database it created and the
// admin password, set only when it was generated, to be shown once.
type WordPressStart struct {
	Status        agentapi.WPInstallStatus
	Database      string
	AdminPassword string
	// DroppedDatabase is the old WordPress database a reinstall dropped.
	DroppedDatabase string
}

// InstallWordPress starts the quick install on an active PHP site whose
// document root is empty (the agent checks that). The database it creates
// is dropped again when the agent refuses to start.
func (s *Service) InstallWordPress(ctx context.Context, actor int64, name string, in WordPressInput) (WordPressStart, error) {
	return s.installWordPress(ctx, actor, name, in, "")
}

// ReinstallWordPress replaces whatever is in the site's document root with
// a new WordPress: the agent empties it as the site user, the install gets
// a new database, and the old WordPress database (DB_NAME in wp-config.php,
// if it is a local database of the site named like a quick install's) is
// dropped once the install started. confirm must be the site's name.
func (s *Service) ReinstallWordPress(ctx context.Context, actor int64, name string, in WordPressInput, confirm string) (WordPressStart, error) {
	if confirm != name {
		return WordPressStart{}, fmt.Errorf("%w: type the site's name to confirm the reinstall", ErrInvalid)
	}

	return s.installWordPress(ctx, actor, name, in, confirm)
}

// wpDatabaseRe matches the names createWPDatabase gives.
var wpDatabaseRe = regexp.MustCompile(`^[a-z0-9_]{1,28}_wp[2-9]?$`)

// oldWPDatabase returns the database of the site's current WordPress that a
// reinstall may drop: a local database of the site with a quick install's
// name. Anything else stays, and the person deletes it themselves.
func (s *Service) oldWPDatabase(ctx context.Context, site store.Site, st agentapi.WPInstallStatus) string {
	base := strings.ReplaceAll(site.Name, "-", "_")
	if len(base) > 28 {
		base = base[:28]
	}

	if st.Database == "" || !wpDatabaseRe.MatchString(st.Database) || !strings.HasPrefix(st.Database, base+"_wp") {
		return ""
	}

	d, err := s.st.DatabaseByName(ctx, st.Database)
	if err != nil || d.Site != site.Name || d.Server != store.LocalDBServer {
		return ""
	}

	return d.Name
}

// installWordPress is the install, or with a confirm the reinstall.
func (s *Service) installWordPress(ctx context.Context, actor int64, name string, in WordPressInput, confirm string) (WordPressStart, error) {
	reinstall := confirm != ""

	if s.wp == nil {
		return WordPressStart{}, ErrNoWordPress
	}

	adminPW, generated := in.AdminPassword, false
	if adminPW == "" {
		adminPW, generated = agentapi.GenerateDBPassword(), true
	}

	if err := agentapi.ValidateWPPassword(adminPW); err != nil {
		return WordPressStart{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return WordPressStart{}, err
	}

	if site.Type != store.SiteTypePHP || site.PHP == "" {
		return WordPressStart{}, ErrSiteType
	}

	if site.State != store.SiteActive {
		return WordPressStart{}, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return WordPressStart{}, err
	}

	scheme := "http://"
	if site.TLS {
		scheme = "https://"
	}

	install := agentapi.WPInstall{
		Locale: in.Locale, URL: scheme + site.Domains[0], Title: in.Title,
		AdminUser: in.AdminUser, AdminEmail: in.AdminEmail, Discourage: in.Discourage,
		DBHost: "localhost",
	}

	// Check the person's values before anything is created; the database
	// names are filled in below.
	probe := install
	probe.DBName, probe.DBUser = "probe", "probe"

	if err := probe.Validate(site.Domains); err != nil {
		return WordPressStart{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	old := ""

	if reinstall {
		cur, err := s.wp.WPInstallStatus(ctx, agentapi.WPStatusRequest{Site: site.Name, WebDir: site.WebDir})
		if err != nil {
			return WordPressStart{}, err
		}

		old = s.oldWPDatabase(ctx, site, cur)
	}

	db, dbPW, err := s.createWPDatabase(ctx, actor, site.Name)
	if err != nil {
		return WordPressStart{}, err
	}

	install.DBName, install.DBUser = db, db

	st, err := s.wp.WPInstallStart(ctx, agentapi.WPInstallRequest{
		Site: site.Name, PHP: site.PHP, WebDir: site.WebDir, Domain: site.Domains[0], Reinstall: reinstall,
		Install: install, DBPassword: dbPW, AdminPassword: adminPW,
	})
	if err != nil {
		if derr := s.DeleteDatabase(context.WithoutCancel(ctx), actor, db); derr != nil {
			s.log.ErrorContext(ctx, "drop the database of a WordPress install that did not start", "site", name, "database", db, "err", derr)
		}

		return WordPressStart{}, err
	}

	action, detail := "site.wordpress.install", map[string]string{
		"database": db, "locale": in.Locale, "adminUser": in.AdminUser, "url": install.URL,
	}
	if reinstall {
		action = "site.wordpress.reinstall"
		detail["oldDatabase"] = old
	}

	s.audit(ctx, actor, action, site.Name, detail)

	// The old WordPress is being replaced; its database goes too. A
	// failure leaves it for the person to delete.
	var dropped string

	if old != "" {
		if err := s.DeleteDatabase(context.WithoutCancel(ctx), actor, old); err != nil {
			s.log.ErrorContext(ctx, "drop the database of a replaced WordPress", "site", name, "database", old, "err", err)
		} else {
			dropped = old
		}
	}

	s.wordPressProfile(ctx, actor, site)

	out := WordPressStart{Status: st, Database: db, DroppedDatabase: dropped}
	if generated {
		out.AdminPassword = adminPW
	}

	return out, nil
}

// createWPDatabase creates <site>_wp, or the first free <site>_wp2 to
// <site>_wp9, with a user of the same name and a generated password.
func (s *Service) createWPDatabase(ctx context.Context, actor int64, site string) (string, string, error) {
	base := strings.ReplaceAll(site, "-", "_")
	if len(base) > 28 { // the user name allows 32 characters
		base = base[:28]
	}

	for i := 1; i <= 9; i++ {
		name := base + "_wp"
		if i > 1 {
			name += strconv.Itoa(i)
		}

		_, pw, err := s.CreateDatabase(ctx, actor, NewDatabase{Site: site, Name: name, Server: store.LocalDBServer, User: name})
		if errors.Is(err, ErrDatabaseExists) {
			continue
		}

		if err != nil {
			return "", "", err
		}

		return name, pw, nil
	}

	return "", "", fmt.Errorf("%w: the site has too many WordPress databases already", ErrDatabaseExists)
}

// wordPressProfile gives a site that follows the generic PHP profile the
// WordPress profile, so its hardening fits what was installed. A site with
// another profile keeps it. A failure is logged: the install runs anyway.
func (s *Service) wordPressProfile(ctx context.Context, actor int64, site store.Site) {
	sp, err := s.st.SiteProfile(ctx, site.ID)
	if err != nil {
		s.log.ErrorContext(ctx, "read the profile of a WordPress site", "site", site.Name, "err", err)

		return
	}

	if sp.Profile != "" && sp.Profile != profile.GenericPHP {
		return
	}

	if _, err := s.SetSiteProfile(ctx, actor, site.Name, profile.WordPress, nil); err != nil {
		s.log.ErrorContext(ctx, "set the WordPress profile", "site", site.Name, "err", err)
	}
}

// WordPressStatus returns the state of the site's install run.
func (s *Service) WordPressStatus(ctx context.Context, name string) (agentapi.WPInstallStatus, error) {
	if s.wp == nil {
		return agentapi.WPInstallStatus{}, ErrNoWordPress
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	if site.Type != store.SiteTypePHP {
		return agentapi.WPInstallStatus{}, ErrSiteType
	}

	st, err := s.wp.WPInstallStatus(ctx, agentapi.WPStatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return st, err
	}

	// The real cron job follows DISABLE_WP_CRON in wp-config.php (ADR-0080
	// part 3): the quick install and the cron switch set or delete the
	// constant, and the job comes and goes with it. An install that is
	// still running leaves it alone.
	if s.cron != nil && site.State == store.SiteActive && st.State != agentapi.DeployRunning {
		if err := s.setWordPressCron(ctx, 0, site.Name, st.Installed && st.CronOff); err != nil {
			s.log.ErrorContext(ctx, "follow the WordPress cron", "site", site.Name, "err", err)
		}
	}

	if s.wptask != nil && site.State == store.SiteActive && st.Installed && st.State != agentapi.DeployRunning {
		if err := s.followPlugins(ctx, site, st); err != nil {
			s.log.ErrorContext(ctx, "follow the WordPress plugins", "site", site.Name, "err", err)
		}
	}

	return st, nil
}

// purgePresets are the page cache rule sets for WordPress: with them the
// site gets Hostashi's must-use plugin that signals purges (ADR-0080
// part 4).
var purgePresets = []string{agentapi.PageCacheWordPress, agentapi.PageCacheWooCommerce}

// followWordPress reads the WordPress state of a site after one of its
// caches changed, which starts the task that puts its plugins right. Not
// with s.mu held: the cron part takes it.
func (s *Service) followWordPress(ctx context.Context, name string) {
	if s.wp == nil || s.wptask == nil {
		return
	}

	if _, err := s.WordPressStatus(ctx, name); err != nil && !errors.Is(err, ErrSiteType) {
		s.log.ErrorContext(ctx, "follow the WordPress plugins", "site", name, "err", err)
	}
}

// followPlugins keeps the plugins Hostashi manages in an installed
// WordPress in line with the site's caches; one task at a time, the next
// read starts the next one.
//
// The must-use plugin that signals purges is there while the page cache
// uses a WordPress rule set (ADR-0080 part 4). A plugin file that differs
// from Hostashi's is replaced; one that differs is left alone when the
// cache is off.
//
// The object cache is connected through "Redis Object Cache" while it is
// on (part 5), unless another plugin's drop-in is there: that one is
// never touched. The plugin's own drop-in with another socket, as after
// an import, is pointed at the site's cache. With the cache off, the plugin's drop-in goes again.
//
// A due rewrite of the addresses after a domain change runs before all
// of them.
//
// A failed run of the same task in the last ten minutes is not repeated
// on every read.
func (s *Service) followPlugins(ctx context.Context, site store.Site, st agentapi.WPInstallStatus) error {
	rw, err := s.st.WordPressRewriteOf(ctx, site.Name)
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}

	if err != nil {
		return err
	}

	due := rw.Site != "" && rw.Error == ""

	kinds, err := s.pluginTasks(ctx, site, st)
	if err != nil || (len(kinds) == 0 && !due) {
		return err
	}

	last, err := s.wptask.WPTaskStatus(ctx, agentapi.WPTaskStatusRequest{Site: site.Name})
	if err != nil {
		return err
	}

	if last.State == agentapi.DeployRunning {
		return nil
	}

	// A due rewrite of the addresses goes first (ADR-0080 part 6).
	if due {
		return s.followRewrite(ctx, site, rw, last)
	}

	for _, kind := range kinds {
		if last.Kind == kind && last.State == agentapi.DeployFailed && s.now().Sub(last.Started) < 10*time.Minute {
			continue
		}

		_, err = s.wptask.WPTaskStart(ctx, agentapi.WPTaskRequest{Site: site.Name, Kind: kind, PHP: site.PHP, WebDir: site.WebDir})

		var ae *agentrpc.Error
		if errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict {
			return nil // another run; the next read tries again
		}

		return err
	}

	return nil
}

// pluginTasks are the tasks followPlugins would start, in order.
func (s *Service) pluginTasks(ctx context.Context, site store.Site, st agentapi.WPInstallStatus) ([]string, error) {
	var kinds []string

	pc, err := s.st.SitePageCache(ctx, site.ID)
	if err != nil {
		return nil, err
	}

	switch want := pc.Enabled && slices.Contains(purgePresets, pc.Preset); {
	case want && st.PurgePlugin != "current":
		kinds = append(kinds, agentapi.WPTaskPurgeOn)
	case !want && st.PurgePlugin == "current":
		kinds = append(kinds, agentapi.WPTaskPurgeOff)
	}

	if s.cache == nil {
		return kinds, nil
	}

	oc, err := s.st.ObjectCache(ctx, site.ID)
	if err != nil {
		return nil, err
	}

	switch {
	case oc.Enabled && (st.ObjectCacheDropIn == "" || st.ObjectCacheDropIn == agentapi.WPRedisDropIn && !st.ObjectCacheSocket):
		kinds = append(kinds, agentapi.WPTaskObjectCacheOn)
	case !oc.Enabled && st.ObjectCacheDropIn == agentapi.WPRedisDropIn:
		kinds = append(kinds, agentapi.WPTaskObjectCacheOff)
	}

	return kinds, nil
}

// WordPressCronJob returns the managed real cron job of a WordPress site,
// and whether there is one.
func (s *Service) WordPressCronJob(ctx context.Context, name string) (store.CronJob, bool, error) {
	site, err := s.Get(ctx, name)
	if err != nil {
		return store.CronJob{}, false, err
	}

	j, err := s.st.ManagedCronJob(ctx, site.ID, store.CronManagedWordPress)
	if errors.Is(err, store.ErrNotFound) {
		return store.CronJob{}, false, nil
	}

	return j, err == nil, err
}

// SetWordPressCron turns the real cron of a WordPress site on or off: a
// task sets or deletes DISABLE_WP_CRON in wp-config.php, and the cron job
// follows once the panel reads the WordPress state again.
func (s *Service) SetWordPressCron(ctx context.Context, actor int64, name string, on bool) (agentapi.WPTaskStatus, error) {
	if s.cron == nil {
		return agentapi.WPTaskStatus{}, ErrNoCron
	}

	site, err := s.wordPressSite(ctx, name)
	if err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	if site.State != store.SiteActive {
		return agentapi.WPTaskStatus{}, ErrState
	}

	if err := s.MoveRunning(ctx, site.ID); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	kind := agentapi.WPTaskCronOff
	if on {
		kind = agentapi.WPTaskCronOn
	}

	st, err := s.wptask.WPTaskStart(ctx, agentapi.WPTaskRequest{Site: site.Name, Kind: kind, PHP: site.PHP, WebDir: site.WebDir})
	if err != nil {
		return st, err
	}

	s.audit(ctx, actor, "site.wordpress.cron", site.Name, map[string]string{"enabled": strconv.FormatBool(on)})

	return st, nil
}
