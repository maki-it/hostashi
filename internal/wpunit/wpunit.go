// SPDX-License-Identifier: AGPL-3.0-or-later

// Package wpunit runs the WordPress quick install of a site (ADR-0069):
// one oneshot unit hostashi-wp@<site>.service per site, from a fixed
// template, as the site user in the site's slice. Like deployunit, it
// writes drop-ins from typed, checked values only. The job and both
// passwords reach the run as systemd credentials (LoadCredential=), never
// as arguments or in a drop-in; the runner (`hostashi wp-run`, package
// wpcli) passes the passwords to WP-CLI on standard input. The template
// pulls in hostashi-wpcli-install.service, which puts the pinned phar in
// place first. The manager starts the unit without waiting and reports its
// state; it never runs WP-CLI or PHP itself.
package wpunit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/appunit"
	"github.com/maki-it/hostashi/internal/objcache"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/wpcli"
	"github.com/maki-it/hostashi/internal/wpinstall"
)

// Fixed places on a server.
const (
	DefaultUnitDir = "/etc/systemd/system"
	// DefaultCredDir holds job and passwords while a run needs them, root
	// only; systemd hands them to the unit.
	DefaultCredDir = "/run/hostashi-wp" //nolint:gosec // a directory, not a credential
	// DefaultTaskCredDir holds the jobs of the management tasks.
	DefaultTaskCredDir = "/run/hostashi-wp-task" //nolint:gosec // a directory, not a credential
	// DefaultLogDir holds <site>/wordpress.log, opened by systemd as root.
	DefaultLogDir = appunit.DefaultLogDir
	DefaultExe    = "/usr/bin/hostashi"
	// DropIn names the drop-in with the run.
	DropIn  = "60-hostashi-wp.conf"
	LogName = "wordpress.log"
	// TaskLogName is the log of the last management task (ADR-0080).
	TaskLogName = "wordpress-tasks.log"
	stateFile   = "state.json"
	// startGrace is how long a queued start may take before the run
	// counts as failed.
	startGrace = 5 * time.Minute
)

// Errors of the operations.
var (
	ErrBusy = errors.New("wpunit: a WordPress install of this site is running")
	// ErrNotEmpty: the document root holds files; the quick install never
	// writes over a site's files.
	ErrNotEmpty = errors.New("wpunit: the document root is not empty")
	// ErrNoConfig: the document root has no wp-config.php to change.
	ErrNoConfig = errors.New("wpunit: the document root has no wp-config.php")
)

// Controller drives systemd (phpctl's deploy controller on a server).
type Controller interface {
	DaemonReload(ctx context.Context) error
	ResetFailed(ctx context.Context, unit string) error
	StartNoBlock(ctx context.Context, unit string) error
	Stop(ctx context.Context, unit string) error
	Show(ctx context.Context, unit string, props ...string) (map[string]string, error)
}

// Site is the account of a site.
type Site struct {
	Home     string
	UID, GID uint32
	Slice    string
}

// Manager runs the installs. Set Dir, Site and Ctl.
type Manager struct {
	Dir     string // state, root 0700
	UnitDir string
	CredDir string
	LogDir  string
	Exe     string
	// Phar is the pinned phar; wpinstall.Path("", agentapi.WPCLI) unless
	// set.
	Phar   string
	Site   func(site string) (Site, error)
	Hidden func() []string
	Ctl    Controller
	Log    *slog.Logger
	// Tasks makes this the manager of the management tasks on an
	// installed WordPress (ADR-0080): unit hostashi-wp-task@<site>, its
	// own log and credentials, the job as the only credential.
	Tasks bool
	// Peer is the other manager (install or tasks): a run does not start
	// while the peer's unit runs for the same site.
	Peer *Manager
	now  func() time.Time

	mu sync.Mutex
}

// Unit is the install unit of a site.
func Unit(site string) string { return "hostashi-wp@" + site + ".service" }

// TaskUnit is the unit of a site's management tasks (ADR-0080).
func TaskUnit(site string) string { return "hostashi-wp-task@" + site + ".service" }

func (m *Manager) unit(site string) string {
	if m.Tasks {
		return TaskUnit(site)
	}

	return Unit(site)
}

