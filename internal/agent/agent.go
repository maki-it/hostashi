// SPDX-License-Identifier: AGPL-3.0-or-later

// Package agent is the privileged side: hostashi agent runs as root, has no
// network listener and only executes the typed operations in agentapi.
package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/appunit"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/certs"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpscan"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/cronjobs"
	"github.com/maki-it/hostashi/internal/dbjob"
	"github.com/maki-it/hostashi/internal/deployunit"
	"github.com/maki-it/hostashi/internal/f2bctl"
	"github.com/maki-it/hostashi/internal/f2bproxies"
	"github.com/maki-it/hostashi/internal/f2bwplogin"
	"github.com/maki-it/hostashi/internal/filesunit"
	"github.com/maki-it/hostashi/internal/firewall"
	"github.com/maki-it/hostashi/internal/hoststats"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/logrotate"
	"github.com/maki-it/hostashi/internal/mailunit"
	"github.com/maki-it/hostashi/internal/mariadb"
	"github.com/maki-it/hostashi/internal/migratekey"
	"github.com/maki-it/hostashi/internal/netaddrs"
	"github.com/maki-it/hostashi/internal/nodeinstall"
	"github.com/maki-it/hostashi/internal/objcache"
	"github.com/maki-it/hostashi/internal/pagecache"
	"github.com/maki-it/hostashi/internal/pages"
	"github.com/maki-it/hostashi/internal/pgclient"
	"github.com/maki-it/hostashi/internal/php"
	"github.com/maki-it/hostashi/internal/phpctl"
	"github.com/maki-it/hostashi/internal/phpinstall"
	"github.com/maki-it/hostashi/internal/phpreq"
	"github.com/maki-it/hostashi/internal/purgeunit"
	"github.com/maki-it/hostashi/internal/pythoninstall"
	"github.com/maki-it/hostashi/internal/resticctl"
	"github.com/maki-it/hostashi/internal/scanunit"
	"github.com/maki-it/hostashi/internal/sitelogs"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/siteslice"
	"github.com/maki-it/hostashi/internal/sitestats"
	"github.com/maki-it/hostashi/internal/sitetraffic"
	"github.com/maki-it/hostashi/internal/snippet"
	"github.com/maki-it/hostashi/internal/sshaccess"
	"github.com/maki-it/hostashi/internal/sysconf"
	"github.com/maki-it/hostashi/internal/sysuser"
	"github.com/maki-it/hostashi/internal/typo3unit"
	"github.com/maki-it/hostashi/internal/web"
	"github.com/maki-it/hostashi/internal/webctl"
	"github.com/maki-it/hostashi/internal/wpunit"
)

// DefaultStateDir holds the agent's own state (the site registry). It is a
// sibling of the web process's /var/lib/hostashi, not a child: the web
// process owns that directory and could replace anything below it.
const DefaultStateDir = "/var/lib/hostashi-agent"

// Config is the agent configuration.
type Config struct {
	Socket    string // socket path, its directory must exist with mode 0750 or stricter
	ServeUser string // only this user (and root) may call the agent
	StateDir  string // root-owned, mode 0700; default DefaultStateDir
	Version   string
	Log       *slog.Logger

	// Sites serves the site operations. Run builds it from StateDir if nil;
	// NewServer registers no site operations without it.
	Sites *sites.Manager

	// Web serves web.apply. Run builds it from StateDir if nginx is
	// installed; without it the operation answers failed_precondition.
	Web *web.Reconciler

	// PHP runs the sites' PHP-FPM pools for web.apply. Run builds it from
	// StateDir; without it a site with PHP is refused.
	PHP *php.Manager

	// Certs keeps the sites' TLS keys and certificates. Run builds it from
	// StateDir; without it tls.* and sites with TLS are refused.
	Certs *certs.Store

	// PanelPort is the HTTPS port of the panel's own address (ADR-0023);
	// 0 means DefaultPanelPort, 443 shares the sites' port (ADR-0042).
	PanelPort int

	// DBToolPort is the HTTPS port of the web database tool (ADR-0038);
	// 0 serves no tool.
	DBToolPort int

	// DB manages the sites' MariaDB databases. Run builds it from StateDir;
	// without it db.* answer failed_precondition.
	DB *mariadb.Manager

	// DBToolDir is the ticket directory of the web database tool
	// (ADR-0038); empty means agentapi.DBToolTicketDir.
	DBToolDir string
	// DBToolUnits restarts the tool's pool for the external database
	// servers; nil: none (ADR-0041 addendum 1).
	DBToolUnits DBToolUnits

	// Backup serves backup.*. Run builds it with the fixed paths of a
	// server; without it the operations answer failed_precondition.
	Backup *backup.Agent

	// InstanceMigration writes the key line for moving this instance to a
	// new server (ADR-0094). Run builds it with the fixed directory; nil:
	// instance.migration.* answer failed_precondition.
	InstanceMigration *migratekey.Keys
	// InstanceSource keeps the new server's key and the old server's
	// pinned host key (ADR-0094). Run builds it below StateDir; nil:
	// instance.source.* answer failed_precondition.
	InstanceSource *cpsource.Source
	// InstanceImport starts and reports the job that fetches the old
	// panel's state (ADR-0094). Run builds it below StateDir; nil:
	// instance.import.* answer failed_precondition.
	InstanceImport *instancemig.ImportAgent
	// InstanceFiles starts and reports the jobs that copy the sites'
	// homes from the old server (ADR-0094). Run builds it when nil.
	InstanceFiles *cpimport.Agent

	// CloudPanel keeps the migration source (ADR-0026). Run builds it below
	// StateDir; without it cloudpanel.* answer failed_precondition.
	CloudPanel *cpsource.Source
	// CloudPanelImport starts the import jobs (ADR-0026). Run builds it
	// below StateDir with CloudPanel; without it cloudpanel.import answers
	// failed_precondition.
	CloudPanelImport *cpimport.Agent
	// CloudPanelScan starts the scan jobs (ADR-0026 Addendum 1). Run
	// builds it when nil.
	CloudPanelScan *cpscan.Agent

	// DBJobs imports and exports databases on external servers (ADR-0041
	// addendum 1). Run builds it below StateDir; without it db.remote.*
	// answer failed_precondition.
	DBJobs *dbjob.Agent

	// Pages keeps the maintenance and parking pages (ADR-0027). Run builds
	// it at PagesDir; without it page.* answer failed_precondition.
	Pages *pages.Store

	// Cron keeps the sites' cron jobs as systemd units (ADR-0028). Run
	// builds it; without it cron.* answer failed_precondition.
	Cron *cronjobs.Manager

	// SSH keeps the sites' SSH keys and login shells (ADR-0032). Run builds
	// it; without it ssh.apply answers failed_precondition.
	SSH *sshaccess.Manager

	// Slices keeps the sites' slices with their limits (ADR-0015). Run
	// builds it on /etc/systemd/system; without it site.limits.* answer
	// failed_precondition.
	Slices *siteslice.Manager

	// Disk caches the sites' disk usage for metrics.snapshot; Run fills it
	// every agentapi.DiskEvery. Nil: an empty cache.
	Disk *sitestats.DiskCache
	// CgroupRoot is where cgroup v2 is mounted; empty means
	// sitestats.DefaultCgroupRoot.
	CgroupRoot string
	// Logs reads the sites' logs (ADR-0053); nil: site.logs.read fails.
	Logs *sitelogs.Reader
	// LogRotate is the logrotate file that logs.retention.set writes;
	// empty: the operation fails. LogRotateConfig fills in the paths.
	LogRotate string
	// ProxyIgnore keeps the sites' trusted proxies (ADR-0059) out of
	// fail2ban's bans; nil leaves fail2ban alone. Run sets it when
	// fail2ban's jail.d directory exists.
	ProxyIgnore *f2bproxies.File
	// WPLoginJail is fail2ban's WordPress login jail (ADR-0021 addendum
	// 1); nil leaves it alone. Run sets it when fail2ban's jail.d
	// directory exists.
	WPLoginJail *f2bwplogin.File
	// AuthFiles writes the sites' password files (ADR-0066); nil refuses
	// sites with password protection. Run sets it with the nginx workers'
	// group.
	AuthFiles *web.AuthFiles

	// Quota sets and reads the sites' disk limits (ADR-0015). Nil: the
	// running kernel (KernelQuota).
	Quota QuotaFS

	// Firewall keeps the panel's firewall rules (ADR-0034). Run builds it
	// with the fixed paths; without it firewall.* answer
	// failed_precondition.
	Firewall *firewall.Manager

	// Fail2ban reads the Hostashi jails and lifts bans (ADR-0078). Run
	// sets the real client; without it fail2ban.* answer
	// failed_precondition.
	Fail2ban *f2bctl.Controller

	// panelACL hands the panel allowlist to nginx on port 443 (ADR-0042);
	// Run sets it up.
	panelACL *panelACL

	// PHPInstall installs more PHP versions through the fixed install unit
	// (ADR-0036). Run builds it; without it php.install answers
	// failed_precondition.
	PHPInstall *phpinstall.Manager

	// PGClient installs the PostgreSQL client tools through the fixed
	// install unit (ADR-0051). Run builds it; without it pg.client.*
	// answer failed_precondition.
	PGClient *pgclient.Manager

	// NodeInstall installs the pinned Node.js builds through the fixed
	// install unit (ADR-0054). Run builds it; without it node.* answer
	// failed_precondition.
	NodeInstall *nodeinstall.Manager
	// PythonInstall installs the pinned CPython builds through the fixed
	// install unit (ADR-0061). Run builds it; without it python.* answer
	// failed_precondition.
	PythonInstall *pythoninstall.Manager

	// PageCache keeps the sites' page cache directories (ADR-0046). Run
	// builds it for nginx's worker user; without it a page cache is
	// refused.
	PageCache *pagecache.Dirs
	// PurgeUnits keeps the page cache purge units of WordPress sites
	// (ADR-0080 part 4). Run builds it; without it no unit is kept.
	PurgeUnits *purgeunit.Manager
	// ObjectCache runs the sites' object caches (ADR-0045). Run builds it below
	// StateDir; without it cache.* answer failed_precondition.
	ObjectCache *objcache.Manager
	// Apps runs the apps of Node.js sites (ADR-0054). Run builds it below
	// StateDir; without it site.app.* answer failed_precondition.
	Apps *appunit.Manager
	// Deploy runs the sites' Git deploys (ADR-0062). Run builds it below
	// StateDir; without it site.deploy.* answer failed_precondition.
	Deploy *deployunit.Manager
	// WordPress runs the quick installs (ADR-0069).
	WordPress *wpunit.Manager
	// WordPressTasks runs the management tasks on an installed WordPress
	// (ADR-0080); Run builds it next to WordPress, as its peer.
	WordPressTasks *wpunit.Manager
	// TYPO3 runs the tasks on the sites' TYPO3 (ADR-0102). Run builds it
	// below StateDir; without it site.typo3.task.start answers
	// failed_precondition.
	TYPO3 *typo3unit.Manager
	// Scan runs the sites' malware scans and Engine installs ClamAV
	// (ADR-0064). Run builds both; without them site.scan.* and
	// scan.engine.* answer failed_precondition.
	Scan   *scanunit.Manager
	Engine *scanunit.Engine
	// Mail installs Postfix for the sites' email (ADR-0097); Run builds
	// it. Without it mail.engine.* answer failed_precondition.
	Mail *mailunit.Engine
	// Realtime keeps the optional real-time mode in step with the sites
	// (ADR-0064); without it scan.realtime.poll answers
	// failed_precondition.
	Realtime *scanunit.Realtime

	// Files starts the sites' file manager sockets (ADR-0040). Run builds
	// it; without it files.open answers failed_precondition.
	Files *filesunit.Manager

	// Doctor overrides what doctor.run reads, for tests. The zero value
	// reads the server.
	Doctor DoctorEnv

	// adminUID is the caller that may add and remove storage pools: root,
	// except in unprivileged tests.
	adminUID uint32

	// Services reads and drives the units of the service catalog and Host
	// reads the server's counters (ADR-0052); nil turns the operations off.
	// Run sets the production ones.
	Services ServiceCtl
	Host     HostReader

	// System reaches timedated, hostnamed and logind (ADR-0060); nil turns
	// the system.* operations off. Run sets the production one.
	System SystemCtl
}

