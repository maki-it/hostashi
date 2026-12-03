// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
)

// wordPressIn starts a WordPress quick install (ADR-0069). Without
// adminPassword the panel generates one and returns it once.
type wordPressIn struct {
	Locale        string `json:"locale"`
	Title         string `json:"title"`
	AdminUser     string `json:"adminUser"`
	AdminEmail    string `json:"adminEmail"`
	AdminPassword string `json:"adminPassword,omitempty"`
	// Discourage asks search engines not to index the site.
	Discourage bool `json:"discourage,omitempty"`
}

// wordPressDatabaseIn names a database of the site on the local server
// and one of its users.
type wordPressDatabaseIn struct {
	Database string `json:"database"`
	User     string `json:"user"`
}

// wordPressDatabaseJSON is a started database configuration. Backup is
// the copy of the previous wp-config.php, relative to the site's home.
// The new password is never returned.
type wordPressDatabaseJSON struct {
	State    string `json:"state"`
	Database string `json:"database"`
	User     string `json:"user"`
	Host     string `json:"host"`
	Backup   string `json:"backup"`
}

// wordPressReinstallIn replaces the site's document root with a new
// WordPress. Confirm is the site's name, typed by the person.
type wordPressReinstallIn struct {
	wordPressIn

	Confirm string `json:"confirm"`
}

// wordPressJSON is the state of the site's install run. Log is the run's
// output, which WP-CLI writes and the site user can change. Installed and
// Empty describe the document root now: whether it holds WordPress, and
// whether it is empty, so the install can start without a reinstall.
// Database is DB_NAME from its wp-config.php.
type wordPressJSON struct {
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
	Log       string `json:"log,omitempty"`
	Installed bool   `json:"installed"`
	Empty     bool   `json:"empty"`
	Database  string `json:"database,omitempty"`
	// Config: the document root has a wp-config.php. DBUser and DBHost
	// are DB_USER and DB_HOST from it when they are plain values; the
	// password is never read.
	Config bool   `json:"config"`
	DBUser string `json:"dbUser,omitempty"`
	DBHost string `json:"dbHost,omitempty"`
	// Cron is the real cron of an installed WordPress (ADR-0080 part 3).
	Cron *wordPressCronJSON `json:"cron,omitempty"`
	// ObjectCache is how an installed WordPress uses the site's object
	// cache (ADR-0080 part 5).
	ObjectCache *wordPressObjectCacheJSON `json:"objectCache,omitempty"`
	// Rewrite is the rewrite of the addresses after a domain change that
	// is due or failed (ADR-0080 part 6).
	Rewrite *wordPressRewriteJSON `json:"rewrite,omitempty"`
}

// wordPressRewriteJSON: From, the old primary domain, becomes URL. A
// failed rewrite has Error and the dump written before it, to restore;
// it is not started again until it is retried.
type wordPressRewriteJSON struct {
	From        string     `json:"from"`
	URL         string     `json:"url"`
	RequestedAt time.Time  `json:"requestedAt"`
	Error       string     `json:"error,omitempty"`
	Dump        string     `json:"dump,omitempty"`
	FailedAt    *time.Time `json:"failedAt,omitempty"`
}

// wordPressObjectCacheJSON: Connected means the drop-in of Redis Object
// Cache is in place and wp-config.php points it at the site's socket.
// OtherDropIn names the plugin another wp-content/object-cache.php
// belongs to, which the panel leaves alone; the site user writes it.
type wordPressObjectCacheJSON struct {
	Connected   bool   `json:"connected"`
	OtherDropIn string `json:"otherDropIn,omitempty"`
}

// wordPressCronJSON: Enabled is DISABLE_WP_CRON in wp-config.php, which
// turns WP-Cron off for a cron job of the panel. JobID is that job, which
// the panel creates and removes with the constant; it can only be paused.
type wordPressCronJSON struct {
	Enabled bool  `json:"enabled"`
	JobID   int64 `json:"jobId,omitempty"`
	Paused  bool  `json:"paused,omitempty"`
}

// wordPressCronIn turns the real cron on or off.
type wordPressCronIn struct {
	Enabled bool `json:"enabled"`
}