func or(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func (m *Manager) unitDir() string { return or(m.UnitDir, DefaultUnitDir) }
func (m *Manager) credDir() string {
	if m.Tasks {
		return or(m.CredDir, DefaultTaskCredDir)
	}

	return or(m.CredDir, DefaultCredDir)
}
func (m *Manager) logDir() string { return or(m.LogDir, DefaultLogDir) }
func (m *Manager) exe() string    { return or(m.Exe, DefaultExe) }
func (m *Manager) phar() string   { return or(m.Phar, wpinstall.Path("", agentapi.WPCLI)) }

func (m *Manager) clock() time.Time {
	if m.now != nil {
		return m.now()
	}

	return time.Now()
}

func (m *Manager) log() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}

	return slog.New(slog.DiscardHandler)
}

// LogFile is the log of a site's last run.
func (m *Manager) LogFile(site string) string {
	name := LogName
	if m.Tasks {
		name = TaskLogName
	}

	return filepath.Join(m.logDir(), site, name)
}

func (m *Manager) load() (map[string]time.Time, error) {
	b, err := os.ReadFile(filepath.Join(m.Dir, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]time.Time{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("wpunit: state: %w", err)
	}

	st := map[string]time.Time{}
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("wpunit: state: %w", err)
	}

	return st, nil
}

func (m *Manager) save(st map[string]time.Time) error {
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("wpunit: state: %w", err)
	}

	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	if err := statefile.Write(m.Dir, stateFile, append(b, '\n')); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	return nil
}

// safePath allows plain absolute paths only: nothing systemd reads as a
// separator, quote, specifier or escape.
func safePath(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && !strings.ContainsAny(p, " \t\n\"'\\%$;&|<>`*?[](){}")
}

// DropInContent is the run of a site.
func (m *Manager) DropInContent(site string, acct Site) ([]byte, error) {
	if err := agentapi.ValidateSiteUser(site); err != nil {
		return nil, err
	}

	cred := filepath.Join(m.credDir(), site)
	for _, p := range []string{acct.Home, m.exe(), m.phar(), cred, m.LogFile(site)} {
		if !safePath(p) {
			return nil, fmt.Errorf("wpunit: invalid path %q", p)
		}
	}

	var b strings.Builder

	w := func(s ...string) { b.WriteString(strings.Join(s, "") + "\n") }

	adr := "ADR-0069"
	if m.Tasks {
		adr = "ADR-0080"
	}

	w("# Generated by hostashi for site ", site, " (", adr, "). Do not edit: changes are overwritten.")
	w("[Service]")
	w("WorkingDirectory=", acct.Home)
	w("ExecStart=")
	w("ExecStart=", m.exe(), " wp-run ", m.phar())

	creds := []string{wpcli.CredJob, wpcli.CredDBPass, wpcli.CredAdminPass}
	if m.Tasks {
		creds = creds[:1]
	}

	for _, c := range creds {
		w("LoadCredential=", c, ":", filepath.Join(cred, c))
	}

	w("StandardOutput=truncate:", m.LogFile(site))
	w("Environment=HOME=", acct.Home, " USER=", site, " LOGNAME=", site)

	return []byte(b.String()), nil
}

// Start writes the job, the credentials and the drop-ins and queues the
// unit's start (site.wordpress.install).
func (m *Manager) Start(ctx context.Context, req agentapi.WPInstallRequest) (agentapi.WPInstallStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	st, err := m.start(ctx, req.Site, func(acct Site) (map[string][]byte, error) {
		if !req.Reinstall {
			if err := checkEmpty(acct.Home, req.WebDir); err != nil {
				return nil, err
			}
		}

		job := wpcli.Job{
			WPInstall: req.Install, PHP: req.PHP, Path: docRoot(acct.Home, req.WebDir), Home: acct.Home, Domain: req.Domain,
			Clear: req.Reinstall,
		}
		if err := job.Validate(); err != nil {
			return nil, err
		}

		raw, err := json.Marshal(job)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		return map[string][]byte{wpcli.CredJob: raw, wpcli.CredDBPass: []byte(req.DBPassword), wpcli.CredAdminPass: []byte(req.AdminPassword)}, nil
	})
	if err == nil {
		m.log().InfoContext(ctx, "wordpress install started", "site", req.Site, "locale", req.Install.Locale)
	}

	return st, err
}

