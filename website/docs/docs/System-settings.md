---
tags:
  - Server admin
  - Panel admin
---

# System settings

**For:** admins. Managers and users do not see the page.
{ .hs-for }

Hostashi shows the server's hostname, time zone, clock and uptime, changes the hostname and the time zone, and reboots the server ([ADR-0060](https://github.com/maki-it/hostashi/blob/main/docs/adr/0060-time-zone-hostname-and-reboot.md)). The page also holds the panel's own settings and the server-wide settings for logs and the virus scan.

Open **System** in the Server part of the menu. The page has four tabs:

- **Server**: the server's facts, hostname, time zone, updates and reboot.
- **Panel**: the panel's certificate, its real IP, the site disk warnings and the [metrics](Metrics.md).
- **Logs & virus scan**: how long [site logs](Site-logs.md) are kept and the [virus scan](Virus-scan.md).
- **Branding**: your own name, logo, colour and links.

Links from the Health page and from emails open the right tab, for example `#/system?tab=panel`.

## Server

The first card shows the hostname, the time zone, the server's clock and whether it is synchronized, and the uptime. Below them it shows what the server runs on:

- **Operating system** from `/etc/os-release`, with the kernel release and architecture.
- **vCPUs / cores**: the logical processors the kernel runs, with the processor model where the kernel names one.
- **Memory**: the total RAM.
- **Public IPv4** and **Public IPv6**: the public addresses on the server's network interfaces, each with a copy button. Hostashi does not ask an outside service for them. **Behind NAT** means the server only has a private IPv4 address: the public one is on a router or the provider's network.

![The Server card on the System page](images/system-server.png)

**Reboot needed** appears when installed updates wait for a reboot, with the packages that asked for it. The server never reboots by itself.

## Hostname

Use lowercase letters, digits and hyphens. A full name such as `web2.example.org` works too, up to 64 characters. The panel's address and the sites do not change.

Hostashi sets the name through systemd and also:

- points the `127.0.1.1` line in `/etc/hosts` to the new name, so `sudo` and local lookups keep working;
- writes `/etc/cloud/cloud.cfg.d/90-hostashi-hostname.cfg` if cloud-init is installed, so it does not set the cloud's server name again at the next boot.

## Time zone

Type to search the list of zones the server knows. Before you save, the hint shows what the server's clock would read.

- The sites' cron jobs follow the new time zone at once.
- MariaDB uses it after its next restart (**Services**, MariaDB, restart).
- PHP keeps its own `date.timezone` (see [PHP settings](PHP-settings.md)).

## Updates

Shown on servers set up from the `hostashi` package. The card shows the installed Hostashi version and the newest one apt saw in the Hostashi repository (apt fetches the list once a day). The versions link to their release notes.