// wordPressStartJSON is a started install: the state, the database it
// created, and the admin password when the panel generated it. The panel
// keeps no copy of the password.
type wordPressStartJSON struct {
	State         string `json:"state"`
	Error         string `json:"error,omitempty"`
	Log           string `json:"log,omitempty"`
	Database      string `json:"database"`
	AdminPassword string `json:"adminPassword,omitempty"`
	// DroppedDatabase is the old WordPress database a reinstall dropped.
	DroppedDatabase string `json:"droppedDatabase,omitempty"`
}

func toWordPressJSON(st agentapi.WPInstallStatus) wordPressJSON {
	return wordPressJSON{
		State: st.State, Error: st.Error, Log: st.Log, Installed: st.Installed, Empty: st.Empty, Database: st.Database,
		Config: st.Config, DBUser: st.DBUser, DBHost: st.DBHost,
	}
}

// mayWriteDatabases: the install creates a database (and a reinstall
// drops one), so it needs databases:write on top of its own action.
func mayWriteDatabases(w http.ResponseWriter, p auth.Principal) bool {
	return alsoAllowed(w, p, "databases:write")
}

func (in wordPressIn) input() hosting.WordPressInput {
	return hosting.WordPressInput{
		Locale: in.Locale, Title: in.Title, AdminUser: in.AdminUser, AdminEmail: in.AdminEmail,
		AdminPassword: in.AdminPassword, Discourage: in.Discourage,
	}
}

func writeWordPressStart(w http.ResponseWriter, got hosting.WordPressStart) {
	// The answer may hold the generated admin password.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, wordPressStartJSON{
		State: got.Status.State, Error: got.Status.Error, Log: got.Status.Log,
		Database: got.Database, AdminPassword: got.AdminPassword, DroppedDatabase: got.DroppedDatabase,
	})
}

// wordPressFail answers the errors of the WordPress routes.
func wordPressFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	if errors.Is(err, hosting.ErrNoWordPress) {
		writeError(w, http.StatusConflict, "wordpress_unavailable", "the WordPress install is not available on this panel")

		return
	}

	if errors.Is(err, hosting.ErrNoWPConfig) {
		writeError(w, http.StatusConflict, "no_wp_config", "the site's document root has no wp-config.php")

		return
	}

	if errors.Is(err, hosting.ErrNoRewrite) {
		writeError(w, http.StatusNotFound, "no_rewrite", "the site has no WordPress rewrite")

		return
	}

	dbFail(log, w, err, what)
}