// DefaultPanelPort is the panel's HTTPS port (ADR-0023).
const DefaultPanelPort = 8443

// PanelSocket is the panel's Unix socket that nginx proxies to. systemd
// creates it (hostashi-panel.socket) for hostashi and www-data only.
const PanelSocket = "/run/hostashi-panel.sock"

// DBToolSocket is the FastCGI socket of the web database tool's PHP-FPM
// (packaging/adminer), DBToolRoot its files (ADR-0038).
const (
	DBToolSocket = "/run/hostashi-adminer-fpm/fpm.sock"
	DBToolRoot   = "/usr/share/hostashi/adminer"
)

// ErrNotRoot is returned when the agent is started without root.
var ErrNotRoot = errors.New("agent must run as root")

// CheckEUID refuses to start the agent unless it runs as root.
func CheckEUID(euid int) error {
	if euid != 0 {
		return ErrNotRoot
	}

	return nil
}

// lookupUser is replaced in tests.
var lookupUser = user.Lookup

// serveIdentity resolves the uid that may call the agent and the gid that
// owns the socket.
func serveIdentity(name string) (uid uint32, gid int, err error) {
	if name == "" || name == "root" {
		return 0, 0, fmt.Errorf("serve user must be a dedicated unprivileged user, got %q", name)
	}

	u, err := lookupUser(name)
	if err != nil {
		return 0, 0, fmt.Errorf("serve user %q: %w", name, err)
	}

	id, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("serve user %q: bad uid %q", name, u.Uid)
	}

	if id == 0 {
		return 0, 0, fmt.Errorf("serve user %q has uid 0", name)
	}

	g, err := strconv.ParseUint(u.Gid, 10, 31)
	if err != nil {
		return 0, 0, fmt.Errorf("serve user %q: bad gid %q", name, u.Gid)
	}

	return uint32(id), int(g), nil
}

// NewServer builds the RPC server with all operations registered.
// Callers allowed: root (for the local CLI) and the serve user.
func NewServer(cfg Config, serveUID uint32) *agentrpc.Server {
	s := agentrpc.NewServer(agentrpc.AllowUIDs(0, serveUID), agentrpc.Options{Log: cfg.Log})
	agentrpc.Handle(s, agentapi.Ping, func(_ context.Context, c agentrpc.Caller, _ agentapi.PingRequest) (agentapi.PingResponse, error) {
		return agentapi.PingResponse{CallerUID: c.UID, Version: cfg.Version}, nil
	})
	agentrpc.Handle(s, agentapi.ServerAddrs, func(context.Context, agentrpc.Caller, agentapi.ServerAddrsRequest) (agentapi.ServerAddrsResponse, error) {
		addrs, err := netaddrs.Public()
		if err != nil {
			return agentapi.ServerAddrsResponse{}, err
		}

		out := agentapi.ServerAddrsResponse{Addrs: make([]string, 0, len(addrs))}
		for _, a := range addrs {
			out.Addrs = append(out.Addrs, a.String())
		}

		return out, nil
	})

	var h *siteOps

	if cfg.Sites != nil {
		log := cfg.Log
		if log == nil {
			log = slog.New(slog.DiscardHandler)
		}

		h = &siteOps{m: cfg.Sites, backup: cfg.Backup, web: cfg.Web, php: cfg.PHP, certs: cfg.Certs, db: cfg.DB, pages: cfg.Pages, cron: cfg.Cron, ssh: cfg.SSH, quota: cfg.Quota, slices: cfg.Slices, phpi: cfg.PHPInstall, cache: cfg.PageCache, purge: cfg.PurgeUnits, objc: cfg.ObjectCache, apps: cfg.Apps, deploy: cfg.Deploy, wp: cfg.WordPress, wptask: cfg.WordPressTasks, typo3: cfg.TYPO3, scan: cfg.Scan, engine: cfg.Engine, realtime: cfg.Realtime, host: cfg.Host, files: cfg.Files, logs: cfg.Logs, logrotate: cfg.LogRotate, f2b: cfg.ProxyIgnore, wplogin: cfg.WPLoginJail, auth: cfg.AuthFiles, log: log}
		h.acl = cfg.panelACL

		if cfg.PHP != nil && cfg.PHP.Hidden == nil {
			cfg.PHP.Hidden = cfg.Sites.HiddenPaths
		}

		h.register(s)
		h.registerPools(s, cfg.adminUID)

		if cfg.Backup != nil && cfg.Backup.Space == nil {
			cfg.Backup.Space = h.freeSpace
		}

		disk, root := cfg.Disk, cfg.CgroupRoot
		if disk == nil {
			disk = &sitestats.DiskCache{}
		}

		if root == "" {
			root = sitestats.DefaultCgroupRoot
		}

		var (
			traffic  *sitetraffic.Counter
			requests *phpreq.Reader
		)

		if cfg.Logs != nil {
			traffic = &sitetraffic.Counter{Dir: cfg.Logs.SiteLogDir, Open: cfg.Logs.OpenFile}
			requests = &phpreq.Reader{Dir: cfg.Logs.PHPLogDir}
		}

		(&statsOps{h: h, disk: disk, cgroupRoot: root, traffic: traffic, requests: requests}).register(s)
	}

	toolLog := cfg.Log
	if toolLog == nil {
		toolLog = slog.New(slog.DiscardHandler)
	}

	tool := newDBTool(cfg.DB, cfg.DBToolDir, toolLog)
	tool.units = cfg.DBToolUnits
	tool.register(s)

	denv := cfg.Doctor
	if denv.Backup == nil && cfg.Backup != nil {
		denv.Backup = cfg.Backup
	}

	registerDoctor(s, denv, cfg.StateDir, h, cfg.Firewall, cfg.NodeInstall, cfg.Fail2ban, cfg.Mail, cfg.DBToolPort > 0)
	registerBackup(s, cfg.Backup)
	registerCloudPanel(s, cfg.CloudPanel, cfg.CloudPanelImport, cfg.CloudPanelScan)
	registerInstanceMigration(s, cfg.InstanceMigration)
	registerInstanceSource(s, cfg.InstanceSource)
	registerInstanceImport(s, cfg.InstanceImport, cfg.Certs, cfg.Backup)
	registerInstanceFiles(s, cfg.InstanceFiles, cfg.DB)
	registerDBJobs(s, cfg.DBJobs)
	registerFirewall(s, cfg.Firewall)
	registerMail(s, cfg.Mail)
	registerFail2ban(s, cfg.Fail2ban, cfg.Log)
	registerPHPInstall(s, cfg.PHPInstall, cfg.PHP)
	registerPGClient(s, cfg.PGClient)
	registerNodeInstall(s, cfg.NodeInstall, cfg.Apps)

	var pythonUsers func(string) ([]string, error)
	if cfg.Apps != nil {
		pythonUsers = cfg.Apps.PythonUsers
	}

	registerPythonInstall(s, cfg.PythonInstall, pythonUsers)

	svcLog := cfg.Log
	if svcLog == nil {
		svcLog = slog.New(slog.DiscardHandler)
	}

	registerServices(s, &serviceOps{ctl: cfg.Services, host: cfg.Host, h: h, web: cfg.Web, log: svcLog})
	registerSystem(s, &systemOps{ctl: cfg.System, log: svcLog, now: time.Now, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }})

	return s
}