// StartClone queues the configuration of a cloned WordPress site
// (site.wordpress.clone, ADR-0070) in the same unit. The database
// passwords go into the dbpass credential as a JSON object.
func (m *Manager) StartClone(ctx context.Context, req agentapi.WPCloneRequest) (agentapi.WPInstallStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	st, err := m.start(ctx, req.Site, func(acct Site) (map[string][]byte, error) {
		job := wpcli.Job{Clone: &wpcli.CloneJob{
			PHP: req.PHP, Path: docRoot(acct.Home, req.WebDir), Home: acct.Home, URL: req.URL,
			From: req.From, Databases: req.Databases, Staging: req.Staging,
		}}
		if err := job.Clone.Validate(); err != nil {
			return nil, err
		}

		raw, err := json.Marshal(job)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		pw, err := json.Marshal(req.DBPasswords)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		// The unit loads every credential; the admin password is unused.
		return map[string][]byte{wpcli.CredJob: raw, wpcli.CredDBPass: pw, wpcli.CredAdminPass: nil}, nil
	})
	if err == nil {
		m.log().InfoContext(ctx, "wordpress clone configuration started", "site", req.Site)
	}

	return st, err
}

// StartDBConfig queues pointing the site's WordPress at a database of
// this server (site.wordpress.dbconfig) in the same unit. The password
// goes into the dbpass credential.
func (m *Manager) StartDBConfig(ctx context.Context, req agentapi.WPDBConfigRequest) (agentapi.WPInstallStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	st, err := m.start(ctx, req.Site, func(acct Site) (map[string][]byte, error) {
		job := wpcli.Job{DBConfig: &wpcli.DBConfigJob{
			PHP: req.PHP, Path: docRoot(acct.Home, req.WebDir), Home: acct.Home,
			Database: req.Database, User: req.User, Backup: req.Backup,
		}}
		if err := job.DBConfig.Validate(); err != nil {
			return nil, err
		}

		if c := inspect(acct.Home, req.WebDir); !c.config {
			return nil, ErrNoConfig
		}

		raw, err := json.Marshal(job)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		// The unit loads every credential; the admin password is unused.
		return map[string][]byte{wpcli.CredJob: raw, wpcli.CredDBPass: []byte(req.Password), wpcli.CredAdminPass: nil}, nil
	})
	if err == nil {
		m.log().InfoContext(ctx, "wordpress database configuration started", "site", req.Site, "database", req.Database)
	}

	return st, err
}

// StartDotEnv queues the .env step of a cloned Laravel or Symfony site
// (site.dotenv.clone, ADR-0070) in the same unit.
func (m *Manager) StartDotEnv(ctx context.Context, req agentapi.DotEnvCloneRequest) (agentapi.WPInstallStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	st, err := m.start(ctx, req.Site, func(acct Site) (map[string][]byte, error) {
		job := wpcli.Job{DotEnv: &wpcli.DotEnvJob{
			Home: acct.Home, Dir: wpcli.ProjectDir(req.WebDir), Kind: req.Kind, URL: req.URL, Databases: req.Databases,
		}}

		raw, err := json.Marshal(job)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		pw, err := json.Marshal(req.DBPasswords)
		if err != nil {
			return nil, fmt.Errorf("wpunit: %w", err)
		}

		return map[string][]byte{wpcli.CredJob: raw, wpcli.CredDBPass: pw, wpcli.CredAdminPass: nil}, nil
	})
	if err == nil {
		m.log().InfoContext(ctx, "clone .env step started", "site", req.Site, "kind", req.Kind)
	}

	return st, err
}

func docRoot(home, webDir string) string {
	path := home + "/" + sites.WebRootName
	if webDir != "" {
		path += "/" + webDir
	}

	return path
}

