---
tags:
  - Performance
  - PHP
  - WordPress
---

# Page cache

**For:** everyone who can change the site.
{ .hs-for }

The page cache keeps the pages that PHP generates and serves them to the next visitors straight from nginx, without starting PHP. A cached page costs almost no CPU and memory, so a site stays fast under many visitors and PHP pools can sleep more often. Changes show up after the cache time at the latest, or at once when the cache is emptied. nginx does this itself, so no Varnish is needed.

Every PHP site can have its own page cache. It is off until you switch it on. The cached pages are kept on disk in a folder that only the web server can read, not in the site's home, so the site's own code cannot change them.

## Switch it on

1. Open the site and go to the **App › Cache** tab.
2. Under **Page cache**, tick **Cache pages of this site**.
3. Choose the **Application**, the **Cache time** and, if needed, **Excluded paths** (below).
4. Click **Save page cache**.

![The Cache tab of a site with the page cache and the object cache](images/site-cache.png)

The switch is a checkbox that applies when you save, so the right application and excluded paths are live from the first cached page.

<div class="admonition warning" markdown>
<p class="admonition-title">Check that no page shows personal data without a login</p>

The cache cannot tell what a page contains. If your application shows personal data to a visitor who has no cookie and no `Cache-Control: private` header, for example through a token in the address, another visitor could get that page. Exclude such paths, or leave the cache off for that application.
</div>

## What is never cached

Whatever you choose, nginx always passes these requests to PHP:

- every method other than `GET` and `HEAD`, for example form posts;
- requests with an `Authorization` header;
- answers that set a cookie or say `Cache-Control: private`, `no-store` or `no-cache`, or `X-Accel-Expires: 0`;
- error pages other than 404.

The **Application** adds rules of its own:

| Application | Skips requests with these cookies | Skips these paths |
|-------------|-----------------------------------|-------------------|
| **WordPress** | logged-in users, password-protected posts, comment authors | `/wp-admin/`, `/wp-login.php`, `/wp-cron.php`, `/xmlrpc.php`, `/wp-json/`, previews |
| **WooCommerce** | as WordPress, plus the cart and session cookies | as WordPress, plus `/cart/`, `/checkout/`, `/my-account/`, add-to-cart and `wc-ajax` requests |
| **Other PHP application** | any cookie | none |

*Other PHP application* is safe for every application, because a cookie may mean a session. Sites that set analytics or consent cookies for every visitor then get fewer pages from the cache.

## Cache time and excluded paths

The **cache time** is 1, 5, 10, 30 or 60 minutes, 10 by default. A page is kept that long and then fetched from PHP again.

**Excluded paths** take one path per line, up to 50: `/path` is only that page, `/path*` every address that starts with it. Use them for pages that must always be fresh or that differ per visitor, for example a translated cart page such as `/warenkorb*`.

## Size

**For:** admins and managers, and agencies on their sites.
{ .hs-for }

The size is 64 MB to 4 GB, 256 MB by default. The cached pages count against the site's disk limit. When the cache is full, nginx drops the pages used least recently. Users see the size but cannot change it.

A [limit preset](Limits.md) can give new sites a page cache: choose a size under **Page cache** in the preset. A site that never had the page cache starts with the strict *Other PHP application* rules; switch to WordPress or WooCommerce on the site afterwards for more cached pages. Like the object cache, the preset switches the cache on when a site is created, imported or switched to the preset, and never switches it on or off later.

## Empty the cache

**Empty cache** on the same card removes every cached page at once; the next visits fill it again. Git deploys empty it after each new release, and on WordPress the panel empties it by itself when content changes, see [WordPress](WordPress.md#the-page-cache-empties-itself-when-content-changes). It can be emptied once every few seconds.

Another application can empty the cache on save with an [API token](API-tokens.md) that has only the scope `pagecache:purge`, limited to this site:

```sh
curl -X POST -H "Authorization: Bearer $TOKEN" \
  https://panel.example.com/api/v1/sites/<site>/page-cache/purge
```

## Check that it works

Every answer of a site with the page cache carries the header `X-Cache`:

| Value | Meaning |
|-------|---------|
| `HIT` | served from the cache |
| `MISS` | not in the cache yet; this answer fills it |
| `BYPASS` | a rule above sent the request to PHP |
| `EXPIRED` | the cached page was too old and was fetched again |

```sh
curl -sI https://example.com/ | grep -i x-cache
```

While a site is disabled or in maintenance, the cache is not used. It starts empty afterwards.

## API

- `GET` and `PUT /api/v1/sites/{name}/page-cache` read and change the switch, application, cache time and excluded paths (scopes `sites:read`, `sites:write`).
- `PUT /api/v1/sites/{name}/page-cache/size` changes the size (`sites:write`, admins, managers and agencies).
- `POST /api/v1/sites/{name}/page-cache/purge` empties it (`pagecache:purge`).