// siteOps serves the site and web operations. mu orders site.delete against
// web.apply, so a site cannot lose its home while a virtual host or a PHP
// pool is being built for it.
type siteOps struct {
	m        *sites.Manager
	backup   *backup.Agent
	web      *web.Reconciler
	php      *php.Manager
	phpi     *phpinstall.Manager
	certs    *certs.Store
	db       *mariadb.Manager
	pages    *pages.Store
	cron     *cronjobs.Manager
	ssh      *sshaccess.Manager
	quota    QuotaFS
	slices   *siteslice.Manager
	cache    *pagecache.Dirs
	purge    *purgeunit.Manager
	objc     *objcache.Manager
	apps     *appunit.Manager
	deploy   *deployunit.Manager
	wp       *wpunit.Manager
	wptask   *wpunit.Manager
	typo3    *typo3unit.Manager
	scan     *scanunit.Manager
	engine   *scanunit.Engine
	realtime *scanunit.Realtime
	host     HostReader // for the RAM hint of the malware scan
	files    *filesunit.Manager
	logs     *sitelogs.Reader
	// logrotate is the file of logs.retention.set (ADR-0053).
	logrotate string
	// f2b is fail2ban's never-ban file of trusted proxies (ADR-0059).
	f2b *f2bproxies.File
	// wplogin writes fail2ban's WordPress login jail (ADR-0021 addendum 1).
	wplogin *f2bwplogin.File
	// auth writes the sites' password files (ADR-0066).
	auth *web.AuthFiles
	log  *slog.Logger
	mu   sync.Mutex
	// acl hands the panel allowlist to nginx on 443; nil for none.
	acl *panelACL
	// sweepMu keeps the background deletes of purged caches apart.
	sweepMu sync.Mutex
	// localAddrs are the addresses a reverse proxy site must not reach
	// (ADR-0054); nil uses the interfaces' addresses.
	localAddrs func() ([]netip.Addr, error)
}

// register adds the operations. Only the errors listed in the map functions
// reach the caller with a code; everything else becomes "internal error".
func (h *siteOps) register(s *agentrpc.Server) {
	m := h.m

	agentrpc.Handle(s, agentapi.SiteCreate, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteCreateRequest) (agentapi.SiteInfo, error) {
		site, err := m.Create(ctx, req.User, req.Pool)
		if err != nil {
			return agentapi.SiteInfo{}, mapSiteError(err)
		}

		return siteInfo(site), nil
	})

	agentrpc.Handle(s, agentapi.SiteDelete, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteDeleteRequest) (agentapi.SiteDeleteResponse, error) {
		h.mu.Lock()
		defer h.mu.Unlock()

		site, home, siteErr := h.site(req.User)

		if h.web != nil {
			cur, _, err := h.web.Current()
			if err != nil {
				return agentapi.SiteDeleteResponse{}, err
			}

			// A site that stays as a redirect or reverse proxy does not
			// use its account (ADR-0054 addendum 3).
			if cur.Users()[req.User] && (!req.AccountOnly || !h.webOnlyIn(cur, req.User)) {
				return agentapi.SiteDeleteResponse{}, &agentrpc.Error{
					Code: agentrpc.CodePrecondition, Message: "site still has a virtual host, remove it with web.apply first",
				}
			}
		}

		if h.php != nil {
			pools, err := h.php.Current()
			if err != nil {
				return agentapi.SiteDeleteResponse{}, err
			}

			if _, ok := pools[req.User]; ok {
				return agentapi.SiteDeleteResponse{}, &agentrpc.Error{
					Code: agentrpc.CodePrecondition, Message: "site still has a PHP pool, remove it with web.apply first",
				}
			}
		}

		if h.db != nil && h.db.SiteHasDatabases(req.User) {
			return agentapi.SiteDeleteResponse{}, &agentrpc.Error{
				Code: agentrpc.CodePrecondition, Message: "site still has databases, remove them with db.delete first",
			}
		}

		// The app runs as the site user too (ADR-0054).
		if h.apps != nil {
			if err := h.apps.Remove(ctx, req.User); err != nil {
				return agentapi.SiteDeleteResponse{}, fmt.Errorf("stop app of site %s: %w", req.User, err)
			}
		}

		// The helper runs as the site user; it must be gone before the
		// user is. Opening the files again starts it anew.
		if h.files != nil {
			if err := h.files.Remove(ctx, req.User); err != nil {
				return agentapi.SiteDeleteResponse{}, fmt.Errorf("stop file manager of site %s: %w", req.User, err)
			}
		}

		// Everything that runs as the site user must end before the
		// account goes: userdel refuses a user with processes, and the
		// delete would stop in state deleting. The object cache (Valkey)
		// runs as long as the site exists, so it goes first; then the
		// units of cron jobs, deploys, WordPress and scans, so no timer
		// starts one again; then whatever still runs in the site's slice
		// or its user's slice (a running cron job, SSH and SFTP sessions).
		if h.objc != nil {
			if err := h.objc.Remove(ctx, req.User); err != nil {
				return agentapi.SiteDeleteResponse{}, fmt.Errorf("stop object cache of site %s: %w", req.User, err)
			}
		}

		if h.cron != nil {
			if err := h.cron.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove cron jobs of site to delete", "site", req.User, "err", err)
			}
		}

		if h.deploy != nil {
			if err := h.deploy.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove deploy unit of site to delete", "site", req.User, "err", err)
			}
		}

		for _, m := range []*wpunit.Manager{h.wp, h.wptask} {
			if m == nil {
				continue
			}

			if err := m.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove wordpress unit of site to delete", "site", req.User, "err", err)
			}
		}

		if h.typo3 != nil {
			if err := h.typo3.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove typo3 unit of site to delete", "site", req.User, "err", err)
			}
		}

		if h.scan != nil {
			if err := h.scan.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove scan unit of site to delete", "site", req.User, "err", err)
			}
		}

		if h.slices != nil && siteErr == nil {
			if err := h.slices.Stop(ctx, req.User, site.UID); err != nil && !errors.Is(err, siteslice.ErrNoStop) {
				h.log.ErrorContext(ctx, "site delete: stop the site", "site", req.User, "err", err)

				return agentapi.SiteDeleteResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the processes of the site could not be stopped"}
			}
		}

		// Redirect and reverse proxy sites have no account (ADR-0054): only
		// the certificate is left to remove.
		if _, ok := h.m.Home(req.User); !ok && !req.AccountOnly && h.certs != nil && req.User != agentapi.PanelCert && agentapi.ValidateParkName(req.User) != nil {
			if err := h.certs.Remove(req.User); err != nil {
				h.log.ErrorContext(ctx, "remove certificate of deleted site", "site", req.User, "err", err)
			}
		}

		if err := m.Delete(ctx, req.User); err != nil {
			return agentapi.SiteDeleteResponse{}, mapSiteError(err)
		}

		if siteErr == nil {
			h.clearQuota(ctx, poolOf(home), site.UID)
		}

		h.removeCache(ctx, req.User)

		if h.slices != nil {
			uid := uint32(0) // not known: only the site's slice goes
			if siteErr == nil {
				uid = site.UID
			}

			if err := h.slices.Remove(ctx, req.User, uid); err != nil {
				h.log.ErrorContext(ctx, "remove slice of deleted site", "site", req.User, "err", err)
			}
		}

		// A new site of the same name is backed up again (ADR-0084).
		if h.backup != nil {
			if err := h.backup.Forgotten(req.User); err != nil {
				h.log.ErrorContext(ctx, "drop backup exclusion of deleted site", "site", req.User, "err", err)
			}
		}

		if h.ssh != nil {
			if err := h.ssh.Remove(ctx, req.User); err != nil {
				h.log.ErrorContext(ctx, "remove ssh keys of deleted site", "site", req.User, "err", err)
			}
		}

		if h.certs != nil && !req.AccountOnly {
			if err := h.certs.Remove(req.User); err != nil {
				h.log.ErrorContext(ctx, "remove certificate of deleted site", "site", req.User, "err", err)
			}
		}

		return agentapi.SiteDeleteResponse{}, nil
	})

	agentrpc.Handle(s, agentapi.SiteList, func(_ context.Context, _ agentrpc.Caller, _ agentapi.SiteListRequest) (agentapi.SiteListResponse, error) {
		all := m.List()
		if len(all) > agentapi.MaxSites {
			all = all[:agentapi.MaxSites]
		}

		out := make([]agentapi.SiteInfo, 0, len(all))
		for _, site := range all {
			out = append(out, siteInfo(site))
		}

		return agentapi.SiteListResponse{Sites: out}, nil
	})

	agentrpc.Handle(s, agentapi.WebApply, func(ctx context.Context, c agentrpc.Caller, req agentapi.WebApplyRequest) (agentapi.WebApplyResponse, error) {
		resp, err := h.webApply(ctx, c, req)
		if err == nil {
			h.cronDisabled(ctx, req)
			h.sshDisabled(ctx, req)
			h.cacheDisabled(ctx, req)
		}

		return resp, err
	})

	h.registerCron(s)

	h.registerCache(s)
	h.registerApps(s)
	h.registerDeploy(s)
	h.registerWordPress(s)
	h.registerTYPO3(s)
	h.registerScan(s)
	h.registerFiles(s)
	h.registerPermissions(s)
	h.registerHomeCopy(s)
	h.registerSiteMove(s)
	h.registerLogs(s)

	h.registerSSH(s)

	h.registerPages(s)

	h.registerQuota(s)

	h.registerLimits(s)

	h.registerDB(s)

	agentrpc.Handle(s, agentapi.TLSCSR, h.tlsCSR)
	agentrpc.Handle(s, agentapi.TLSInstall, h.tlsInstall)
	agentrpc.Handle(s, agentapi.TLSUpload, h.tlsUpload)
	agentrpc.Handle(s, agentapi.TLSCopy, h.tlsCopy)
	agentrpc.Handle(s, agentapi.TLSInfo, h.tlsInfo)
	agentrpc.Handle(s, agentapi.TLSDelete, h.tlsDelete)

	agentrpc.Handle(s, agentapi.SnippetCheck, h.snippetCheck)

	agentrpc.Handle(s, agentapi.PageCachePurge, h.pageCachePurge)

	agentrpc.Handle(s, agentapi.PHPVersionsList, func(_ context.Context, _ agentrpc.Caller, _ agentapi.PHPVersionsRequest) (agentapi.PHPVersionsResponse, error) {
		if h.php == nil || h.php.Installed == nil {
			return agentapi.PHPVersionsResponse{Installed: []string{}, Newer: []string{}}, nil
		}

		res := agentapi.PHPVersionsResponse{Installed: h.php.Installed(), Newer: []string{}}
		if h.phpi != nil {
			res.Repository, res.Newer = h.phpi.Repository(), h.phpi.Newer()
		}

		return res, nil
	})
}