// start runs a job in the site's unit unless one runs: creds returns the
// credential files after its own checks.
func (m *Manager) start(ctx context.Context, site string, creds func(Site) (map[string][]byte, error)) (agentapi.WPInstallStatus, error) {
	acct, err := m.Site(site)
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	st, err := m.load()
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	unit := m.unit(site)

	props, err := m.Ctl.Show(ctx, unit, "ActiveState")
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	started, ok := st[site]
	if m.phase(props["ActiveState"], started, ok) == agentapi.DeployRunning {
		return agentapi.WPInstallStatus{}, ErrBusy
	}

	if busy, err := m.Peer.running(ctx, site); err != nil || busy {
		if err == nil {
			err = ErrBusy
		}

		return agentapi.WPInstallStatus{}, err
	}

	files, err := creds(acct)
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	if err := m.writeCreds(site, files); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	if err := m.writeUnit(ctx, site, acct); err != nil {
		m.removeCreds(site)

		return agentapi.WPInstallStatus{}, err
	}

	// The last run stays active (RemainAfterExit=) or failed: stop it,
	// so the start below runs again.
	if err := m.Ctl.Stop(ctx, unit); err != nil {
		m.removeCreds(site)

		return agentapi.WPInstallStatus{}, err
	}

	_ = m.Ctl.ResetFailed(ctx, unit)

	st[site] = m.clock().UTC()
	if err := m.save(st); err != nil {
		m.removeCreds(site)

		return agentapi.WPInstallStatus{}, err
	}

	if err := m.Ctl.StartNoBlock(ctx, unit); err != nil {
		m.removeCreds(site)

		return agentapi.WPInstallStatus{}, err
	}

	return agentapi.WPInstallStatus{Site: site, State: agentapi.DeployRunning}, nil
}

// maxConfig bounds the wp-config.php that inspect reads.
const maxConfig = 256 << 10

// cronOffRe finds DISABLE_WP_CRON set to true, as WP-CLI's config set
// --raw writes it (ADR-0080 part 3).
var cronOffRe = regexp.MustCompile(`(?mi)^\s*define\(\s*['"]DISABLE_WP_CRON['"]\s*,\s*true\s*\)`)

// dbNameRe finds DB_NAME in wp-config.php as WP-CLI writes it.
var dbNameRe = regexp.MustCompile(`define\(\s*['"]DB_NAME['"]\s*,\s*['"]([A-Za-z0-9_]{1,64})['"]\s*\)`)

// dbUserRe and dbHostRe find DB_USER and DB_HOST in wp-config.php; values
// with quotes or code in them are not read.
var (
	dbUserRe = regexp.MustCompile(`define\(\s*['"]DB_USER['"]\s*,\s*['"]([A-Za-z0-9_.@-]{1,80})['"]\s*\)`)
	dbHostRe = regexp.MustCompile(`define\(\s*['"]DB_HOST['"]\s*,\s*['"]([A-Za-z0-9_.:/\[\]-]{1,255})['"]\s*\)`)
)

// redisPathRe finds WP_REDIS_PATH in wp-config.php (ADR-0080 part 5).
var redisPathRe = regexp.MustCompile(`(?m)^\s*define\(\s*['"]WP_REDIS_PATH['"]\s*,\s*['"]([^'"\n]{1,200})['"]\s*\)`)

// configState is what inspect reads.
type configState struct {
	installed, empty bool
	// config: the document root has a regular wp-config.php.
	config         bool
	db             string
	dbUser, dbHost string
	cronOff        bool
	// redisPath is WP_REDIS_PATH, the socket Redis Object Cache uses.
	redisPath string
}

// inspect looks at the site's document root: whether it holds WordPress,
// whether it is empty, and the database and settings its wp-config.php
// names. Links are never followed; anything it cannot read counts as not
// there.
func inspect(home, webDir string) configState {
	if checkEmpty(home, webDir) == nil {
		return configState{empty: true}
	}

	root, err := os.OpenRoot(home)
	if err != nil {
		return configState{}
	}
	defer root.Close()

	dir := sites.WebRootName
	if webDir != "" {
		dir += "/" + webDir
	}

	regular := func(name string) bool {
		fi, err := root.Lstat(dir + "/" + name)

		return err == nil && fi.Mode().IsRegular()
	}

	c := configState{installed: regular("wp-config.php") || regular("wp-includes/version.php"), config: regular("wp-config.php")}
	if !c.config {
		return c
	}

	f, err := root.OpenFile(dir+"/wp-config.php", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return c
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, maxConfig))
	if err != nil {
		return c
	}

	if m := dbNameRe.FindSubmatch(b); m != nil && agentapi.ValidateDBName(string(m[1])) == nil {
		c.db = string(m[1])
	}

	if m := dbUserRe.FindSubmatch(b); m != nil {
		c.dbUser = string(m[1])
	}

	if m := dbHostRe.FindSubmatch(b); m != nil {
		c.dbHost = string(m[1])
	}

	if m := redisPathRe.FindSubmatch(b); m != nil {
		c.redisPath = string(m[1])
	}

	c.cronOff = cronOffRe.Match(b)

	return c
}

