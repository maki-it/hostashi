---
tags:
  - Security
  - Server admin
---

# Firewall

**For:** panel admins.
{ .hs-for }

Hostashi runs its own firewall (nftables). It lets in SSH, the websites and the panel, and drops everything else. Outgoing traffic is not limited. If your provider has a firewall in front of the server as well, that one still applies: open a port there too.

Open **Server → Firewall**. The tab **Firewall** holds the rules below and the allowlist for API tokens; the tab **Blocked addresses** shows what fail2ban blocks (see [Blocked after failed logins](#blocked-after-failed-logins)).

## What is always open

Ports 80 and 443 (TCP, and UDP for HTTP/3) are always open for the sites and cannot be closed in the panel. SSH (22) and the panel port (8443) are open to everyone until you set an allowlist.

## Allowlists for SSH and the panel

Under **Allowlists**, enter the addresses or networks (for example `203.0.113.7` or `198.51.100.0/24`) that may reach SSH or the panel. Everyone else is dropped. The page shows **your address as the panel sees it**, so you do not lock yourself out.

If the panel runs on port 443 under its own host name, its allowlist is checked by nginx instead (see [Install](Install.md#panel-without-a-port)).

![The Firewall page](images/firewall.png)

Where API tokens are accepted from is set on the same page, in its own card; see [API tokens](API-tokens.md#limit-where-tokens-are-accepted-from).

## Open more ports

Under **Opened ports**, add a port or a range (`3000` or `6000-6010`), the protocol and, optionally, the addresses it is open to.

## Every change rolls back unless you confirm it

A wrong rule could cut you off, so each change is tested first:

- **Panel access changed:** your browser checks that the panel still answers and confirms on its own.
- **SSH allowlist changed:** the panel asks you to open a **new** terminal and log in over SSH. Keep the session you have open until that works, then choose **SSH works, keep the rules**.

Without a confirmation the rules roll back after the time shown on the page. The page then says that the last change was rolled back.

## Blocked after failed logins

Independent of these rules, fail2ban blocks addresses for a while after repeated failed SSH or panel logins, after repeated wrong passwords on a site with [access protection](Access-protection.md), and after 10 failed WordPress logins within 10 minutes on a site whose hardening rate-limits `wp-login.php` (the WordPress and WooCommerce [application profiles](Application-profiles.md) do). An address that is blocked again and again is blocked from everything, SSH included, for a week.

A block applies to the whole server: a blocked address reaches none of its sites for an hour, not only the WordPress login. To keep a site out of the WordPress login check, remove `wp-login.php` from its rate limited files on the site's **Security › Hardening** tab.

Behind a CDN or proxy such as Cloudflare, fail2ban still counts the failed logins of a site with the [real visitor address](Real-visitor-address.md) setting, but the block does not stop that visitor: the connections come from the CDN, whose addresses are never blocked. Use the CDN's own protection for such sites.

For IPv6, fail2ban blocks the whole /64 network of the address, because one connection usually has a /64 of its own and an attacker can pick a new address in it for every attempt. When the /64 also holds an address of this server (a network shared with other customers), only the single address is blocked. Unblocking an address lifts the block of its /64.

The tab **Blocked addresses** on the Firewall page shows each blocked address, why it was blocked, since when and until when, and how many failed logins each kind of protection has counted. Filter the list by **Block type** (SSH logins, panel logins, password-protected sites, WordPress logins, repeat offenders; WordPress logins only while a site needs it) and by IP address: a part such as `203.0.113.`, a full address, or a range such as `203.0.113.0/24` or `2001:db8::/32`. The list shows 50 addresses per page, newest first, so it stays quick with thousands of blocked addresses. When a customer or you were locked out by mistake, choose **Unblock** next to the address and confirm. The address is unblocked everywhere at once; new failed logins block it again. Every unblock is in the audit log.

![Blocked addresses on the Firewall page](images/firewall-bans.png)

On the command line, `hostashi firewall bans` lists the blocked addresses (`-jail JAIL` and `-address TEXT` filter like the page) and `hostashi firewall unban ADDRESS` unblocks one. If fail2ban does not run, the card says so and **Health** shows a warning.

### Never block your own addresses

Under **Never block**, below the list, add the addresses and ranges that fail2ban should never block, such as your office (`203.0.113.7`), a VPN (`2001:db8:4d2::/48`) or the monitoring server, each with a short note. **My address** adds the address the panel sees for your browser. **Save** applies the list at once to every kind of protection, SSH included, and unblocks addresses on the list that were blocked.

Add only addresses you trust: from them, passwords can be tried without limit. Ranges wider than `/16` (IPv4) or `/32` (IPv6) are refused, and the form warns about anything wider than `/24` or `/48`. Loopback is never blocked anyway. The server's own addresses do not need an entry either.

![The never-block list on the Firewall page](images/firewall-never-block.png)

Several addresses can be unblocked at once: see [Bulk actions](Bulk-actions.md).

## Without the Hostashi firewall

A server installed with `--no-firewall` has no Hostashi firewall; the page says so. Use this only behind a provider firewall. To add more ports at install time instead, use `--firewall-allow PORT/PROTO`.
