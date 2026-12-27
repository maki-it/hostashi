// SPDX-License-Identifier: AGPL-3.0-or-later

// Command hostashi is the single binary with three modes:
//
//	hostashi serve   unprivileged web process (user hostashi)
//	hostashi agent   root agent, Unix socket only, typed operations only
//	hostashi ping    CLI: ask the agent directly (root on the server)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/maki-it/hostashi/internal/acme"
	"github.com/maki-it/hostashi/internal/agent"
	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/dbjob"
	"github.com/maki-it/hostashi/internal/files"
	"github.com/maki-it/hostashi/internal/gitsync"
	"github.com/maki-it/hostashi/internal/nodeinstall"
	"github.com/maki-it/hostashi/internal/pythoninstall"
	"github.com/maki-it/hostashi/internal/reqid"
	"github.com/maki-it/hostashi/internal/runtimepins"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/serve"
	"github.com/maki-it/hostashi/internal/sitemail"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/typo3cli"
	"github.com/maki-it/hostashi/internal/wpcli"
	"github.com/maki-it/hostashi/internal/wpinstall"
	"github.com/maki-it/hostashi/internal/wpverify"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: hostashi <command> [flags]

commands:
  login [-token] [-name NAME] [URL]
            log in to the panel's API through the browser: prints a link and
            a code to approve in the panel, then stores an API token in
            ~/.config/hostashi/credentials.json; -token reads an existing
            token from stdin instead. URL defaults to http://127.0.0.1:8080;
            HOSTASHI_URL and HOSTASHI_TOKEN override the stored login
            (ADR-0058)
  logout    forget the stored token (revoke it in the panel if it leaked)
  whoami    show the account and panel the CLI talks to
  api [AREA [COMMAND [ARGS…]]]
            call any operation of the panel's API with the stored login,
            e.g. hostashi api sites list or hostashi api sites get blog;
            without arguments it lists the areas, -h explains a command
  serve     run the web process (never as root)
  agent     run the privileged agent (root only)
  ping      check that the agent answers
  doctor [-json | -checkmk]
            check the server and every site without changing anything (root
            on the server); exit code 3 if a check failed, 0 otherwise.
            -checkmk prints a Checkmk local check and always exits 0
            (ADR-0083)
  service list [-json] | service ID [SITE] ACTION
            show the managed services with their state and restarts, or
            start, stop, restart or reload one where the service catalog
            allows it, through the panel's API (needs hostashi login,
            ADR-0052)
  firewall bans [-jail JAIL] [-address TEXT] [-json] |
  firewall unban ADDRESS
            show the addresses fail2ban blocks, filtered by jail or by
            address, part of one or range such as 203.0.113.0/24, or
            unblock one in every Hostashi jail, through the panel's API
            (needs hostashi login, ADR-0078)
  system info | system timezones | system timezone ZONE |
  system hostname NAME | system reboot HOSTNAME
            show or change the server's time zone and hostname, or reboot it
            after typing its hostname, through the panel's API (needs
            hostashi login, ADR-0060)
  site create NAME DOMAIN[,DOMAIN...] [POOL] | site delete NAME | site list
            create a static site with its domains, delete a site with its
            data, or list the sites, through the panel's API (needs
            hostashi login)
  site move [-allow-no-quota] [-wait] NAME POOL
            move a site's files to another storage pool (ADR-0082): the
            site shows its maintenance page during the final pass;
            -allow-no-quota drops a disk limit the pool cannot enforce,
            -wait follows the move until it ends (needs hostashi login)
  pool add [-default] NAME PATH | pool remove NAME | pool list
            storage pools for site homes (ADR-0016, root on the server):
            PATH is a mounted, empty ext4 or XFS volume with nosuid,nodev
            and an /etc/fstab entry; Hostashi never formats or mounts;
            -default makes the new pool the default for new sites
  pool rename NAME NEWNAME | pool default NAME
            rename a pool (its path and sites stay) or make it the default
            for new sites, through the panel's API (needs hostashi login)
  site files NAME
            start the file manager's socket of a site and print its path
            (ADR-0040)
  site limits NAME [preset=NAME | KEY=VALUE...]
            show a site's limits, give it a preset, or change single values
            through the panel's API (needs hostashi login, ADR-0015); keys:
            memory, tasks, cpu-priority (low, normal, high), cpu-quota,
            disk, inodes, php-workers, db-size, db-connections; 0 means no
            limit, values left out stay as they are
  web apply  read the complete web state as JSON from stdin and make it live,
            e.g. {"sites":[{"user":"blog","domains":["blog.example.com"]}]}
  db list | db create SITE NAME | db delete NAME
  db user create DATABASE USER | db user password USER | db user delete USER
  db import DATABASE FILE | db export DATABASE FILE
            manage databases through the panel's API (needs hostashi
            login); FILE is relative to the site home and ends in .sql or
            .sql.gz; the password is read from stdin, an empty line lets
            the panel generate one
  backup run   one backup now (root; normally started by hostashi-backup.service)
  backup test  one connection test of the backup target (root; started by hostashi-backup-test.service)
  backup get | backup set | backup hostkey | backup start | backup status
            backup settings through the panel's API (needs hostashi login);
            set reads the settings as JSON and hostkey one public key from
            stdin; start runs a backup now
  backup restore SITE SNAPSHOT | backup restore-status ID
            restore a snapshot into a new directory restore-<time> in the
            site's home, through the panel's API (needs hostashi login)
  backup deleted [SITE] | backup restore-deleted SITE SNAPSHOT TARGET
            list deleted sites that still have snapshots, or the snapshots
            of one; restore one into the existing site TARGET (admins)
  backup delete-deleted SITE | backup keep-deleted SITE
            delete the backups of a deleted site with the next backup run,
            or keep them after all (admins)
  backup exclude SITE | backup include SITE
            leave a site's files and databases out of the backups from the
            next run on, or back it up again; its snapshots stay (admins)
  backup restore-run ID
            one restore (root; started by hostashi-restore@ID.service)
  backup site-run ID
            one backup of a site on demand (root; started by
            hostashi-backup-site@ID.service)
  backup key show
            print the repository password and the panel key to keep outside
            the server (root only, never available over the API)
  cloudpanel scan [-root DIR] [-json] [-full]
            read a CloudPanel server (root on the old server, or a read-only
            copy of its disk) and show which sites can be imported; changes
            nothing, hides snippets and cron commands unless -full is given
  cloudpanel database
            make a new password for the read-only database user on the old
            server and print the SQL to run there (shown once)
  cloudpanel import SITE REMOTE_USER DOCROOT [OLD_DB[:NEW_DB] ...] | cloudpanel import-status ID
            copy the files of DOCROOT (below /home/REMOTE_USER/ on the old
            server) into SITE's home as cloudpanel-import, and dump each old
            database into cloudpanel-import-db/NEW_DB-<time>.sql for
            "db import", through the agent (root on the server); run it
            again for the final sync
  cloudpanel scan-remote | cloudpanel scan-status ID
            scan the old server over the locked SSH key from here, through
            the agent (root on the server); the panel collects the report
  cloudpanel import-run ID
            one import (root; started by hostashi-import@ID.service)
  cloudpanel scan-run ID
            one scan of the old server over SFTP (root, then nobody;
            started by hostashi-cpscan@ID.service)
  instance import-run
            fetch the old server's panel state for an instance migration
            and seal its secrets again (root, then the panel user; started
            by hostashi-instance-import.service)
  instance import-status
            the record of that job, through the agent (root on the server)
  instance files-run ID
            one copy of a site's home from the old server (root, then the
            site user; started by hostashi-instance-files@ID.service)
  dbjob run ID | dbjob finish ID
            one import or export of a database on an external server and
            its cleanup (root; started by hostashi-dbjob@ID.service)
  node status | node install MAJOR
            the installed Node.js lines and the last installation, or start
            the installation of an LTS line, through the agent (root on the
            server, ADR-0054)
  node-install MAJOR
            download, check and unpack the pinned Node.js build of MAJOR into
            /opt/hostashi/node/MAJOR (root; started by
            hostashi-node-install@MAJOR.service)
  wp-run PHAR
            run the WordPress quick install with WP-CLI from the job in the
            unit's credentials (site user; started by hostashi-wp@SITE.service)
  typo3-run KIND PHP MODE DIR
            run one fixed command of the TYPO3 in DIR (site user; started by
            hostashi-typo3-task@SITE.service, ADR-0102)
  wp-compare HOME ORIGINALS
            compare the WordPress in HOME and its plugins with the published
            checksums in ORIGINALS (site user; started by
            hostashi-scan@SITE.service, ADR-0103)
  pagecache-purge SITE
            purge the page cache of SITE after its WordPress changed, and
            once more if it changed again within a few seconds (root;
            started by hostashi-pagecache-purge@SITE.service, ADR-0080)
  wpcli-install
            download and check the pinned WP-CLI phar into
            /opt/hostashi/wp-cli/VERSION (root; started by
            hostashi-wpcli-install.service, ADR-0069)
  python status | python install LINE | python remove LINE
            the installed Python lines and the last installation, start the
            installation of a line (for example 3.13) or remove one that no
            site uses, through the panel's API (ADR-0061)
  python-install LINE
            download, check and unpack the pinned CPython build of LINE into
            /opt/hostashi/python/LINE (root; started by
            hostashi-python-install@LINE.service)
  git-sync -url URL -branch BRANCH -cache DIR -release DIR -result FILE [flags]
            fetch a site's branch and write one commit into a new release
            directory (the site user, never root; started by
            hostashi-deploy@SITE.service, ADR-0062)
  user recover [-public-url URL] NAME
            reset NAME's password and second factors, enable the account
            and print a new invitation link (root; the way back in when
            the last admin is locked out)
  files-helper -home DIR [-idle DURATION]
            the file manager's helper for one site (the site user; started
            by hostashi-files@SITE.socket, ADR-0040)
  setup-token  print the one-time token for the first login (read as the serve user or root)
  completion bash|zsh|fish
            print the shell completion script; the installer puts it into
            each shell's completion directory below /usr/local/share
  version [-schema]
            print the version, or with -schema the database schema
            version this binary migrates to (package scripts, ADR-0050)