func (h *siteOps) webApply(ctx context.Context, _ agentrpc.Caller, req agentapi.WebApplyRequest) (agentapi.WebApplyResponse, error) {
	if h.web == nil {
		return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "nginx is not installed"}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.acl != nil {
		h.acl.mu.Lock()
		defer h.acl.mu.Unlock()
	}

	d := web.Desired{Sites: make([]web.Site, 0, len(req.Sites))}
	pools := []php.Pool{}
	keep := map[string]bool{}

	for _, s := range req.Sites {
		// Redirect and reverse proxy sites need no account (ADR-0054); one
		// that kept its account after a type change does not use it here.
		if s.Redirect != nil || s.Proxy != nil {
			site, err := h.accountlessSite(ctx, s)
			if err != nil {
				return agentapi.WebApplyResponse{}, err
			}

			d.Sites = append(d.Sites, site)

			continue
		}

		home, ok := h.m.Home(s.User)
		if !ok {
			return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site " + s.User}
		}

		// The document root folder must be a real folder below htdocs; one
		// that does not exist yet is served with 404 (ADR-0054).
		if _, err := sites.CheckWebDir(home, s.WebDir); err != nil {
			if errors.Is(err, sites.ErrWebDirUnsafe) {
				return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "site " + s.User + ": the document root folder is a symbolic link or not a folder"}
			}

			return agentapi.WebApplyResponse{}, err
		}

		root := home + "/" + sites.WebRootName
		if s.WebDir != "" {
			root += "/" + s.WebDir
		}

		site := web.Site{
			User: s.User, Domains: s.Domains, WWWRedirect: s.WWWRedirect, RedirectDomains: s.RedirectDomains, Root: root, Disabled: s.Disabled, SPA: s.SPA, AssetCache: s.AssetCache,
			AssetCacheSeconds: s.AssetCacheSeconds, AssetCacheExts: s.AssetCacheExts,
		}

		if a := s.App; a != nil {
			site.App = &agentapi.WebApp{Port: a.Port}
		}

		if s.TLS {
			if err := h.tlsFor(&site, s.Domains); err != nil {
				return agentapi.WebApplyResponse{}, err
			}

			site.HSTS = s.HSTS
		}

		if s.DisabledPage != nil && s.Disabled {
			m, err := h.maintenanceFor(&agentapi.WebMaintenance{Page: s.DisabledPage.Page, Digest: s.DisabledPage.Digest})
			if err != nil {
				return agentapi.WebApplyResponse{}, err
			}

			site.DisabledPage = &web.PageRef{Page: m.Page, Digest: m.Digest, Dir: m.Dir}
		}

		if s.Maintenance != nil && !s.Disabled {
			m, err := h.maintenanceFor(s.Maintenance)
			if err != nil {
				return agentapi.WebApplyResponse{}, err
			}

			site.Maintenance = m
		}

		if s.PHP != "" {
			if h.php == nil {
				return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "PHP is not available on this server"}
			}

			pools = append(pools, php.Pool{User: s.User, Version: s.PHP, Home: home, Workers: s.PHPWorkers, Programs: s.PHPPrograms, Settings: s.PHPSettings, OnDemand: s.PHPOnDemand})
			keep[s.User] = true
			site.PHPSocket = h.php.Socket(s.User)

			// nginx follows the PHP settings (ADR-0049).
			var ps agentapi.PHPSettings
			if s.PHPSettings != nil {
				ps = *s.PHPSettings
			}

			site.BodyMax = ps.ClientMaxBodySize()
			site.FastCGIReadTimeout = ps.FastCGIReadTimeout()
		}

		if s.Headers != nil {
			site.Headers = *s.Headers
		}

		if s.Hardening != nil {
			site.Hardening = *s.Hardening
		}

		if err := h.realIPFor(&site, s.RealIP); err != nil {
			return agentapi.WebApplyResponse{}, err
		}

		if err := h.accessFor(&site, s.Access); err != nil {
			return agentapi.WebApplyResponse{}, err
		}

		if s.PageCache != nil {
			c, err := h.pageCacheFor(s.User, home, *s.PageCache)
			if err != nil {
				return agentapi.WebApplyResponse{}, err
			}

			site.PageCache = c
		}

		// Snippets are checked again by package web (ADR-0029); a disabled
		// site or one in maintenance does not render them.
		if sn := s.Snippets; sn != nil && !site.Disabled && site.Maintenance == nil {
			site.Home = home
			site.Snippets = web.Snippets{Server: sn.Server, Root: sn.Root}
		}

		d.Sites = append(d.Sites, site)
	}

	for _, p := range req.Parked {
		parked, err := h.parkedFor(p)
		if err != nil {
			return agentapi.WebApplyResponse{}, err
		}

		d.Parked = append(d.Parked, parked)
	}

	if req.Panel != nil {
		panel, err := h.panelFor(*req.Panel)
		if err != nil {
			return agentapi.WebApplyResponse{}, err
		}

		if h.acl != nil {
			h.acl.fill(panel)
		}

		d.Panel = panel
	}

	// New and changed pools first, so nginx never points at a socket that
	// does not exist yet; pools of sites without PHP only after nginx no
	// longer uses them.
	if h.php != nil {
		if err := h.php.Ensure(ctx, pools); err != nil {
			return agentapi.WebApplyResponse{}, mapPHPError(err)
		}
	}

	prev, _, err := h.web.Current()
	if err != nil {
		return agentapi.WebApplyResponse{}, err
	}

	if err := h.writeAuthFiles(d); err != nil {
		return agentapi.WebApplyResponse{}, err
	}

	res, err := h.web.Apply(ctx, d)
	if err != nil {
		return agentapi.WebApplyResponse{Generation: res.Generation}, mapWebError(err)
	}

	h.pruneAuthFiles(ctx, d)

	h.applyCacheChanges(ctx, prev, d)

	if h.php != nil {
		// The web server change is live; a pool that could not be stopped
		// is only reported. site.delete refuses while it exists, and the
		// next web.apply tries again.
		if err := h.php.Prune(ctx, keep); err != nil {
			h.log.ErrorContext(ctx, "stop php pools of sites without PHP", "err", err)
		}
	}

	if h.pages != nil {
		if err := h.pages.Prune(usedPages(d)); err != nil {
			h.log.ErrorContext(ctx, "prune old page versions", "err", err)
		}
	}

	h.pruneParkCerts(ctx, d)
	h.syncProxyIgnore(ctx, d, req.NeverBan)
	h.syncWPLoginJail(ctx, d)

	return agentapi.WebApplyResponse{Generation: res.Generation, Changed: res.Changed}, nil
}

// tlsFor puts the live certificate of a site into site, after checking that
// it is valid and names every domain.
func (h *siteOps) tlsFor(site *web.Site, domains []string) error {
	if h.certs == nil || len(h.web.Driver.ListenTLS) == 0 {
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	ok, err := h.certs.Covers(site.User, domains)
	if err != nil {
		return err
	}

	if !ok {
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "site " + site.User + " has no valid certificate for all its domains"}
	}

	site.Cert, site.Key = h.certs.CertPath(site.User), h.certs.KeyPath(site.User)

	return nil
}