func registerWordPress(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/wordpress", openapi.Operation{
		ID: "getSiteWordPress", Tag: "sites", Summary: "The state of the site's WordPress quick install", Out: wordPressJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.WordPressStatus(ctx, r.PathValue("name"))
		if err != nil {
			wordPressFail(log, w, err, "read WordPress install")

			return
		}

		out := toWordPressJSON(st)

		if st.Installed {
			out.Cron = &wordPressCronJSON{Enabled: st.CronOff}
			out.ObjectCache = &wordPressObjectCacheJSON{Connected: st.ObjectCacheDropIn == agentapi.WPRedisDropIn && st.ObjectCacheSocket}

			if st.ObjectCacheDropIn != "" && st.ObjectCacheDropIn != agentapi.WPRedisDropIn {
				out.ObjectCache.OtherDropIn = st.ObjectCacheDropIn
			}

			j, ok, err := svc.WordPressCronJob(ctx, r.PathValue("name"))
			if err != nil {
				wordPressFail(log, w, err, "read WordPress cron job")

				return
			}

			if ok {
				out.Cron.JobID, out.Cron.Paused = j.ID, j.Paused
			}
		}

		rw, err := svc.WordPressRewrite(ctx, r.PathValue("name"))
		if err != nil {
			wordPressFail(log, w, err, "read WordPress rewrite")

			return
		}

		if rw != nil {
			out.Rewrite = &wordPressRewriteJSON{
				From: rw.From, URL: rw.URL, RequestedAt: rw.RequestedAt, Error: rw.Error, Dump: rw.Dump, FailedAt: timeOrNil(rw.FailedAt),
			}
		}

		writeJSON(w, http.StatusOK, out)
	}))

	// A failed rewrite after a domain change runs again; 404 when the
	// site has none.
	mux.Op("POST /api/v1/sites/{name}/wordpress/rewrite/retry", openapi.Operation{
		ID: "retrySiteWordPressRewrite", Tag: "sites", Summary: "Rewrite WordPress's addresses after a domain change again", Status: http.StatusNoContent,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if err := svc.RetryWordPressRewrite(r.Context(), p.User.ID, r.PathValue("name")); err != nil {
			wordPressFail(log, w, err, "retry WordPress rewrite")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Op("DELETE /api/v1/sites/{name}/wordpress/rewrite", openapi.Operation{
		ID: "dismissSiteWordPressRewrite", Tag: "sites", Summary: "Drop the rewrite of WordPress's addresses after a domain change", Status: http.StatusNoContent,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if err := svc.DismissWordPressRewrite(r.Context(), p.User.ID, r.PathValue("name")); err != nil {
			wordPressFail(log, w, err, "drop WordPress rewrite")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))

	// Sets (enabled) or deletes DISABLE_WP_CRON in wp-config.php as the
	// site user; the panel's cron job for WordPress follows the constant.
	// Refused with 409 while another WordPress run of the site is going on.
	mux.Op("PUT /api/v1/sites/{name}/wordpress/cron", openapi.Operation{
		ID: "setSiteWordPressCron", Tag: "sites", Summary: "Run WordPress's scheduled events from a cron job instead of WP-Cron",
		In: wordPressCronIn{}, Out: wordPressTaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in wordPressCronIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.SetWordPressCron(ctx, p.User.ID, r.PathValue("name"), in.Enabled)
		if errors.Is(err, hosting.ErrNoCron) {
			cronFail(log, w, err, "start WordPress cron change")

			return
		}

		if err != nil {
			wordPressTaskFail(log, w, err, "start WordPress cron change")

			return
		}

		writeJSON(w, http.StatusAccepted, toWordPressTaskJSON(st))
	}))

	// Creates a database and user for the site, then starts the install as
	// the site user. The document root must be empty. It creates a
	// database, so it also needs databases:write.
	mux.Op("POST /api/v1/sites/{name}/wordpress", openapi.Operation{
		ID: "installSiteWordPress", Tag: "sites", Summary: "Start the WordPress quick install", In: wordPressIn{}, Out: wordPressStartJSON{},
		Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:install", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !mayWriteDatabases(w, p) {
			return
		}

		var in wordPressIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		got, err := svc.InstallWordPress(ctx, p.User.ID, r.PathValue("name"), in.input())
		if err != nil {
			wordPressFail(log, w, err, "start WordPress install")

			return
		}

		writeWordPressStart(w, got)
	}))

	// Points the site's existing WordPress, such as one moved from
	// CloudPanel, at a local database of the site: the user gets a new
	// password, which only goes into wp-config.php, and the previous file
	// is kept below the home. It changes a database password, so it also
	// needs databases:write. The run is read like an install.
	mux.Op("POST /api/v1/sites/{name}/wordpress/database", openapi.Operation{
		ID: "setSiteWordPressDatabase", Tag: "sites", Summary: "Write a database of the site into its wp-config.php",
		In: wordPressDatabaseIn{}, Out: wordPressDatabaseJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:install", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !mayWriteDatabases(w, p) {
			return
		}

		var in wordPressDatabaseIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		got, err := svc.SetWordPressDatabase(ctx, p.User.ID, r.PathValue("name"), in.Database, in.User)
		if err != nil {
			wordPressFail(log, w, err, "set WordPress database")

			return
		}

		writeJSON(w, http.StatusAccepted, wordPressDatabaseJSON{
			State: got.Status.State, Database: got.Database, User: got.User, Host: got.Host, Backup: got.Backup,
		})
	}))

	// Empties the document root as the site user and installs a new
	// WordPress with a new database. The database of the WordPress it
	// replaces is dropped. Everything else in the document root is lost.
	mux.Op("POST /api/v1/sites/{name}/wordpress/reinstall", openapi.Operation{
		ID: "reinstallSiteWordPress", Tag: "sites", Summary: "Replace the site's files with a new WordPress",
		In: wordPressReinstallIn{}, Out: wordPressStartJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:install", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !mayWriteDatabases(w, p) {
			return
		}

		var in wordPressReinstallIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		got, err := svc.ReinstallWordPress(ctx, p.User.ID, r.PathValue("name"), in.input(), in.Confirm)
		if err != nil {
			wordPressFail(log, w, err, "start WordPress reinstall")

			return
		}

		writeWordPressStart(w, got)
	}))

	mux.Op("GET /api/v1/sites/{name}/wordpress/overview", openapi.Operation{
		ID: "getSiteWordPressOverview", Tag: "sites", Summary: "Core, plugins, themes and offered updates of the site's WordPress",
		Out: wordPressOverviewJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		got, err := svc.WordPressOverview(ctx, r.PathValue("name"))
		if err != nil {
			wordPressFail(log, w, err, "read WordPress overview")

			return
		}

		writeJSON(w, http.StatusOK, toWordPressOverviewJSON(got))
	}))

	// Reads the overview again with WP-CLI as the site user. Refused with
	// 409 while another WordPress run of the site is going on.
	mux.Op("POST /api/v1/sites/{name}/wordpress/overview/refresh", openapi.Operation{
		ID: "refreshSiteWordPressOverview", Tag: "sites", Summary: "Read the WordPress overview again",
		Out: wordPressTaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.RefreshWordPressOverview(ctx, r.PathValue("name"))
		if err != nil {
			wordPressTaskFail(log, w, err, "start WordPress overview")

			return
		}

		writeJSON(w, http.StatusAccepted, toWordPressTaskJSON(st))
	}))

	// Writes a database dump of the site into its home, keeps the newest
	// three, then updates what the request names (ADR-0080 part 2). The
	// result comes with the task in the overview. Refused with 409 while
	// another WordPress run of the site is going on.
	mux.Op("POST /api/v1/sites/{name}/wordpress/update", openapi.Operation{
		ID: "updateSiteWordPress", Tag: "sites", Summary: "Update WordPress, plugins and themes after a database dump",
		In: wordPressUpdateIn{}, Out: wordPressTaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in wordPressUpdateIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.UpdateWordPress(ctx, p.User.ID, r.PathValue("name"), hosting.WordPressUpdate{Core: in.Core, Plugins: in.Plugins, Themes: in.Themes})
		if err != nil {
			wordPressTaskFail(log, w, err, "start WordPress update")

			return
		}

		writeJSON(w, http.StatusAccepted, toWordPressTaskJSON(st))
	}))

	mux.Op("POST /api/v1/sites/{name}/wordpress/auto-updates", openapi.Operation{
		ID: "setSiteWordPressAutoUpdates", Tag: "sites", Summary: "Turn WordPress's own auto-updates of plugins and themes on or off",
		In: wordPressAutoUpdatesIn{}, Out: wordPressTaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in wordPressAutoUpdatesIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.SetWordPressAutoUpdates(ctx, p.User.ID, r.PathValue("name"), hosting.WordPressAutoUpdates{Plugins: in.Plugins, Themes: in.Themes, Enable: in.Enable})
		if err != nil {
			wordPressTaskFail(log, w, err, "start WordPress auto-update change")

			return
		}

		writeJSON(w, http.StatusAccepted, toWordPressTaskJSON(st))
	}))

	mux.Op("GET /api/v1/sites/{name}/wordpress/dumps", openapi.Operation{
		ID: "listSiteWordPressDumps", Tag: "sites", Summary: "The database dumps the WordPress updates of the site wrote, newest first",
		Out: wordPressDumpsJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		l, err := svc.WordPressDumps(ctx, r.PathValue("name"))
		if err != nil {
			wordPressFail(log, w, err, "list WordPress dumps")

			return
		}

		out := wordPressDumpsJSON{Dumps: make([]wordPressDumpJSON, 0, len(l))}
		for _, d := range l {
			out.Dumps = append(out.Dumps, wordPressDumpJSON{Name: d.Name, Time: d.Time.UTC(), Size: d.Size})
		}

		writeJSON(w, http.StatusOK, out)
	}))

	// Reads a dump back into the site's database, replacing what is
	// there; confirm is the site's name. It overwrites a database, so it
	// also needs databases:delete.
	mux.Op("POST /api/v1/sites/{name}/wordpress/dumps/{dump}/restore", openapi.Operation{
		ID: "restoreSiteWordPressDump", Tag: "sites", Summary: "Read a WordPress update dump back into the site's database",
		In: wordPressRestoreIn{}, Out: wordPressTaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.wordpress:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !alsoAllowed(w, p, "databases:delete") {
			return
		}

		var in wordPressRestoreIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		st, err := svc.RestoreWordPressDump(ctx, p.User.ID, r.PathValue("name"), r.PathValue("dump"), in.Confirm)
		if err != nil {
			wordPressTaskFail(log, w, err, "start WordPress restore")

			return
		}

		writeJSON(w, http.StatusAccepted, toWordPressTaskJSON(st))
	}))
}