`

func main() {
	// Started as /usr/lib/hostashi/sendmail (a link to this binary), it is
	// PHP's sendmail program of the sites (ADR-0097).
	if filepath.Base(os.Args[0]) == "sendmail" {
		os.Exit(sitemail.Sendmail(context.Background(), os.Args[1:], os.Stdin, os.Stderr, sitemail.DialGateway))
	}

	os.Exit(mainWithSignals())
}

// mainWithSignals keeps the deferred stop out of the function that calls os.Exit.
func mainWithSignals() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return run(ctx, os.Args[1:], os.Geteuid(), os.Stdout, os.Stderr)
}

// run returns the process exit code: 0 ok, 1 runtime failure, 2 usage error.
func run(ctx context.Context, args []string, euid int, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	log := slog.New(reqid.Handler(slog.NewJSONHandler(stderr, nil)))
	cmd, args := args[0], args[1:]

	loadRuntimePins(log, runtimepins.DefaultPath, cmd == "agent")
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", agentapi.DefaultSocket, "agent socket path")

	var err error

	// The API client commands have their own flags and no agent socket.
	switch cmd {
	case "login":
		return apiLogin(ctx, args, stdout, stderr)
	case "logout":
		return apiLogout(args, stdout, stderr)
	case "whoami":
		return apiWhoami(ctx, args, stdout, stderr)
	case "api":
		return apiCommand(ctx, args, stdout, stderr)
	case "completion":
		return completionCmd(args, stdout, stderr)
	case "__complete":
		return completeCmd(args, stdout)
	case "__man":
		return manCmd(args, stdout, stderr)
	case "__mail-gateway":
		// One connection of hostashi-mail.socket (ADR-0097).
		if err := sitemail.GatewayMain(ctx); err != nil {
			fmt.Fprintln(stderr, err)

			return 1
		}

		return 0
	}

	switch cmd {
	case "serve":
		listen := fs.String("listen", "127.0.0.1:8080", "listen address (loopback only for now)")

		dbPath := fs.String("db", store.DefaultPath, "SQLite database path")

		keyPath := fs.String("key", secrets.DefaultKeyPath, "encryption key file for stored secrets (created on first start)")

		publicURL := fs.String("public-url", "", "address users open the panel at, e.g. https://panel.example.com (enables passkeys)")

		acmeDir := fs.String("acme-directory", acme.LetsEncrypt, "ACME directory for site certificates, empty turns certificates off")

		acmeCA := fs.String("acme-ca", "", "PEM file with an extra root CA for the ACME server (test CAs such as Pebble)")

		acmeChallenges := fs.String("acme-challenges", serve.DefaultChallengeDir, "directory for HTTP-01 challenge files, served by nginx")

		dbToolPort := fs.Int("db-tool-port", 0, "HTTPS port of the web database tool (Adminer), 0: off")

		metricsListen := fs.String("metrics-listen", "", "loopback IP and port that serves /metrics without a token, e.g. 127.0.0.1:9471 (empty: off)")

		mailIntake := fs.String("mail-intake", "", "socket where the mail gateway hands over PHP's mail() of the sites (ADR-0097), empty: off")
		if fs.Parse(args) != nil || fs.NArg() != 0 {
			return 2
		}

		if err = serve.CheckEUID(euid); err == nil {
			err = serve.Run(ctx, serve.Config{
				Listen: *listen, Socket: *socket, DBPath: *dbPath, KeyPath: *keyPath, PublicURL: *publicURL, Version: version, Log: log,
				ACMEDirectory: *acmeDir, ACMECAFile: *acmeCA, ACMEChallengeDir: *acmeChallenges,
				MetricsListen: *metricsListen, DBToolPort: *dbToolPort, MailIntake: *mailIntake,
			})
		}
	case "agent":
		serveUser := fs.String("serve-user", "hostashi", "the only unprivileged user allowed to call the agent")

		stateDir := fs.String("state-dir", agent.DefaultStateDir, "root-owned directory for the agent's site registry")
		panelPort := fs.Int("panel-port", agent.DefaultPanelPort, "HTTPS port of the panel's own address, served by nginx")
		dbToolPort := fs.Int("db-tool-port", 0, "HTTPS port of the web database tool (Adminer), served by nginx; 0: off")

		if fs.Parse(args) != nil || fs.NArg() != 0 || *panelPort < 1 || *panelPort > 65535 || *panelPort == 80 {
			return 2
		}

		if err = agent.CheckEUID(euid); err == nil {
			err = agent.Run(ctx, agent.Config{Socket: *socket, ServeUser: *serveUser, StateDir: *stateDir, PanelPort: *panelPort, DBToolPort: *dbToolPort, Version: version, Log: log})
		}
	case "ping":
		if fs.Parse(args) != nil || fs.NArg() != 0 {
			return 2
		}

		var r agentapi.PingResponse

		r, err = agentapi.Ping.Call(ctx, agentrpc.NewClient(*socket), agentapi.PingRequest{})
		if err == nil {
			fmt.Fprintf(stdout, "agent %s answered, caller uid %d\n", r.Version, r.CallerUID)
		}
	case "doctor":
		asJSON := fs.Bool("json", false, "print the checks as JSON")
		checkMK := fs.Bool("checkmk", false, "print the checks as a Checkmk local check")

		if fs.Parse(args) != nil || fs.NArg() != 0 || (*asJSON && *checkMK) {
			return 2
		}

		format := doctorText

		switch {
		case *asJSON:
			format = doctorJSON
		case *checkMK:
			format = doctorCheckMK
		}

		return doctorCmd(ctx, agentrpc.NewClient(*socket), doctorPanelFile, format, stdout, stderr)
	case "site", "web", "db", "pool":
		if fs.Parse(args) != nil {
			return 2
		}

		err = adminCmd(ctx, agentrpc.NewClient(*socket), cmd, fs.Args(), stdout)
		if errors.Is(err, errUsage) {
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "service":
		if fs.Parse(args) != nil {
			return 2
		}

		err = serviceCmd(ctx, fs.Args(), stdout)
		if errors.Is(err, errUsage) {
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "firewall":
		if fs.Parse(args) != nil {
			return 2
		}

		err = firewallCmd(ctx, fs.Args(), stdout)
		if errors.Is(err, errUsage) {
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "system":
		if fs.Parse(args) != nil {
			return 2
		}

		err = systemCmd(ctx, fs.Args(), stdout)
		if errors.Is(err, errUsage) {
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "backup":
		stateDir := fs.String("state-dir", agent.DefaultStateDir, "the agent's state directory with the site and database registries")
		if fs.Parse(args) != nil {
			return 2
		}

		a := fs.Args()

		switch {
		case len(a) == 1 && a[0] == "run":
			err = backup.RunOnce(ctx, backup.RunConfig{StateDir: *stateDir, Log: log})
		case len(a) == 1 && a[0] == "test":
			err = backup.TestOnce(ctx, backup.RunConfig{StateDir: *stateDir, Log: log})
		case len(a) == 2 && a[0] == "restore-run":
			err = backup.RestoreOnce(ctx, backup.RunConfig{StateDir: *stateDir, Log: log}, a[1])
		case len(a) == 2 && a[0] == "site-run":
			err = backup.SiteRunOnce(ctx, backup.RunConfig{StateDir: *stateDir, Log: log}, a[1])
		case strings.Join(a, " ") == "key show":
			err = showBackupKeys(euid, stdout)
		default:
			err = backupCmd(ctx, fs.Args(), stdout)
			if errors.Is(err, errUsage) {
				fmt.Fprint(stderr, usage)

				return 2
			}
		}
	case "cloudpanel":
		if len(args) > 0 && args[0] == "scan" {
			return cloudpanelCmd(args, stdout, stderr)
		}

		stateDir := fs.String("state-dir", agent.DefaultStateDir, "the agent's state directory")
		if fs.Parse(args) != nil {
			return 2
		}

		a := fs.Args()

		switch {
		case len(a) == 2 && a[0] == "import-run":
			err = cloudpanelImportRun(ctx, *stateDir, a[1], log)
		case len(a) == 2 && a[0] == "scan-run":
			err = cloudpanelScanRun(ctx, *stateDir, a[1], log)
		case len(a) >= 4 && a[0] == "import":
			err = printJSON[agentapi.CloudPanelImport](stdout)(agentapi.CloudPanelImportStart.Call(ctx, agentrpc.NewClient(*socket),
				agentapi.CloudPanelImportRequest{Site: a[1], RemoteUser: a[2], DocRoot: a[3], Databases: dbMaps(a[4:])}))
		case len(a) == 1 && a[0] == "database":
			var c agentapi.CloudPanelDBCredentials

			if c, err = agentapi.CloudPanelSourceDB.Call(ctx, agentrpc.NewClient(*socket), agentapi.CloudPanelDBRequest{}); err == nil {
				fmt.Fprintf(stdout, "-- Run this as root in MariaDB on the old server:\n%s\n", c.SQL)
			}
		case len(a) == 1 && a[0] == "scan-remote":
			err = printJSON[agentapi.CloudPanelScan](stdout)(agentapi.CloudPanelScanStart.Call(ctx, agentrpc.NewClient(*socket), agentapi.CloudPanelScanRequest{}))
		case len(a) == 2 && a[0] == "scan-status":
			err = printJSON[agentapi.CloudPanelScan](stdout)(agentapi.CloudPanelScanGet.Call(ctx, agentrpc.NewClient(*socket),
				agentapi.CloudPanelScanGetRequest{ID: a[1]}))
		case len(a) == 2 && a[0] == "import-status":
			err = printJSON[agentapi.CloudPanelImport](stdout)(agentapi.CloudPanelImportGet.Call(ctx, agentrpc.NewClient(*socket),
				agentapi.CloudPanelImportGetRequest{ID: a[1]}))
		default:
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "instance":
		stateDir := fs.String("state-dir", agent.DefaultStateDir, "the agent's state directory")
		if fs.Parse(args) != nil {
			return 2
		}

		switch a := fs.Args(); {
		case len(a) == 1 && a[0] == "import-run":
			err = instanceImportRun(ctx, *stateDir, log)
		case len(a) == 2 && a[0] == "files-run":
			err = instanceFilesRun(ctx, *stateDir, a[1], log)
		case len(a) == 1 && a[0] == "import-status":
			err = printJSON[agentapi.InstanceImport](stdout)(agentapi.InstanceImportGet.Call(ctx, agentrpc.NewClient(*socket), agentapi.InstanceImportGetRequest{}))
		default:
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "dbjob":
		stateDir := fs.String("state-dir", agent.DefaultStateDir, "the agent's state directory")
		if fs.Parse(args) != nil || fs.NArg() != 2 {
			fmt.Fprint(stderr, usage)

			return 2
		}

		cfg := dbjob.RunConfig{
			Dir: filepath.Join(*stateDir, "dbjobs"), StateDir: *stateDir, TempDir: os.TempDir(), Log: log,
		}

		switch fs.Arg(0) {
		case "run":
			err = dbjob.RunOnce(ctx, cfg, fs.Arg(1))
		case "finish":
			err = dbjob.Finish(cfg, fs.Arg(1))
		default:
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "node":
		if fs.Parse(args) != nil {
			fmt.Fprint(stderr, usage)

			return 2
		}

		c := agentrpc.NewClient(*socket)

		switch a := fs.Args(); {
		case len(a) == 1 && a[0] == "status":
			err = printJSON[agentapi.NodeStatus](stdout)(agentapi.NodeStatusOp.Call(ctx, c, agentapi.NodeStatusRequest{}))
		case len(a) == 2 && a[0] == "install":
			err = printJSON[agentapi.NodeStatus](stdout)(agentapi.NodeInstall.Call(ctx, c, agentapi.NodeInstallRequest{Major: a[1]}))
		default:
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "python":
		if fs.Parse(args) != nil {
			return 2
		}

		err = pythonCmd(ctx, fs.Args(), stdout)
		if errors.Is(err, errUsage) {
			fmt.Fprint(stderr, usage)

			return 2
		}
	case "python-install":
		if fs.Parse(args) != nil || fs.NArg() != 1 {
			fmt.Fprint(stderr, usage)

			return 2
		}

		if euid != 0 {
			err = errors.New("must run as root")

			break
		}

		err = (&pythoninstall.Installer{Out: stdout}).Install(ctx, fs.Arg(0))
	case "git-sync":
		// Runs in the deploy unit as the site user (ADR-0062).
		err = gitsync.Run(ctx, args, euid, stderr)
	case "node-install":
		if fs.Parse(args) != nil || fs.NArg() != 1 {
			fmt.Fprint(stderr, usage)

			return 2
		}

		if euid != 0 {
			err = errors.New("must run as root")

			break
		}

		err = (&nodeinstall.Installer{Out: stdout}).Install(ctx, fs.Arg(0))
	case "wp-run":
		// Runs in hostashi-wp@<site> as the site user (ADR-0069).
		err = wpcli.Main(ctx, args, euid, stdout)
		if err != nil && !errors.Is(err, context.Canceled) {
			// stdout is the run's log the panel reads; the same line
			// goes to stderr below, which the units send to the journal.
			fmt.Fprintf(stdout, "hostashi %s: %v\n", cmd, err)
		}
	case "typo3-run":
		// Runs in hostashi-typo3-task@<site> as the site user (ADR-0102).
		err = typo3cli.Main(ctx, args, euid, stdout)
		if err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintf(stdout, "hostashi %s: %v\n", cmd, err)
		}
	case "wp-compare":
		// Runs in hostashi-scan@<site> as the site user (ADR-0103). Its
		// stdout and stderr are both the scan log.
		err = wpverify.Main(args, euid, stdout)
	case "pagecache-purge":
		if fs.Parse(args) != nil || fs.NArg() != 1 {
			fmt.Fprint(stderr, usage)

			return 2
		}

		if euid != 0 {
			err = errors.New("must run as root")

			break
		}

		err = newPagecachePurge(*socket).run(ctx, fs.Arg(0))
	case "wpcli-install":
		if fs.Parse(args) != nil || fs.NArg() != 0 {
			fmt.Fprint(stderr, usage)

			return 2
		}

		if euid != 0 {
			err = errors.New("must run as root")

			break
		}

		err = (&wpinstall.Installer{Out: stdout}).Install(ctx)
	case "user":
		dbPath := fs.String("db", store.DefaultPath, "SQLite database path")
		publicURL := fs.String("public-url", "", "panel address for the link (default: from "+envFile+")")

		if len(args) == 0 || args[0] != "recover" || fs.Parse(args[1:]) != nil || fs.NArg() != 1 { //nolint:gosec // G602 false positive: len(args) == 0 is checked first
			fmt.Fprint(stderr, usage)

			return 2
		}

		err = userRecover(ctx, euid, *dbPath, *publicURL, fs.Arg(0), stdout)
	case "files-helper":
		home := fs.String("home", "", "the site's home directory")
		idle := fs.Duration("idle", files.DefaultIdle, "exit after this long without a request")

		if fs.Parse(args) != nil || fs.NArg() != 0 || *home == "" || *idle <= 0 {
			return 2
		}

		err = filesHelper(ctx, euid, *home, *idle, log)
	case "setup-token":
		dbPath := fs.String("db", store.DefaultPath, "SQLite database path")
		if fs.Parse(args) != nil || fs.NArg() != 0 {
			return 2
		}

		var tok string
		if tok, err = auth.ReadSetupToken(serve.SetupTokenPath(*dbPath), time.Now()); err == nil {
			fmt.Fprintln(stdout, tok)
		}
	case "version":
		schema := fs.Bool("schema", false, "print the database schema version instead")
		if fs.Parse(args) != nil || fs.NArg() != 0 {
			return 2
		}

		if !*schema {
			fmt.Fprintln(stdout, version)

			break
		}

		var n int
		if n, err = store.SchemaVersion(); err == nil {
			fmt.Fprintln(stdout, n)
		}
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			return 0
		}

		fmt.Fprintf(stderr, "hostashi %s: %v\n", cmd, err)

		if recordedFailure(err) {
			return exitRecordedFailure
		}

		return 1
	}

	return 0
}

// showBackupKeys prints what an administrator keeps outside the server.
func showBackupKeys(euid int, w io.Writer) error {
	if euid != 0 {
		return errors.New("must run as root")
	}

	e, err := backup.ExportKeys(backup.ConfigDir, backup.PanelKeyFile)
	if err != nil {
		return err
	}

	fmt.Fprintf(w, "Keep these values outside this server, for example in a password manager.\n"+
		"Without them the backups cannot be read after the server is lost.\n\n"+
		"repository:      %s\nrestic password: %s\n", e.Repository, e.Password)

	if e.AccessKeyID != "" {
		fmt.Fprintf(w, "access key ID:   %s\n                 (the secret key is not shown; create a new one at the provider if it is lost)\n", e.AccessKeyID)
	}

	if e.PanelKey != "" {
		fmt.Fprintf(w, "panel key:       %s\n                 (base64 of %s, needed to restore the panel's stored secrets)\n", e.PanelKey, backup.PanelKeyFile)
	}

	return nil
}

// filesHelper serves one site's files on the socket systemd passed
// (ADR-0040). It refuses root: every write must be the site user's.
func filesHelper(ctx context.Context, euid int, home string, idle time.Duration, log *slog.Logger) error {
	if euid == 0 {
		return errors.New("must not run as root (it runs as the site user)")
	}

	root, err := files.Open(home)
	if err != nil {
		return err
	}

	defer func() { _ = root.Close() }()

	ln, err := files.SystemdListener()
	if err != nil {
		return err
	}

	return files.Serve(ctx, ln, &files.Handler{Root: root, Log: log}, idle, log)
}

// loadRuntimePins puts newer Node.js and CPython pins from the package
// hostashi-runtimes over the built-in ones (ADR-0077), before any command
// reads them, so the agent, the panel and the install units agree. A bad
// file is reported and ignored; the built-in pins stay.
func loadRuntimePins(log *slog.Logger, path string, verbose bool) {
	res, err := runtimepins.Load(path)
	if err != nil {
		log.Warn("runtime pins file ignored", "err", err)

		return
	}

	for _, s := range res.Skipped {
		log.Warn("runtime pin ignored", "pin", s)
	}

	if verbose {
		for _, a := range res.Applied {
			log.Info("runtime pin from "+path, "pin", a)
		}
	}
}