**Node.js and Python patches** shows the package `hostashi-runtimes`: newer patch releases of the pinned Node.js and Python lines, published as signed data in the suite `runtimes` of the Hostashi repository and installed by unattended-upgrades every day, independent of the switch below ([ADR-0077](https://github.com/maki-it/hostashi/blob/main/docs/adr/0077-automatic-security-updates-for-pinned-runtimes.md)). The agent then installs the new release with its checksum check. **Not set up** means the installer has not run since the package came; the Health page says so too.

The switch **Automatic updates** applies at once and is recorded in the audit log:

- **On**: unattended-upgrades installs new Hostashi versions together with the daily security updates. Each update keeps a copy of the panel database first. Hostashi writes `/etc/apt/apt.conf.d/53hostashi-auto-update` for it, the same file as the installer option `--auto-update`.
- **Off**: new versions wait for `sudo apt upgrade`. The **Health** page and an email say when one is out.

A later run of the installer without `--auto-update` leaves the switch as it is.

![The installed version and automatic updates on the System page](images/system-updates.png)

## Panel certificate

On the **Panel** tab. Shown when the panel has its own host name (see [Install](Install.md)). It works like a site's certificate (see [Domains and HTTPS](Domains-and-HTTPS.md)): Let's Encrypt renews it by itself, or you upload an own certificate or create a CSR. The panel's certificate cannot be deleted.

![The panel certificate and the real IP setting on the System page](images/system-panel.png)

The **Health** page warns about the certificate as **Panel certificate**: 21 days before it expires, as a failure 7 days before, and when getting or renewing it failed. It names the reason in a few words, such as "no DNS record". The row links back to this page, where the card says what to do and shows the full message of Let's Encrypt under **Technical message**. Admins also get an email (see [Email notifications](Email-notifications.md)).

![A warning about the panel certificate on the Health page](images/health-panel-tls.png)

## Real IP of the panel

On the **Panel** tab. Only for a panel address behind a CDN or load balancer. See [Real IP](Real-visitor-address.md).

## Site disk warnings

On the **Panel** tab. Sets when a site's disk space, files and [databases](Database-limits.md) count as almost full, measured against the site's [limits](Limits.md) ([ADR-0098](https://github.com/maki-it/hostashi/blob/main/docs/adr/0098-configurable-site-disk-warnings.md)). One setting for all sites:

| Field | Default | What it does |
|---|---|---|
| Warning from | 80 % | A warning on the **Health** page, in `hostashi doctor` and [Checkmk](Checkmk.md), on the site's **Limits** tab and on the overview |
| Critical from | 95 % | The same as an error |
| Email from | 90 % | An email in the category *Disk space* of the [email notifications](Email-notifications.md) |

Clear **Warn when a site fills its limits** to turn these warnings off: no site then shows a disk or database warning and no email goes out. The limits still apply, so a full site only shows when its writes fail. The numbers are kept for when you turn the warnings on again. **Reset to defaults** fills in the values above.

The server's own disks are not part of this setting and keep their fixed thresholds. `hostashi doctor` and Checkmk take a change within five minutes.

![The site disk warnings on the Panel tab](images/system-site-disk-warnings.png)

## Branding

On the **Branding** tab. Your own branding for everyone who uses the panel ([ADR-0104](https://github.com/maki-it/hostashi/blob/main/docs/adr/0104-branding-of-the-panel.md)). There is one branding per server, it shows at login already, and empty fields keep the Hostashi look.

| Field | What it does |
|---|---|
| Logo | A PNG up to 1024 × 1024 pixels or an SVG, at most 512 KiB. Shown in the sidebar, at login and as the browser icon. A square logo fits best |
| Name | Replaces *Hostashi* in the sidebar, at login, in the browser title and in the texts agencies and users read. At most 40 characters |
| Accent colour | The colour of main buttons, links and markers, as `#rrggbb`. If a colour would be hard to read on the light or dark surface, Hostashi shifts it and the preview shows the result. Warnings and errors keep their colours |
| Support, Imprint, Privacy | Links below the login form and in the sidebar. `https://` addresses; support also takes `mailto:` |

![The Branding tab with an own logo, name and colour](images/system-branding.png)

![The login page with own branding](images/login-branding.png)

Good to know:

- Texts for admins about the product itself, for example updates and the server's health, still say Hostashi.
- The link to this documentation in the sidebar shows for everyone. The documentation names Hostashi: clear **Show the documentation link to users too** and only admins see the link.
- **Open-source licenses** below the login form and on the account page always links to the source code of Hostashi. The license (AGPL-3.0) wants users to be able to get it. If you run a changed version, build it with `VITE_SOURCE_URL` set to the address of your source.
- Emails from the panel use the name and the colour, with the first letter of the name instead of the logo: emails hold no images. The sender name is a separate field under [Email](Email-notifications.md).
- [Adminer](Databases.md#browse-and-edit-the-data) shows the colour and the logo, or the first letter of the name. A change applies to sessions opened from then on.
- Authenticator apps and passkey dialogs show the new name for logins set up from then on. Existing ones keep working and keep their old label.
- Everyone who opens the panel's address can see the branding, also without a login.
- An SVG is stored as it is. Browsers do not run scripts in it: the panel only shows it as an image and serves it with a policy that blocks scripts.

## Reboot

**Reboot server…** asks you to type the hostname. Every site, the databases and the panel stop until the server is back, usually within one or two minutes. The page waits and reconnects by itself. If the panel does not answer for ten minutes, check the server in your hosting provider's console.

## Audit log

Each change is in the [audit log](Audit-log.md): `system.hostname` and `system.timezone` with the old and the new value, `system.reboot` with the hostname and whether updates waited for it, `settings.branding` with the changed fields of the branding.

## API and command line

| Route | Scope |
|-------|-------|
| `GET /api/v1/system`, `GET /api/v1/system/timezones` | `system:read` |
| `PUT /api/v1/system/hostname`, `PUT /api/v1/system/timezone` | `system:write` |
| `POST /api/v1/system/reboot` with `{"confirm": "<hostname>"}` | `system:write` |

On the server, as root: `hostashi system info`, `hostashi system timezones`, `hostashi system timezone ZONE`, `hostashi system hostname NAME` and `hostashi system reboot HOSTNAME` (see [Command line](Command-line.md)).

## Requirements

The agent talks to systemd-timedated, systemd-hostnamed and systemd-logind over the system bus. The installer adds the `dbus` and `tzdata` packages. Without a running bus the page says so and changes nothing.