// wordPressUpdateIn names what an update updates: plugins and themes by
// slug, or ["all"].
type wordPressUpdateIn struct {
	Core    bool     `json:"core,omitempty"`
	Plugins []string `json:"plugins,omitempty"`
	Themes  []string `json:"themes,omitempty"`
}

// wordPressAutoUpdatesIn names the plugins and themes by slug whose
// auto-updates are turned on (enable) or off.
type wordPressAutoUpdatesIn struct {
	Plugins []string `json:"plugins,omitempty"`
	Themes  []string `json:"themes,omitempty"`
	Enable  bool     `json:"enable"`
}

// wordPressRestoreIn confirms a restore with the site's name.
type wordPressRestoreIn struct {
	Confirm string `json:"confirm"`
}

type wordPressDumpJSON struct {
	Name string    `json:"name"`
	Time time.Time `json:"time"`
	Size int64     `json:"size"`
}

type wordPressDumpsJSON struct {
	Dumps []wordPressDumpJSON `json:"dumps"`
}

// wordPressTaskJSON is a site's last WordPress task (ADR-0080). Log is
// its output, which the site user can change.
type wordPressTaskJSON struct {
	Kind    string     `json:"kind,omitempty"`
	State   string     `json:"state"`
	Started *time.Time `json:"started,omitempty"`
	Error   string     `json:"error,omitempty"`
	Log     string     `json:"log,omitempty"`
	// Update is the result of an update, per item.
	Update *agentapi.WPUpdateResult `json:"update,omitempty"`
}