// checkEmpty refuses a document root with anything in it. A missing one
// is fine: WP-CLI creates it. Links are not followed.
func checkEmpty(home, webDir string) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}
	defer root.Close()

	p := sites.WebRootName
	if webDir != "" {
		p += "/" + webDir
	}

	fi, err := root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	if !fi.IsDir() {
		return ErrNotEmpty
	}

	f, err := root.Open(p)
	if err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}
	defer f.Close()

	names, err := f.Readdirnames(1)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("wpunit: %w", err)
	}

	if len(names) > 0 {
		return ErrNotEmpty
	}

	return nil
}

func (m *Manager) writeCreds(site string, files map[string][]byte) error {
	if err := os.MkdirAll(m.credDir(), 0o700); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	dir := filepath.Join(m.credDir(), site)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	for name, data := range files {
		if err := writeFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return err
		}
	}

	return nil
}

func (m *Manager) removeCreds(site string) { _ = os.RemoveAll(filepath.Join(m.credDir(), site)) }

func (m *Manager) writeUnit(ctx context.Context, site string, acct Site) error {
	content, err := m.DropInContent(site, acct)
	if err != nil {
		return err
	}

	var hidden []string
	if m.Hidden != nil {
		hidden = m.Hidden()
	}

	if err := os.MkdirAll(filepath.Join(m.logDir(), site), 0o700); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	dir := filepath.Join(m.unitDir(), m.unit(site)+".d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	slice := appunit.SliceDropInContent(site, appunit.Site{Home: acct.Home, UID: acct.UID, Slice: acct.Slice}, hidden)
	if err := writeFile(filepath.Join(dir, appunit.SliceDropIn), slice, 0o644); err != nil {
		return err
	}

	if err := writeFile(filepath.Join(dir, DropIn), content, 0o644); err != nil {
		return err
	}

	return m.Ctl.DaemonReload(ctx)
}

// running reports whether this manager's unit runs for site; a nil
// manager runs nothing.
func (m *Manager) running(ctx context.Context, site string) (bool, error) {
	if m == nil {
		return false, nil
	}

	st, err := m.load()
	if err != nil {
		return false, err
	}

	props, err := m.Ctl.Show(ctx, m.unit(site), "ActiveState")
	if err != nil {
		return false, err
	}

	started, ok := st[site]

	return m.phase(props["ActiveState"], started, ok) == agentapi.DeployRunning, nil
}

// phase maps the unit's ActiveState to the run's state, as in deployunit.
func (m *Manager) phase(state string, started time.Time, ok bool) string {
	switch state {
	case "activating", "deactivating", "reloading":
		return agentapi.DeployRunning
	case "active":
		return agentapi.DeploySucceeded
	case "failed":
		return agentapi.DeployFailed
	}

	if ok && m.clock().Sub(started) < startGrace {
		return agentapi.DeployRunning
	}

	return agentapi.DeployUnknown
}

// Status reports the last run of a site (site.wordpress.status). A
// finished run has its credentials deleted.
func (m *Manager) Status(ctx context.Context, req agentapi.WPStatusRequest) (agentapi.WPInstallStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	acct, err := m.Site(req.Site)
	if err != nil {
		return agentapi.WPInstallStatus{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	out := agentapi.WPInstallStatus{Site: req.Site, State: agentapi.WPNone}
	c := inspect(acct.Home, req.WebDir)
	out.Installed, out.Empty, out.Database, out.CronOff = c.installed, c.empty, c.db, c.cronOff
	out.Config, out.DBUser, out.DBHost = c.config, c.dbUser, c.dbHost
	out.ObjectCacheSocket = c.redisPath != "" && c.redisPath == objcache.DefaultSocketDir+"/"+req.Site+"/valkey.sock"

	if out.Installed {
		out.PurgePlugin, out.ObjectCacheDropIn = pluginStates(acct.Home, req.WebDir)
	}

	st, err := m.load()
	if err != nil {
		return out, err
	}

	started, ok := st[req.Site]
	if !ok {
		return out, nil
	}

	props, err := m.Ctl.Show(ctx, m.unit(req.Site), "ActiveState", "Result")
	if err != nil {
		return out, err
	}

	phase := m.phase(props["ActiveState"], started, true)
	if phase == agentapi.DeployRunning {
		out.State = agentapi.DeployRunning
		out.Log = tail(m.LogFile(req.Site))

		return out, nil
	}

	m.removeCreds(req.Site)

	// WordPress was installed but is gone, for example deleted in the
	// file manager: the site counts as never installed again. A failed
	// run keeps its error and log; the panel offers the install below it.
	if phase == agentapi.DeploySucceeded && !out.Installed {
		return out, nil
	}

	switch phase {
	case agentapi.DeploySucceeded:
		out.State = agentapi.DeploySucceeded
	case agentapi.DeployFailed:
		out.State, out.Error = agentapi.DeployFailed, failReason(props["Result"])
	default:
		out.State, out.Error = agentapi.DeployFailed, "the run did not start"
	}

	out.Log = tail(m.LogFile(req.Site))

	return out, nil
}

func failReason(result string) string {
	switch result {
	case "timeout":
		return "the run took too long"
	case "exit-code":
		return "a step failed, see the log"
	case "signal", "core-dump":
		return "the run was killed"
	case "oom-kill":
		return "the run ran out of memory"
	}

	return "the run failed (" + result + ")"
}

// tail is the end of the log, valid UTF-8.
func tail(name string) string {
	f, err := os.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()

	if fi, err := f.Stat(); err == nil && fi.Size() > agentapi.MaxWPLog {
		_, _ = f.Seek(-agentapi.MaxWPLog, io.SeekEnd)
	}

	b, _ := io.ReadAll(io.LimitReader(f, agentapi.MaxWPLog))

	return strings.ToValidUTF8(string(b), "")
}

func writeFile(name string, data []byte, mode os.FileMode) error {
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, data) {
		if err := os.Chmod(name, mode); err != nil {
			return fmt.Errorf("wpunit: %w", err)
		}

		return nil
	}

	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	if err := os.Chmod(tmp, mode); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	if err := os.Rename(tmp, name); err != nil {
		return fmt.Errorf("wpunit: %w", err)
	}

	return nil
}

// Remove stops a deleted site's install and removes its drop-ins,
// credentials and state.
func (m *Manager) Remove(ctx context.Context, site string) error {
	if err := agentapi.ValidateSiteUser(site); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.Ctl.Stop(ctx, m.unit(site)); err != nil {
		m.log().WarnContext(ctx, "stop wordpress unit of deleted site", "site", site, "unit", m.unit(site), "err", err)
	}

	dir := filepath.Join(m.unitDir(), m.unit(site)+".d")
	for _, f := range []string{appunit.SliceDropIn, DropIn} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("wpunit: %w", err)
		}
	}

	_ = os.Remove(dir)

	m.removeCreds(site)

	if m.Tasks {
		if err := m.saveKind(site, ""); err != nil {
			return err
		}
	}

	st, err := m.load()
	if err != nil {
		return err
	}

	if _, ok := st[site]; ok {
		delete(st, site)

		if err := m.save(st); err != nil {
			return err
		}
	}

	return m.Ctl.DaemonReload(ctx)
}

// pluginStates compares the must-use plugin in the document root with the
// one Hostashi writes (anything it cannot read counts as changed) and
// names the object cache drop-in.
func pluginStates(home, webDir string) (purge, dropIn string) {
	hr, err := os.OpenRoot(home)
	if err != nil {
		return "", ""
	}
	defer hr.Close()

	dir := sites.WebRootName
	if webDir != "" {
		dir += "/" + webDir
	}

	// Inside the home: a link cannot lead out of it.
	root, err := hr.OpenRoot(dir)
	if err != nil {
		return "", ""
	}
	defer root.Close()

	purge, err = wpcli.MUPluginState(root, home)
	if err != nil {
		purge = "changed"
	}

	dropIn, err = wpcli.DropInName(root)
	if err != nil {
		dropIn = agentapi.WPDropInUnknown
	}

	return purge, dropIn
}
