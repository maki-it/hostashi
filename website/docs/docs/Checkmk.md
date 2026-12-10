---
tags:
  - Server admin
  - Monitoring
---

# Checkmk

**For:** admins with shell access.
{ .hs-for }

Hostashi can report its health checks to [Checkmk](https://checkmk.com/) as a *local check*: a small script that the Checkmk agent on the server runs, and whose lines become services on the host ([ADR-0083](https://github.com/maki-it/hostashi/blob/main/docs/adr/0083-checkmk-local-check.md)). You need nothing on the Checkmk server, no plugin and no rule.

The services are the same checks as on the **Health** page and in `hostashi doctor`: free space, storage pools, quota, nginx, MariaDB, fail2ban, firewall, updates, backups, failed systemd units, and per site its disk use, limits, certificate, PHP version and cache.

A few checks need the network or the panel's database, such as reverse DNS for sending email, external database servers and the virus scan. The panel runs them every 5 minutes and leaves the results for `hostashi doctor`, so they are services too.

## Set it up

The Checkmk agent must already run on the server. Then, as root:

```sh
install -d /usr/lib/check_mk_agent/local/300
ln -s /usr/share/hostashi/checkmk/hostashi /usr/lib/check_mk_agent/local/300/hostashi
```

The directory `300` makes the agent run the checks in the background and reuse the result for 300 seconds (5 minutes). The checks read the whole server, so do not run them at every agent call. A larger number, such as `600`, is fine too.

Then run a service discovery for the host in Checkmk and accept the new services. They all start with `Hostashi`. Run the discovery again after you add a site, so its services appear.

The link points to the script in the Hostashi package, so updates of Hostashi update it. To stop, remove the link.

## What you see

Each check becomes one service:

| Service | Example |
| --- | --- |
| `Hostashi <check>` | `Hostashi system.disk`, `Hostashi system.backup`, `Hostashi service.nginx` |
| `Hostashi <check> <site>` | `Hostashi site.tls shop`, `Hostashi site.disk shop` |

`<site>` is the site's system name. Checks that belong together, such as the free space of several file systems, are one service with the worst state of them. OK, warning and failure on the Health page are OK, WARN and CRIT in Checkmk. The hint on the Health page, what to do, is in the service's details.

Two services carry a metric, so Checkmk can graph it:

| Service | Metric | Meaning |
| --- | --- | --- |
| `Hostashi site.tls <site>` | `cert_days_left` | Days until the site's certificate ends |
| `Hostashi system.backup` | `backup_age_hours` | Hours since the last backup finished |

The thresholds are Hostashi's own, the same as on the Health page and in the [email notifications](Email-notifications.md). For example, a certificate warns 21 days and fails 7 days before it ends, and a backup fails when no run has finished for the interval plus two hours.

If the agent of Hostashi does not answer, you see one critical service `Hostashi agent`.
If the panel has not written its checks for 20 minutes, `Hostashi panel.checks` warns; check the panel with `systemctl status hostashi`.

You can look at the output yourself:

```sh
hostashi doctor -checkmk
```

```text
0 "Hostashi system.os" - Debian GNU/Linux 13 (trixie) is supported
1 "Hostashi system.units" - failed systemd units: freshclam-once.service\nSee why with systemctl status UNIT and journalctl -u UNIT. ...
0 "Hostashi system.backup" backup_age_hours=3 the last backup finished at 2026-11-30 02:14 UTC (3 hours ago)
0 "Hostashi site.tls shop" cert_days_left=74 certificate valid until 2027-02-12 (74 days)
```

## Failed systemd units

`Hostashi system.units` warns for every unit that systemd shows as failed, also outside Hostashi. Checkmk's own check for systemd services reports them too, so a failed unit may show up twice. After you fixed the cause, clear the state with `systemctl reset-failed UNIT`; until then the warning stays.

## Metrics

For graphs of CPU, memory and traffic per site, Hostashi also serves [metrics](Metrics.md) in the Prometheus format. Checkmk can read them through a Prometheus server; this has not been tested with Hostashi.