// wordPressOverviewJSON is the last overview the panel read and the
// site's current task. Overview is missing until a first read succeeded;
// stale asks the client to read it again (no overview, or older than six
// hours). All values come from the site's WordPress and wordpress.org.
type wordPressOverviewJSON struct {
	Overview *agentapi.WPOverview `json:"overview,omitempty"`
	Checked  *time.Time           `json:"checked,omitempty"`
	Updates  int                  `json:"updates"`
	Stale    bool                 `json:"stale"`
	Task     wordPressTaskJSON    `json:"task"`
}

func toWordPressTaskJSON(st agentapi.WPTaskStatus) wordPressTaskJSON {
	out := wordPressTaskJSON{Kind: st.Kind, State: st.State, Error: st.Error, Log: st.Log, Update: st.Update}
	if !st.Started.IsZero() {
		t := st.Started.UTC()
		out.Started = &t
	}

	return out
}

func toWordPressOverviewJSON(o hosting.WordPressOverview) wordPressOverviewJSON {
	out := wordPressOverviewJSON{Overview: o.Overview, Stale: o.Stale, Task: toWordPressTaskJSON(o.Task)}
	if o.Overview != nil {
		t := o.Checked.UTC()
		out.Checked, out.Updates = &t, o.Overview.Updates()
	}

	return out
}

// wordPressTaskFail answers the errors of starting a task: another run
// of the site is going on (409), or the site holds no WordPress (412 from
// the agent, through dbFail).
func wordPressTaskFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	var ae *agentrpc.Error
	if errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict {
		writeError(w, http.StatusConflict, "wordpress_busy", "another WordPress run of this site is going on; try again when it has finished")

		return
	}

	wordPressFail(log, w, err, what)
}