// panelFor builds the panel's web state; with TLS its certificate must be
// valid and name the domain.
func (h *siteOps) panelFor(p agentapi.WebPanel) (*web.Panel, error) {
	if len(h.web.Driver.PanelListen) == 0 {
		return nil, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the panel address is not available on this server"}
	}

	realIP, err := h.checkRealIP("panel", p.RealIP)
	if err != nil {
		return nil, err
	}

	panel := &web.Panel{Domain: p.Domain, RealIP: realIP}
	if !p.TLS {
		return panel, nil
	}

	if h.certs == nil || len(h.web.Driver.ListenTLS) == 0 {
		return nil, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	ok, err := h.certs.Covers(agentapi.PanelCert, []string{p.Domain})
	if err != nil {
		return nil, err
	}

	if !ok {
		return nil, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the panel has no valid certificate for " + p.Domain}
	}

	panel.Cert, panel.Key = h.certs.CertPath(agentapi.PanelCert), h.certs.KeyPath(agentapi.PanelCert)

	if p.DBTool {
		if len(h.web.Driver.DBToolListen) == 0 {
			return nil, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the database tool is not installed on this server"}
		}

		panel.DBTool = true
	}

	return panel, nil
}

// accountlessSite is the web state of a redirect or reverse proxy site
// (ADR-0054): no root, no PHP, no snippets; HTTPS, headers, maintenance
// and the disabled page as for any site.
func (h *siteOps) accountlessSite(ctx context.Context, s agentapi.WebSite) (web.Site, error) {
	site := web.Site{User: s.User, Domains: s.Domains, WWWRedirect: s.WWWRedirect, RedirectDomains: s.RedirectDomains, Disabled: s.Disabled}

	if r := s.Redirect; r != nil {
		rc := *r
		site.Redirect = &rc
	}

	if p := s.Proxy; p != nil {
		pc := *p
		site.Proxy = &pc
		site.ProxyAddrs = h.proxyAddrs(ctx, s)
	}

	if s.TLS {
		if err := h.tlsFor(&site, s.Domains); err != nil {
			return web.Site{}, err
		}

		site.HSTS = s.HSTS
	}

	if s.DisabledPage != nil && s.Disabled {
		m, err := h.maintenanceFor(&agentapi.WebMaintenance{Page: s.DisabledPage.Page, Digest: s.DisabledPage.Digest})
		if err != nil {
			return web.Site{}, err
		}

		site.DisabledPage = &web.PageRef{Page: m.Page, Digest: m.Digest, Dir: m.Dir}
	}

	if s.Maintenance != nil && !s.Disabled {
		m, err := h.maintenanceFor(s.Maintenance)
		if err != nil {
			return web.Site{}, err
		}

		site.Maintenance = m
	}

	if s.Headers != nil {
		site.Headers = *s.Headers
	}

	if err := h.realIPFor(&site, s.RealIP); err != nil {
		return web.Site{}, err
	}

	if err := h.accessFor(&site, s.Access); err != nil {
		return web.Site{}, err
	}

	// Reverse proxy sites have snippets without a home (ADR-0086); package
	// web checks them again. Not while disabled or in maintenance.
	if sn := s.Snippets; sn != nil && s.Proxy != nil && !site.Disabled && site.Maintenance == nil {
		site.Snippets = web.Snippets{Server: sn.Server, Root: sn.Root}
	}

	return site, nil
}

// knownCertName accepts the panel's certificate, a parked domain's, a
// registered site or a live site without an account (redirect or reverse
// proxy, ADR-0054).
func (h *siteOps) knownCertName(name string) bool {
	if name == agentapi.PanelCert || agentapi.ValidateParkName(name) == nil {
		return true
	}

	if _, ok := h.m.Home(name); ok {
		return true
	}

	return h.webOnly(name)
}

// webOnly reports whether the live web state has the site as one without
// an account.
func (h *siteOps) webOnly(name string) bool {
	if h.web == nil {
		return false
	}

	cur, _, err := h.web.Current()
	if err != nil {
		return false
	}

	return h.webOnlyIn(cur, name)
}

// webOnlyIn reports whether d serves the site only as a redirect or
// reverse proxy.
func (*siteOps) webOnlyIn(d web.Desired, name string) bool {
	for _, s := range d.Sites {
		if s.User == name && (s.Redirect != nil || s.Proxy != nil) {
			return true
		}
	}

	return false
}

func (h *siteOps) tlsCSR(_ context.Context, _ agentrpc.Caller, req agentapi.TLSCSRRequest) (agentapi.TLSCSRResponse, error) {
	if h.certs == nil {
		return agentapi.TLSCSRResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	if !h.knownCertName(req.User) {
		return agentapi.TLSCSRResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	create := h.certs.CSR
	if req.Custom {
		create = h.certs.CustomCSR
	}

	csr, err := create(req.User, req.Domains)
	if err != nil {
		return agentapi.TLSCSRResponse{}, mapCertError(err)
	}

	return agentapi.TLSCSRResponse{CSR: string(csr)}, nil
}

func (h *siteOps) tlsInstall(_ context.Context, _ agentrpc.Caller, req agentapi.TLSInstallRequest) (agentapi.TLSCertInfo, error) {
	if h.certs == nil {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	if !h.knownCertName(req.User) {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	// The live pair changes; web.apply reads it under the same lock.
	h.mu.Lock()
	defer h.mu.Unlock()

	info, err := h.certs.Install(req.User, []byte(req.Chain))
	if err != nil {
		return agentapi.TLSCertInfo{}, mapCertError(err)
	}

	return agentapi.TLSCertInfo{Domains: info.Domains, NotAfter: info.NotAfter}, nil
}

func (h *siteOps) tlsUpload(ctx context.Context, _ agentrpc.Caller, req agentapi.TLSUploadRequest) (agentapi.TLSCertInfo, error) {
	if h.certs == nil {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	if !h.knownCertName(req.User) {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	info, err := h.certs.Upload(req.User, certs.Upload{
		Chain: []byte(req.Chain), Key: []byte(req.Key), Domains: req.Domains, AllowUntrusted: req.AllowUntrusted,
	})
	if err != nil {
		return agentapi.TLSCertInfo{}, mapCertError(err)
	}

	h.log.InfoContext(ctx, "own certificate installed", "name", req.User, "fingerprint", info.Fingerprint, "trusted", info.Trusted)

	return certInfo(info), nil
}

func (h *siteOps) tlsCopy(ctx context.Context, _ agentrpc.Caller, req agentapi.TLSCopyRequest) (agentapi.TLSCertInfo, error) {
	if h.certs == nil {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	info, err := h.certs.Copy(req.From, req.To, req.Domains)
	if errors.Is(err, certs.ErrNotFound) {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "the site has no certificate"}
	}

	if err != nil {
		return agentapi.TLSCertInfo{}, mapCertError(err)
	}

	h.log.InfoContext(ctx, "certificate copied", "from", req.From, "to", req.To, "fingerprint", info.Fingerprint)

	return certInfo(info), nil
}

func (h *siteOps) tlsInfo(_ context.Context, _ agentrpc.Caller, req agentapi.TLSNameRequest) (agentapi.TLSInfoResponse, error) {
	if h.certs == nil {
		return agentapi.TLSInfoResponse{}, nil
	}

	var res agentapi.TLSInfoResponse

	info, err := h.certs.Details(req.User)

	switch {
	case err == nil:
		ci := certInfo(info)
		res.Cert = &ci
	case !errors.Is(err, certs.ErrNotFound):
		return agentapi.TLSInfoResponse{}, mapCertError(err)
	}

	csr, err := h.certs.PendingCSR(req.User)
	if err != nil {
		return agentapi.TLSInfoResponse{}, mapCertError(err)
	}

	res.CSR = string(csr)

	return res, nil
}

func (h *siteOps) tlsDelete(ctx context.Context, _ agentrpc.Caller, req agentapi.TLSNameRequest) (agentapi.TLSDeleteResponse, error) {
	if h.certs == nil {
		return agentapi.TLSDeleteResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "HTTPS is not available on this server"}
	}

	// web.apply reads the pair under the same lock.
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.web != nil {
		cur, _, err := h.web.Current()
		if err != nil {
			return agentapi.TLSDeleteResponse{}, err
		}

		if servesTLS(cur, req.User) {
			return agentapi.TLSDeleteResponse{}, &agentrpc.Error{
				Code: agentrpc.CodePrecondition, Message: "the certificate is still served, turn HTTPS off with web.apply first",
			}
		}
	}

	if err := h.certs.Delete(req.User); err != nil {
		if errors.Is(err, certs.ErrNotFound) {
			return agentapi.TLSDeleteResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no certificate"}
		}

		return agentapi.TLSDeleteResponse{}, mapCertError(err)
	}

	h.log.InfoContext(ctx, "certificate deleted", "name", req.User)

	return agentapi.TLSDeleteResponse{}, nil
}

// servesTLS reports whether the web state d serves the certificate name.
func servesTLS(d web.Desired, name string) bool {
	if name == agentapi.PanelCert {
		return d.Panel != nil && d.Panel.Cert != ""
	}

	for _, p := range d.Parked {
		if p.Name == name && p.Cert != "" {
			return true
		}
	}

	for _, s := range d.Sites {
		if s.User == name && s.Cert != "" {
			return true
		}
	}

	return false
}

func certInfo(i certs.Info) agentapi.TLSCertInfo {
	return agentapi.TLSCertInfo{
		Domains: i.Domains, NotAfter: i.NotAfter, NotBefore: i.NotBefore,
		Issuer: i.Issuer, Fingerprint: i.Fingerprint, Trusted: i.Trusted,
	}
}

func mapCertError(err error) error {
	var (
		missing   *certs.MissingNamesError
		untrusted *certs.UntrustedError
	)

	switch {
	case errors.As(err, &missing):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the certificate does not cover " + strings.Join(missing.Names, ", ")}
	case errors.As(err, &untrusted):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the chain is not publicly trusted: " + untrusted.Reason}
	case errors.Is(err, certs.ErrKeyType), errors.Is(err, certs.ErrKeyMismatch), errors.Is(err, certs.ErrEncrypted),
		errors.Is(err, certs.ErrValidity), errors.Is(err, certs.ErrUsage):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: strings.TrimPrefix(err.Error(), "certs: ")}
	case errors.Is(err, certs.ErrNoCustomKey):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "no key given and no pending CSR"}
	case errors.Is(err, certs.ErrInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "invalid certificate or request"}
	case errors.Is(err, certs.ErrNoPendingKey):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the certificate does not belong to the pending key of this site"}
	default:
		return err
	}
}

// mapPHPError gives the caller a fixed message; the details (php-fpm and
// systemctl output) stay in the agent log.
func mapPHPError(err error) error {
	switch {
	case errors.Is(err, php.ErrInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "invalid PHP state"}
	case errors.Is(err, php.ErrNotInstalled):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the requested PHP version is not installed"}
	case errors.Is(err, php.ErrValidation):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "php-fpm rejected the pool configuration, nothing was changed"}
	case errors.Is(err, php.ErrStartFailed):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the PHP pool did not start, the previous state was restored"}
	default:
		return err
	}
}

// mapWebError gives the caller a fixed message; the details (nginx output)
// stay in the agent log.
func mapWebError(err error) error {
	switch {
	case errors.Is(err, web.ErrInvalidDesired):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "invalid web server state"}
	case errors.Is(err, web.ErrValidation):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "nginx rejected the configuration, nothing was changed"}
	case errors.Is(err, web.ErrApplyFailed):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the new configuration did not go live, the previous one was restored"}
	case errors.Is(err, web.ErrBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "another web server change is running"}
	default:
		return err
	}
}

func siteInfo(s sites.Site) agentapi.SiteInfo {
	return agentapi.SiteInfo{User: s.User, UID: s.UID, GID: s.GID, Pool: s.Pool}
}

// mapSiteError turns known failures into coded errors with fixed messages.
// Unknown errors are returned as they are: the server logs them and tells
// the caller only "internal error".
func mapSiteError(err error) error {
	switch {
	case errors.Is(err, sites.ErrNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	case errors.Is(err, sites.ErrExists):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "site or system account already exists"}
	case errors.Is(err, sites.ErrInUse):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "site user still has running processes"}
	case errors.Is(err, sites.ErrPoolUnavailable):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "storage pool unavailable"}
	case errors.Is(err, sites.ErrHomeUnsafe), errors.Is(err, sites.ErrHomeExists), errors.Is(err, sites.ErrAccountMismatch):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "site directory or account failed safety checks"}
	default:
		return err
	}
}

