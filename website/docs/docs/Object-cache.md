---
tags:
  - Performance
  - PHP
  - WordPress
---

# Object cache

An object cache keeps the results of expensive work, such as database queries, in memory between requests. WordPress and many other PHP apps can use one through a plugin. Hostashi gives every site that wants one its own cache: a Valkey server (an open-source fork of Redis that speaks the same protocol) that runs as the site's own user. Memcached is not available.

The cache is off until you switch it on. It listens only on a socket that the site's own user can open, with no network port and no password. Other sites and other users on the server cannot reach it. It holds nothing worth keeping: a restart or **Flush cache** empties it, and it is not backed up.

## Switch it on

**For:** everyone who can change the site.
{ .hs-for }

1. Open the site and go to the **App › Cache** tab.
2. Under **Object cache**, switch it on. It starts with 64 MiB.
3. For an app other than WordPress, copy the connection details shown there into the app.

![The Cache tab of a site with the page cache and the object cache](images/site-cache.png)

### WordPress

On a WordPress site the panel connects WordPress for you. It installs the plugin *Redis Object Cache* from wordpress.org and activates it. It sets these lines in `wp-config.php`, with the site's name filled in:

```php
define( 'WP_REDIS_SCHEME', 'unix' );
define( 'WP_REDIS_PATH', '/run/hostashi-valkey/<site>/valkey.sock' );
define( 'WP_REDIS_PREFIX', '<site>' );
```

Then the plugin puts its drop-in `wp-content/object-cache.php` in place. When you switch the cache off, the panel removes the drop-in and deactivates the plugin. The plugin and the lines in `wp-config.php` stay, so switching the cache on again is quick. The plugin updates like every other plugin, also through the [WordPress overview](WordPress.md#wordpress-overview).

If `wp-content/object-cache.php` belongs to another plugin, such as another cache plugin, the panel leaves it alone and does not connect WordPress. Remove that plugin's object cache first if you want to use the site's own cache. A drop-in of *Redis Object Cache* that points somewhere else, as after a move from another server, is pointed at the site's socket.

Other apps connect to the Unix socket `/run/hostashi-valkey/<site>/valkey.sock` without a password, database 0.

## Size

**For:** admins and managers, and agencies on their sites.
{ .hs-for }

The size is 32 to 1024 MiB and at most half of the site's memory limit, so the cache cannot take the memory PHP needs. When the cache is full, it drops the entries used least recently. Change the size on the same card; the cache restarts and is empty afterwards.

The cache's memory counts against the site's memory limit, because it runs in the site's own resource group.

## Default in a limit preset

**For:** admins.
{ .hs-for }

A limit preset can switch the object cache on for its sites: under **Limits**, edit the preset and choose a size under **Default for new sites**. A site gets the cache when it is created, imported or switched to the preset. If you change the size in the preset later, sites that follow the preset and have the cache on get the new size; the preset never switches a site's cache on or off afterwards. The size must be at most half of the preset's memory limit.

## Flush and switch off

**Flush cache** empties it at once, for example after a change the app does not notice. Switching the cache off stops it and removes its settings. While a site is disabled, its cache is stopped as well and starts again when the site is enabled.

## What the cache refuses

Commands that change the server itself (`CONFIG`, `SHUTDOWN`, `DEBUG`, `MODULE` and the like) are refused. Reading, writing, `FLUSHALL` and `INFO` work.

## Moving from CloudPanel

The import notices a WordPress site that used an object cache (a `wp-content/object-cache.php`) and switches the site's own cache on with the default size. On the old server the plugin connected to `127.0.0.1:6379`; that address is not there on Hostashi. With *Redis Object Cache*, the panel points it at the site's socket the next time it reads the site's WordPress, for example when you open the **WordPress** tab. With another plugin, change its settings yourself, otherwise it cannot connect and the site runs without a cache.

## Health and metrics

The **Health** page checks that every switched-on cache runs and that its socket is private, and that the server-wide Valkey service of the distribution stays off. With [metrics](Metrics.md) on, Prometheus gets `hostashi_site_object_cache_up`, `hostashi_site_object_cache_memory_bytes` and `hostashi_site_object_cache_max_bytes` per site.
