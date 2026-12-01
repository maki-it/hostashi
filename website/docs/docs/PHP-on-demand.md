---
tags:
  - PHP
  - Performance
---

# PHP on demand

**For:** administrators; the per-site switch for everyone who can change the site.
{ .hs-for }

Every PHP site has its own PHP-FPM process. It takes about 12 MB of memory even when nobody visits the site. On a server with many quiet sites, most of the memory goes to these idle processes. With **PHP on demand**, a site's PHP starts on its first request and stops again after 15 minutes without requests ([ADR-0085](https://github.com/maki-it/hostashi/blob/main/docs/adr/0085-php-pools-on-demand.md)).

The setting is off by default.

## Switch it on

1. Go to **Server → Runtimes › PHP**.
2. Under **Start PHP on demand**, switch it on.

![The switch under Runtimes › PHP](images/php-on-demand.png)

Hostashi switches the PHP of every site that follows the server setting, about a second per site. Switching it off again starts their PHP and keeps it running.

## What changes for a site

- The first request after a quiet period takes longer: about 0.1 seconds for small scripts, about 0.1 to 0.5 seconds for applications such as WordPress, because PHP starts and fills its code cache again. Later requests are as fast as before.
- Sessions stay: they are kept in the site's own folder, not in PHP's temporary files, so visitors stay logged in.
- An uptime monitor that requests the site every few minutes keeps it awake.
- A PHP setting or version change does not wake a sleeping site. It uses the new values on its next start.

A site counts as idle when it has had no PHP worker and used almost no CPU for 15 minutes. If systemd reports neither number, Hostashi never stops it.

## Choose per site

Each site can override the server's setting. Open the site, go to **App › PHP** and choose under **PHP on demand**:

- **As set for the server**: the default, follows **Server → Runtimes › PHP**. The choice names what the server does now.
- **Start on demand, stop when idle**: this site's PHP starts on demand even when the server setting is off. Use it to let only a few quiet sites sleep.
- **Keep running**: this site's PHP runs all the time even when the server setting is on, for example for a shop or an API where every request should be fast.

![The PHP tab of a site with its PHP mode](images/site-php-mode.png)

## Services page

A sleeping site's PHP shows as **Idle** on the [services page](Services-and-dashboard.md#services), not as stopped or failed, and uses 0 MB on the [site usage](Site-usage.md) page. Its starts after a quiet period are not listed as service events. If the socket that waits for requests fails, PHP shows as failed and the usual service email goes out.

## Memory

Measured on a test server with 250 idle PHP sites: 4.2 GB with PHP always running, 1.1 GB with PHP on demand. How much a real server saves depends on how many sites get visitors within 15 minutes.