// prepareSocketDir gives the socket directory to the serve user's group, so
// the web process can reach the socket. systemd creates it as root:root 0750
// (RuntimeDirectory=hostashi); the agent then only changes the group, on the
// open directory. A directory owned by anyone but root, or open to others,
// is refused.
func prepareSocketDir(dir string, gid int) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("socket directory %s: %w", dir, err)
	}

	defer unix.Close(fd) // read-only fd, nothing to flush

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("socket directory %s: %w", dir, err)
	}

	if st.Uid != 0 || st.Mode&0o027 != 0 {
		return fmt.Errorf("%w: %s must be owned by root with mode 0750", agentrpc.ErrInsecureSocketDir, dir)
	}

	if int(st.Gid) == gid {
		return nil
	}

	if err := unix.Fchown(fd, -1, gid); err != nil {
		return fmt.Errorf("socket directory %s: %w", dir, err)
	}

	return nil
}

// openSites loads the registry from stateDir and builds the production manager.
func openSites(stateDir string, log *slog.Logger) (*sites.Manager, error) {
	if stateDir == "" {
		stateDir = DefaultStateDir
	}

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("state directory: %w", err)
	}

	reg, err := sites.OpenRegistry(stateDir, 0)
	if err != nil {
		return nil, err
	}

	return sites.NewManager(reg, sysuser.New(log), sites.Options{Log: log, WebGID: webGID(log)}), nil
}

// WebUser is the distribution's nginx worker user and group.
const WebUser = "www-data"

// lookupGroup is replaced in tests.
var lookupGroup = user.LookupGroup

func webGID(log *slog.Logger) uint32 {
	g, err := lookupGroup(WebUser)
	if err == nil {
		if id, perr := strconv.ParseUint(g.Gid, 10, 32); perr == nil && id != 0 {
			return uint32(id)
		}
	}

	if log != nil {
		log.Warn("no web server group, new site homes keep the site's own group", "group", WebUser)
	}

	return 0
}

// openWeb builds the production reconciler, or nil when nginx is missing.
func openWeb(ctx context.Context, stateDir string, panelPort, dbToolPort int, log *slog.Logger) *web.Reconciler {
	if _, err := os.Stat(webctl.Nginx); err != nil {
		if log != nil {
			log.WarnContext(ctx, "nginx not installed, web operations disabled", "path", webctl.Nginx)
		}

		return nil
	}

	if stateDir == "" {
		stateDir = DefaultStateDir
	}

	brotli := true

	for _, m := range []string{"50-mod-http-brotli-filter.conf", "50-mod-http-brotli-static.conf"} {
		if _, err := os.Stat(filepath.Join("/etc/nginx/modules-enabled", m)); err != nil {
			brotli = false
		}
	}

	// HTTP/3 where nginx has it (Debian 13 and Ubuntu 26.04 do).
	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	http3, err := webctl.Controller{}.HasHTTP3(vctx)

	cancel()

	if err != nil && log != nil {
		log.WarnContext(ctx, "cannot tell whether nginx has HTTP/3, leaving it off", "err", err)
	}

	if panelPort == 0 {
		panelPort = DefaultPanelPort
	}

	pp := strconv.Itoa(panelPort)

	listen, listenTLS, listenPanel := []string{"80"}, []string{"443"}, []string{pp}

	var listenTool []string
	if dbToolPort != 0 {
		listenTool = []string{strconv.Itoa(dbToolPort)}
	}

	if ipv6Available() {
		listen, listenTLS, listenPanel = append(listen, "[::]:80"), append(listenTLS, "[::]:443"), append(listenPanel, "[::]:"+pp)
		if dbToolPort != 0 {
			listenTool = append(listenTool, "[::]:"+strconv.Itoa(dbToolPort))
		}
	}

	// On 443 the panel shares the sites' listeners by host name (ADR-0042).
	if panelPort == 443 {
		listenPanel = listenTLS
	}

	// Rotation of the logs below, with the retention the panel set
	// (ADR-0053). A failure leaves the logs unrotated, not the sites down.
	if err := logrotate.Ensure(logrotate.File, LogRotateConfig()); err != nil && log != nil {
		log.ErrorContext(ctx, "write logrotate configuration", "err", err)
	}

	return &web.Reconciler{
		Base: filepath.Join(stateDir, "web"),
		Log:  log,
		Driver: &web.Nginx{
			Ctl:           webctl.Controller{},
			Listen:        listen,
			ControlSocket: WebControlSocket,
			User:          WebUser,
			PIDFile:       "/run/nginx.pid",
			ErrorLog:      ServerLogDir + "/error.log",
			AccessLog:     ServerLogDir + "/access.log",
			SiteLogDir:    SiteLogDir,
			Modules:       "/etc/nginx/modules-enabled/*.conf",
			MimeTypes:     "/etc/nginx/mime.types",
			Brotli:        brotli,
			ListenTLS:     listenTLS,
			HTTP3:         http3,
			ACMERoot:      ACMERoot,
			AuthDir:       AuthDir,
			PanelListen:   listenPanel,
			PanelUpstream: PanelSocket,
			DBToolListen:  listenTool,
			DBToolSocket:  DBToolSocket,
			DBToolRoot:    DBToolRoot,
		},
	}
}

// ipv6Available reports whether the kernel can create IPv6 sockets. nginx
// refuses the whole config if a listen address has an unsupported family.
func ipv6Available() bool {
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return false
	}

	_ = unix.Close(fd)

	return true
}

// ACMERoot is where the panel puts HTTP-01 challenge files
// (.well-known/acme-challenge/<token>); nginx serves them on port 80 for
// every site. The installer creates it (hostashi writes, www-data reads).
const ACMERoot = "/var/lib/hostashi-acme"

// PHPSocketDir holds one directory per site with its FPM socket, created by
// the site's unit (RuntimeDirectory=hostashi-php/%i).
const PHPSocketDir = "/run/hostashi-php"

// openPHP builds the production PHP manager. Without systemctl (not a
// systemd host) PHP is unavailable.
func openPHP(stateDir string, lazy *lazyReload, log *slog.Logger) *php.Manager {
	if _, err := os.Stat(phpctl.Systemctl); err != nil {
		if log != nil {
			log.Warn("systemctl not found, PHP disabled", "path", phpctl.Systemctl)
		}

		return nil
	}

	if stateDir == "" {
		stateDir = DefaultStateDir
	}

	return &php.Manager{
		Dir:        filepath.Join(stateDir, "php"),
		SocketDir:  PHPSocketDir,
		LogDir:     php.LogDir,
		WebGroup:   WebUser,
		Ctl:        lazyCtl{lazy: lazy},
		Units:      phpctl.Controller{},
		UnitDir:    siteslice.DefaultDir,
		Slice:      siteslice.Name,
		Installed:  phpctl.Installed,
		VersionDir: php.VersionDir,
		Account:    lookupAccount,
		Loaded:     lazy.Loaded,
		Running:    runningUnits(sysconf.New()),
		Log:        log,
	}
}

