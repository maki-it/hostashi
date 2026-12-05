# get.hostashi.com on the maintainer's server and apt-stats

How get.hostashi.com is served from a Hostashi site and how installations are counted ([ADR-0091](../../docs/adr/0091-counting-installations-from-apt-requests.md)). Nothing here is part of the package.

## What runs where

- `.github/workflows/pages.yml` deploys get.hostashi.com to GitHub Pages as before and force-pushes the same tree without the `hostashi_*.deb` packages to the branch `get`.
- A static Hostashi site for `get.hostashi.com` deploys the branch `get` with Git deploy, started by a repository webhook (as hostashi.com does with `website`).
- The site redirects the hostashi packages to the release assets, which are the same files (the Pages workflow checks this).
- `apt-stats@<site-user>.timer` runs every hour at :05. The first run after midnight appends the previous day to `/var/lib/apt-stats/<site-user>.csv`; every run writes the whole CSV plus the current day so far (`today`, never in the CSV) as `/var/lib/apt-stats/<site-user>.json`.
- `apt-stats-publish@<website-user>.timer` (every hour at :10) copies that JSON into the hostashi.com site as `stats/data/stats.json`, for the page hostashi.com/stats/ ([ADR-0091 addendum 1](../../docs/adr/0091-counting-installations-from-apt-requests.md#addendum-1-a-statistics-page-on-hostashicom-2026-12-04)). It runs as the site's user, so root never writes into a site's home.

## Setup on the server

1. Create a static site `get.hostashi.com` and set up Git deploy from `https://github.com/maki-it/hostashi.git`, branch `get`, document root the repository root. Add the webhook to the repository.
2. Add this custom snippet (server slot) to the site:

   ```nginx
   location ~ ^/apt/pool/main/h/hostashi/hostashi_([0-9]+\.[0-9]+\.[0-9]+)_(amd64|arm64)\.deb$ {
       return 302 https://github.com/maki-it/hostashi/releases/download/v$1/hostashi_$1_$2.deb;
   }
   ```

3. Install the counter as root:

   ```sh
   install -m 0755 tools/apt-stats/apt-stats.sh /usr/local/sbin/apt-stats.sh
   install -m 0644 tools/apt-stats/apt-stats@.service tools/apt-stats/apt-stats@.timer /etc/systemd/system/
   systemctl daemon-reload
   systemctl enable --now apt-stats@<site-user>.timer
   ```

4. Before switching DNS, check the site with the real host name:

   ```sh
   curl -sI --resolve get.hostashi.com:443:<server-address> https://get.hostashi.com/apt/dists/stable/InRelease
   curl -sI --resolve get.hostashi.com:443:<server-address> https://get.hostashi.com/apt/pool/main/h/hostashi/hostashi_<version>_amd64.deb
   ```

   The first answers 200, the second 302 to the release asset.
5. Lower the TTL of the `get` record (for example 300 s), then point it from `maki-it.github.io` to the server. Keep the custom domain in the Pages settings and the domain verified with GitHub, so nobody else can claim it while it points elsewhere.

## Statistics page

1. In the Git deploy settings of the hostashi.com site, add the shared path `stats/data` and deploy once. The page then lives in a release, its data in `.deploy/shared/stats/data`, which every deploy keeps.
2. Install the publisher as root, with the system user of the get site in `STATS_SOURCE` and the one of the hostashi.com site as the instance:

   ```sh
   install -m 0755 tools/apt-stats/apt-stats-publish.sh /usr/local/sbin/apt-stats-publish.sh
   install -m 0644 tools/apt-stats/apt-stats-publish@.service tools/apt-stats/apt-stats-publish@.timer /etc/systemd/system/
   install -d -m 0755 /etc/apt-stats
   echo 'STATS_SOURCE=/var/lib/apt-stats/<get-site-user>.json' >/etc/apt-stats/publish.env
   systemctl daemon-reload
   systemctl enable --now apt-stats-publish@<website-user>.timer
   ```

   After the first count (or `systemctl start apt-stats@<get-site-user>.service apt-stats-publish@<website-user>.service`) the page shows data.
3. In the panel, open the hostashi.com site, Access, turn on basic auth for "only these paths" with `/stats`. That covers the page and its JSON.

The page is not in the navigation, has `noindex` and is not in the sitemap. To publish it later, add it to the navigation in `website/zensical.toml` and remove the protection.

## Fallback

Point the `get` record back to `maki-it.github.io`. Pages is deployed on every release and runtimes update, so it is current. GitHub issues the TLS certificate again once the record points to it, which can take a while.

## Reading the numbers

```text
day,servers,installs,debs,apt
2026-12-03,4,1,1.24.0=1 1.25.0=2,3.0.3=2 3.1.11=1 other=1
```

- `servers`: distinct addresses that fetched `dists/stable/InRelease` that day. Every Hostashi server runs `apt update` once a day, so this estimates active installations. Servers behind one address count once, a server with changing addresses can count twice, a server that was off is missing.
- `installs`: downloads of `install.sh`, including people who only read it.
- `debs`: package downloads per version (new installs and upgrades). GitHub's download count of the release assets is a second source.
- `apt`: servers per apt version, a rough split by distribution.

Requests whose User-Agent contains `hostashi-ci` come from the release upgrade test in CI and do not count.

The CSV never holds an address. The access log keeps them for the log retention of the server.

The JSON holds the same numbers per day, with `debs` and `apt` as objects (`{"1.25.0": 2}`), plus `today`, the current day so far, which grows until midnight. Lines of the CSV that do not have the expected form are left out.

Test: `tools/apt-stats/test.sh`.