// lookupAccount returns the uid and gid of a system user.
func lookupAccount(name string) (uid, gid int, err error) {
	u, err := lookupUser(name)
	if err != nil {
		return 0, 0, err
	}

	if uid, err = strconv.Atoi(u.Uid); err != nil {
		return 0, 0, fmt.Errorf("uid of %s: %w", name, err)
	}

	if gid, err = strconv.Atoi(u.Gid); err != nil {
		return 0, 0, fmt.Errorf("gid of %s: %w", name, err)
	}

	return uid, gid, nil
}

// runningUnits returns the php.Manager.Running of the system bus: the
// units systemd reports enabled and active.
func runningUnits(bus *sysconf.Client) func(context.Context, []string) (map[string]bool, error) {
	return func(ctx context.Context, units []string) (map[string]bool, error) {
		st, err := bus.ServiceStates(ctx, units)
		if err != nil {
			return nil, err
		}

		r := make(map[string]bool, len(st))
		for _, u := range st {
			if u.Load == "loaded" && u.Active == "active" && u.UnitFile == "enabled" {
				r[u.Name] = true
			}
		}

		return r, nil
	}
}

// WebControlSocket is where nginx answers the agent's checks. Its directory
// is the RuntimeDirectory of the nginx unit drop-in (root, 0700).
const WebControlSocket = "/run/hostashi-web/control.sock"

// SiteLogDir holds the nginx logs of each site, <SiteLogDir>/<site>/
// access.log and error.log (ADR-0021, ADR-0053), root:root 0750.
const SiteLogDir = "/var/log/nginx/sites"

// AuthDir holds the sites' password files (ADR-0066), root:www-data 0750.
// It is neither below the agent's state (root 0700) nor the panel's
// (hostashi 0750), because nginx's workers must reach it.
const AuthDir = "/var/lib/hostashi-web-auth"

// ServerLogDir holds nginx's server-wide access.log and error.log, for
// requests of no site. It is not /var/log/nginx itself, whose *.log the
// nginx package rotates with its own retention (ADR-0053).
const ServerLogDir = "/var/log/nginx/hostashi"

// LogRotateConfig is the logrotate configuration of the logs above; the
// panel only chooses the days.
func LogRotateConfig() logrotate.Config {
	return logrotate.Config{SiteLogDir: SiteLogDir, ServerLogDir: ServerLogDir, PHPLogDir: php.LogDir, AppLogDir: appunit.DefaultLogDir, NginxPID: "/run/nginx.pid", Days: logrotate.DefaultDays}
}

// Run starts the agent and blocks until ctx is canceled.
func Run(ctx context.Context, cfg Config) error {
	uid, gid, err := serveIdentity(cfg.ServeUser)
	if err != nil {
		return err
	}

	if cfg.Sites == nil {
		cfg.Sites, err = openSites(cfg.StateDir, cfg.Log)
		if err != nil {
			return err
		}
	}

	if cfg.Web == nil {
		cfg.Web = openWeb(ctx, cfg.StateDir, cfg.PanelPort, cfg.DBToolPort, cfg.Log)
	}

	if cfg.AuthFiles == nil && cfg.Web != nil {
		if gid := webGID(cfg.Log); gid != 0 {
			cfg.AuthFiles = &web.AuthFiles{Dir: AuthDir, GID: int(gid)}
		}
	}

	if cfg.Logs == nil && cfg.Web != nil {
		cfg.Logs = &sitelogs.Reader{SiteLogDir: SiteLogDir, PHPLogDir: php.LogDir, AppLogDir: appunit.DefaultLogDir}
		cfg.LogRotate = logrotate.File
	}

	// One deferred daemon-reload for the units the PHP pools and the
	// slices did not reload at once.
	lazy := &lazyReload{loaded: sysconf.New().UnitLoaded, reload: phpctl.Controller{}.DaemonReload, delay: lazyReloadDelay, log: cfg.Log}

	if cfg.PHP == nil {
		cfg.PHP = openPHP(cfg.StateDir, lazy, cfg.Log)
	}

	if cfg.Certs == nil {
		dir := cfg.StateDir
		if dir == "" {
			dir = DefaultStateDir
		}

		cfg.Certs = &certs.Store{Dir: filepath.Join(dir, "tls")}
	}

	if cfg.DB == nil {
		cfg.DB, err = openDB(ctx, cfg.StateDir, cfg.Sites, cfg.Log)
		if err != nil {
			return err
		}
	}

	// Tickets of an earlier run name users that openDB drops.
	if err := clearTickets(cfg.DBToolDir); err != nil && cfg.Log != nil {
		cfg.Log.WarnContext(ctx, "remove leftover database tool tickets", "err", err)
	}

	if cfg.Backup == nil {
		cfg.Backup = openBackup()
	}

	if cfg.Pages == nil {
		cfg.Pages = &pages.Store{Dir: PagesDir}
	}

	if cfg.Slices == nil {
		cfg.Slices = &siteslice.Manager{
			Dir: siteslice.DefaultDir, Ctl: phpctl.Controller{}, ControlDir: siteslice.DefaultControlDir,
			Loaded: lazy.Loaded,
		}
	}

	if cfg.SSH == nil {
		cfg.SSH = &sshaccess.Manager{
			StateFile: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "ssh.json"),
			Shells:    sysuser.New(cfg.Log), Log: cfg.Log,
		}
	}

	if cfg.Cron == nil {
		cfg.Cron = &cronjobs.Manager{
			StateFile: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "cron.json"),
			Ctl:       phpctl.CronController{}, Log: cfg.Log,
		}
	}

	if cfg.InstanceMigration == nil {
		cfg.InstanceMigration = &migratekey.Keys{Dir: migratekey.DefaultDir, DB: cfg.DB}
	}

	if cfg.InstanceSource == nil {
		cfg.InstanceSource = &cpsource.Source{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "instance-source"), Comment: "hostashi-migrate",
		}
	}

	if cfg.InstanceImport == nil {
		cfg.InstanceImport = &instancemig.ImportAgent{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "instance-import"), Source: cfg.InstanceSource, Units: resticctl.Units{},
		}
	}

	if cfg.InstanceFiles == nil {
		cfg.InstanceFiles = &cpimport.Agent{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "instance-files"), StateDir: cmp.Or(cfg.StateDir, DefaultStateDir),
			Source: cfg.InstanceSource, Units: resticctl.InstanceFilesUnits{}, Unit: resticctl.InstanceFilesUnit,
			Keep: instanceFilesKeep,
		}
	}

	cpDir := filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "cloudpanel")

	if cfg.CloudPanel == nil {
		cfg.CloudPanel = &cpsource.Source{Dir: cpDir}
	}

	if cfg.CloudPanelImport == nil {
		cfg.CloudPanelImport = &cpimport.Agent{
			Dir: filepath.Join(cpDir, "imports"), StateDir: cmp.Or(cfg.StateDir, DefaultStateDir),
			Source: cfg.CloudPanel, Units: resticctl.Units{},
		}
	}

	if cfg.CloudPanelScan == nil {
		cfg.CloudPanelScan = &cpscan.Agent{Dir: filepath.Join(cpDir, "scans"), Source: cfg.CloudPanel, Units: resticctl.Units{}}
	}

	if cfg.DBToolUnits == nil && cfg.DBToolPort > 0 {
		cfg.DBToolUnits = resticctl.Units{}
	}

	if cfg.DBJobs == nil {
		cfg.DBJobs = &dbjob.Agent{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "dbjobs"), StateDir: cmp.Or(cfg.StateDir, DefaultStateDir),
			Units: resticctl.Units{},
		}
	}

	if cfg.ObjectCache == nil {
		cfg.ObjectCache = &objcache.Manager{
			Dir:   filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "valkey"),
			Slice: siteslice.Name, Ctl: phpctl.CacheController{}, Log: cfg.Log,
		}

		// Like PHP: a failure is logged, cache.apply retries.
		if err := cfg.ObjectCache.Recover(ctx); err != nil && cfg.Log != nil {
			cfg.Log.ErrorContext(ctx, "object cache recovery failed", "err", err)
		}
	}

	if cfg.Files == nil {
		cfg.Files = &filesunit.Manager{UnitDir: filesunit.DefaultUnitDir, Ctl: phpctl.FilesController{}, Log: cfg.Log}
	}

	if cfg.Services == nil {
		cfg.Services = phpctl.BusServices{Bus: sysconf.New()}
	}

	if cfg.ProxyIgnore == nil {
		if fi, err := os.Stat(filepath.Dir(f2bproxies.DefaultPath)); err == nil && fi.IsDir() {
			svc := cfg.Services
			cfg.ProxyIgnore = &f2bproxies.File{Path: f2bproxies.DefaultPath, Reload: func(ctx context.Context) error {
				return svc.Action(ctx, "fail2ban.service", agentapi.ServiceReload)
			}}
		}
	}

	if cfg.WPLoginJail == nil {
		if fi, err := os.Stat(filepath.Dir(f2bwplogin.DefaultPath)); err == nil && fi.IsDir() {
			svc := cfg.Services
			cfg.WPLoginJail = &f2bwplogin.File{Path: f2bwplogin.DefaultPath, Reload: func(ctx context.Context) error {
				return svc.Action(ctx, "fail2ban.service", agentapi.ServiceReload)
			}}
		}
	}

	if cfg.Host == nil {
		cfg.Host = hoststats.Reader{}
	}

	if cfg.System == nil {
		cfg.System = sysconf.New()
	}

	if cfg.PHPInstall == nil {
		cfg.PHPInstall = &phpinstall.Manager{Units: phpctl.InstallUnits{}, Removes: phpctl.RemoveUnits{}, Installed: phpctl.Installed}
	}

	if cfg.PGClient == nil {
		cfg.PGClient = &pgclient.Manager{Units: phpctl.PGClientUnits{}}
	}

	if cfg.NodeInstall == nil {
		cfg.NodeInstall = &nodeinstall.Manager{Runtime: nodeinstall.Runtime, Units: phpctl.NodeInstallUnits{}, Log: cfg.Log}
	}

	if cfg.PythonInstall == nil {
		cfg.PythonInstall = &pythoninstall.Manager{Runtime: pythoninstall.Runtime, Units: phpctl.PythonInstallUnits{}, Log: cfg.Log}
	}

	if cfg.Fail2ban == nil {
		cfg.Fail2ban = &f2bctl.Controller{}
	}

	if cfg.Firewall == nil {
		cfg.Firewall = &firewall.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "firewall"), Base: firewall.BaseFile,
			Reload: phpctl.ReloadFirewall, Log: cfg.Log,
		}
	}

	// A pending change whose deadline passed while the agent was down is
	// rolled back here.
	if err := cfg.Firewall.Recover(ctx); err != nil && cfg.Log != nil {
		cfg.Log.ErrorContext(ctx, "firewall recovery failed", "err", err)
	}

	if cfg.Apps == nil {
		cfg.Apps = &appunit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "apps"), Site: appSite(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Ctl: phpctl.AppController{}, Firewall: cfg.Firewall.SetApps, Log: cfg.Log,
		}

		// Like the object caches: a failure is logged, site.app.apply
		// retries.
		if err := cfg.Apps.Recover(ctx); err != nil && cfg.Log != nil {
			cfg.Log.ErrorContext(ctx, "app recovery failed", "err", err)
		}
	}

	if cfg.Deploy == nil {
		cfg.Deploy = &deployunit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), deployunit.StateSubdir), Site: deploySite(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Ctl: phpctl.DeployController{}, Log: cfg.Log,
		}
	}

	if cfg.WordPress == nil {
		cfg.WordPress = &wpunit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "wordpress"), Site: wpSite(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Ctl: phpctl.WPController{}, Log: cfg.Log,
		}
	}

	if cfg.WordPressTasks == nil {
		cfg.WordPressTasks = &wpunit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "wordpress-tasks"), Site: wpSite(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Ctl: phpctl.WPController{}, Log: cfg.Log, Tasks: true, Peer: cfg.WordPress,
		}

		if cfg.WordPress.Peer == nil {
			cfg.WordPress.Peer = cfg.WordPressTasks
		}
	}

	if cfg.TYPO3 == nil {
		cfg.TYPO3 = &typo3unit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "typo3-tasks"), Site: typo3Site(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Ctl: phpctl.WPController{}, Log: cfg.Log,
		}
	}

	if cfg.Engine == nil {
		cfg.Engine = &scanunit.Engine{Ctl: phpctl.ClamAVInstallUnits{}, Realtime: phpctl.ClamAVRealtimeUnits{}}
	}

	if cfg.Mail == nil {
		fw := cfg.Firewall
		cfg.Mail = &mailunit.Engine{Ctl: phpctl.MailInstallUnits{}, Firewall: func() bool { return fw != nil && fw.Enabled() }}
	}

	if cfg.Realtime == nil {
		cfg.Realtime = &scanunit.Realtime{Ctl: phpctl.ClamAVRealtimeUnits{}}
	}

	if cfg.Scan == nil {
		cfg.Scan = &scanunit.Manager{
			Dir: filepath.Join(cmp.Or(cfg.StateDir, DefaultStateDir), "scan"), Site: scanSite(cfg.Sites), Hidden: cfg.Sites.HiddenPaths,
			Clamd: clamdServes(cfg.Engine), Scanner: cfg.Engine.On, Ctl: phpctl.ScanController{}, Log: cfg.Log,
		}
	}

	// A line installed again restarts its apps; a Hostashi update with
	// newer pins installs them without a click (ADR-0054).
	if cfg.NodeInstall.Done == nil {
		apps := cfg.Apps
		cfg.NodeInstall.Done = apps.RestartLine
	}

	if cfg.PythonInstall.Done == nil {
		apps := cfg.Apps
		cfg.PythonInstall.Done = apps.RestartPythonLine
	}

	go cfg.NodeInstall.Update(ctx)
	// Python lines follow a Hostashi update the same way (ADR-0061).
	go cfg.PythonInstall.Update(ctx)

	if cfg.PHP != nil {
		// Like the web server: a failure is logged, web.apply retries.
		if err := cfg.PHP.Recover(ctx); err != nil && cfg.Log != nil {
			cfg.Log.ErrorContext(ctx, "php pool recovery failed", "err", err)
		}

		// Idle masters of pools started on demand stop (ADR-0085).
		idle := &phpIdle{units: cfg.PHP.OnDemandUnits, states: sysconf.New().ServiceStates, sleep: cfg.PHP.Sleep, after: phpIdleAfter, log: cfg.Log}
		go idle.run(ctx)
	}

	if cfg.Web != nil {
		// A failure here must not keep the agent down: web.apply retries.
		if res, err := cfg.Web.Recover(ctx); err != nil {
			if cfg.Log != nil {
				cfg.Log.ErrorContext(ctx, "web server recovery failed", "err", err)
			}
		} else if cfg.Log != nil {
			cfg.Log.InfoContext(ctx, "web server on generation", "generation", res.Generation)
		}
	}

	// The WordPress login jail follows the recovered sites at once, so an
	// update brings it without waiting for the next web.apply (ADR-0021
	// addendum 1). Only logged on failure, like web.apply does.
	if cfg.Web != nil && cfg.WPLoginJail != nil {
		if d, ok, err := cfg.Web.Current(); err == nil && ok {
			// Before the socket opens, so no web.apply runs at the same time.
			if _, err := cfg.WPLoginJail.Sync(ctx, wpLoginLogs(d, cfg.Web.Driver.SiteLogDir)); err != nil && cfg.Log != nil {
				cfg.Log.ErrorContext(ctx, "fail2ban WordPress login jail", "err", err)
			}
		}
	}

	// After both recoveries: nginx gets the firewall's panel allowlist
	// when the panel is on 443, and every later firewall change with it.
	cfg.panelACL = &panelACL{web: cfg.Web}
	if err := cfg.Firewall.SetPanelHook(ctx, cfg.panelACL.set); err != nil && cfg.Log != nil {
		cfg.Log.ErrorContext(ctx, "panel allowlist in nginx", "err", err)
	}

	if err := prepareSocketDir(filepath.Dir(cfg.Socket), gid); err != nil {
		return err
	}

	if cfg.Disk == nil {
		cfg.Disk = &sitestats.DiskCache{}
	}

	if cfg.PageCache == nil {
		cfg.PageCache = openPageCache()
	}

	if cfg.PurgeUnits == nil {
		cfg.PurgeUnits = &purgeunit.Manager{Ctl: phpctl.PurgeController{}, Log: cfg.Log}
	}

	s := NewServer(cfg, uid)
	if err := s.Listen(ctx, cfg.Socket, gid); err != nil {
		return err
	}

	go diskLoop(ctx, cfg.Disk, func() map[string]string { return homes(cfg.Sites) }, cfg.Log)

	if cfg.Log != nil {
		cfg.Log.InfoContext(ctx, "agent listening", "socket", cfg.Socket, "serveUser", cfg.ServeUser, "serveUid", uid)
	}

	return s.Serve(ctx)
}

// snippetCheck runs the allowlist check (ADR-0029) with the site's home
// from the registry and reports the problems per line.
func (h *siteOps) snippetCheck(_ context.Context, _ agentrpc.Caller, req agentapi.SnippetCheckRequest) (agentapi.SnippetCheckResponse, error) {
	res := agentapi.SnippetCheckResponse{Server: []agentapi.SnippetProblem{}, Root: []agentapi.SnippetProblem{}}

	// A reverse proxy site has no account and no files (ADR-0086).
	var home, socket string

	if req.Proxy == nil {
		var ok bool

		home, ok = h.m.Home(req.User)
		if !ok {
			return agentapi.SnippetCheckResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site " + req.User}
		}

		if req.PHP && h.php != nil {
			socket = h.php.Socket(req.User)
		}

		res.Home, res.WebRoot, res.PHPSocket = home, home+"/"+sites.WebRootName, socket
	}

	site, err := web.SnippetSite(home, socket, req.Proxy, req.Domains, req.App)
	if err != nil {
		return agentapi.SnippetCheckResponse{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	}

	for _, c := range []struct {
		src  string
		slot snippet.Slot
		out  *[]agentapi.SnippetProblem
	}{
		{req.Snippets.Server, snippet.SlotServer, &res.Server},
		{req.Snippets.Root, snippet.SlotRoot, &res.Root},
	} {
		_, err := snippet.Check(c.src, c.slot, site)
		if err == nil {
			continue
		}

		var se *snippet.Error
		if !errors.As(err, &se) {
			return agentapi.SnippetCheckResponse{}, err
		}

		for _, p := range se.Problems {
			*c.out = append(*c.out, agentapi.SnippetProblem{Line: p.Line, Msg: p.Msg})
		}
	}

	return res, nil
}
