# ADR-0091 Counting Hostashi installations from apt requests

**Status:** Accepted (Kim, 2026-12-04). **Date drafted:** 2026-12-04. **Decides:** Kim. **Related:** ADR-0013 (business model, "no telemetry"), ADR-0029 (custom nginx snippets), ADR-0033 (daily security updates), ADR-0050 (signed releases and apt repository), ADR-0053 (site logs), ADR-0062 (Git deploy), ADR-0079 (website on Hostashi).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge. Nothing here is legal advice.

## Context

- Kim wants to know how many Hostashi installations exist (2026-12-04).
- Today nothing is counted. `get.hostashi.com` (install script, apt repository with the suites `stable` and `runtimes`, WP-CLI mirror) is published by `.github/workflows/pages.yml` to GitHub Pages, which offers no access logs [V: `pages.yml`; U: Pages has no logs]. GitHub Pages limits: published site at most 1 GB, soft bandwidth limit 100 GB per month [V: GitHub docs "GitHub Pages limits", read 2026-12-04]. The current site is about 180 MB, of which 171 MB is the `stable` apt repository, mostly the `hostashi` packages of the last five releases for two architectures [V: Pages artifact size and `apt-repo.tar.gz` of v1.25.0].
- Every Hostashi server runs `apt update` once a day: the installer sets `APT::Periodic::Update-Package-Lists "1"` for unattended upgrades [V: `packaging/apt/52hostashi-unattended-upgrades`; ADR-0033]. Each run fetches `dists/stable/InRelease`, or gets a 304 for it, from get.hostashi.com [U: apt behaviour].
- The `.deb` files in `pool/main/h/hostashi/` are byte-identical to the release assets of the same version on GitHub (`hostashi_<version>_<arch>.deb`) [V: SHA-256 of `hostashi_1.25.0_amd64.deb` from both places, 2026-12-04]. GitHub sets no bandwidth limit for release assets, only files under 2 GiB and at most 1000 assets per release [V: GitHub docs "About releases", read 2026-12-04], and counts downloads per asset (`download_count`) [V: REST API]. Today those counts are near zero (0 to 5 per asset), because apt fetches from Pages, not from the release [V: 2026-12-04].
- apt follows an HTTP redirect from the repository to a GitHub release asset, which itself redirects to `objects.githubusercontent.com`, and checks the file against the hash in the signed index. Tested 2026-12-04 with apt 2.7 (Ubuntu 24.04), a local server for the v1.25.0 repository and a `302` for the `.deb` to `github.com/maki-it/hostashi/releases/download/v1.25.0/…`; the download had the expected SHA-256 [V]. Debian 13 (apt 3.0) and Ubuntu 26.04 are not tested yet [A: same behaviour].
- The packages of the `runtimes` suite and the WP-CLI phars are not release assets; they come from workflow artifacts [V: `pages.yml`]. They are small next to the `hostashi` packages [V: 171 of 180 MB are the `stable` repository].
- hostashi.com already runs as a static site on a web server of the maintainer that runs Hostashi, deployed from the branch `website` with Git deploy and a webhook (ADR-0079) [V: `.github/workflows/website.yml`]. Hostashi sites can carry custom snippets with `location` and `return` [V: `internal/snippet/snippet.go`]. Site access logs are written to the site's log directory, `root:root 0750`, readable through the panel, not by the site user [V: ADR-0053, `internal/web/nginx.go`]. The server keeps nginx logs for 7 days [V: `website/docs/privacy.md`].
- ADR-0013 (Accepted) rules out telemetry [V]. Counting requests that servers make anyway, on the server that answers them, adds nothing to the product.
- An IP address is personal data under the GDPR [U: CJEU C-582/14]. Logging it briefly for the operation and security of a web server is common practice under legitimate interest, Art. 6(1)(f) GDPR [U]. The privacy page already covers this for hostashi.com [V].

## Options

| Option | Pro | Contra |
|--------|-----|--------|
| A. Anonymous daily ping from the panel (opt-in or opt-out) | Exact counts per version and distribution | Code in the product, changes ADR-0013, consent questions under § 25 TDDDG [U]; Kim decided against it (2026-12-04) |
| **B. get.hostashi.com on the maintainer's server; it serves `install.sh`, the apt indexes, the `runtimes` suite and the WP-CLI mirror, and redirects the `hostashi` packages to the GitHub release assets** | Daily `InRelease` requests show active servers; GitHub counts package downloads per version; the large files stay on GitHub's CDN; nothing changes on installed servers (same URL); reversible by pointing DNS back to Pages | get.hostashi.com depends on one server: while it is down, installs and Hostashi updates fail; IP addresses in that server's logs for 7 days |
| C. Same as B, but the whole repository on the maintainer's server (no redirect) | Simplest nginx setup | All package traffic on one server; no per-version counts from GitHub |
| D. A CDN or object storage with access logs (for example bunny.net) | CDN stays; logs with shortened IPs | New provider, account and running costs. Hetzner Object Storage is ruled out (Kim, 2026-12-04) and has no TLS for custom domains [V: Hetzner docs] |
| E. Nothing | No work | No number |

## Recommendation

**Option B** (chosen by Kim, 2026-12-04).

1. **Hosting.** `pages.yml` keeps building and deploying the Pages site as today, so Pages stays a ready fallback. In addition it pushes the same tree, without `apt/pool/main/h/hostashi/`, as a single commit to an orphan branch `get`, as `website.yml` does for `website`. A static Hostashi site `get.hostashi.com` on the maintainer's server deploys that branch with Git deploy and a webhook (ADR-0062). The workflow knows nothing about the server.
2. **Redirect.** A custom snippet (ADR-0029) on that site:

   ```nginx
   location ~ ^/apt/pool/main/h/hostashi/hostashi_([0-9]+\.[0-9]+\.[0-9]+)_(amd64|arm64)\.deb$ {
       return 302 https://github.com/maki-it/hostashi/releases/download/v$1/hostashi_$1_$2.deb;
   }
   ```

   Only stable versions are in the repository (ADR-0050), so the version always matches a release tag. The signed `Packages` index still pins each file's SHA-256, so a wrong or changed asset fails the install instead of being used [V: apt checked the hash in the test].
3. **Counting.** A small script `tools/apt-stats/` (shell and awk, no dependencies) runs once a day on the maintainer's server as root through a systemd timer, reads the previous day from the get site's access log and appends one line per day to a CSV next to it:
   - `servers`: distinct client addresses with a `GET` on `/apt/dists/stable/InRelease` answered with 200 or 304, the estimate of active installations;
   - `servers_by_apt`: the same, split by the apt version in the `User-Agent` (`Debian APT-HTTP/1.3 (3.0.3)`), as a rough Debian/Ubuntu split [A: the two distributions ship different apt versions];
   - `installs`: requests for `/install.sh`;
   - `debs`: redirects per Hostashi version (new installs and upgrades).

   The CSV holds only these counts, never an address. GitHub's `download_count` per asset is a second source for package downloads.
4. **Accuracy**, stated in the docs, and the number is never presented as a total: servers behind one NAT address count once; a server with a changing address can count twice; a server that is off for a day is missing that day; installations that use their own mirror are not seen [A]. CI requests to get.hostashi.com (the get test) are excluded by address range or `User-Agent` if they show up [A: to be checked in the workflows].
5. **Availability.** If the maintainer's server is down, new installs and Hostashi updates fail until it is back; running servers keep working, and the distribution's security updates still install [A: `apt update` with one failing source updates the others; to be tested]. Fallback: point the `get` DNS record back to GitHub Pages, which stays deployed. A second source per server (`mirror+file:`) is possible later as its own change.
6. **Privacy.** The privacy page (German and English) moves get.hostashi.com from "GitHub Pages" to "the maintainer's server": IP address, time, path and user agent in the access log for 7 days, purpose operation, security and counting installations in aggregate, legal basis legitimate interest [U]; package files are delivered by GitHub, with a link to GitHub's privacy statement. Kim checks the wording.
7. **ADR-0013** is unchanged: the product sends nothing new.
8. **Tests.** A CI test serves the latest repository from a local nginx with the redirect to a local HTTPS server and runs `apt-get update` and `apt-get install` on Debian 13 and Ubuntu 26.04 (closes the [A] in Context). The `apt-stats` script gets a test with a fixed log file.
9. **Steps** (small PRs, after Accepted): ADR; `pages.yml` pushes the `get` branch; apt redirect test in CI; `tools/apt-stats/` with test; privacy page and docs. Then Kim, outward-facing: create the site and the snippet on the server, the webhook, the timer, and finally switch the `get` DNS record. Kim checks a day of counts before relying on them.

## Consequences

- Kim gets a daily estimate of active installations, a rough split by distribution, and downloads per version. No code in the product, no change for installed servers.
- get.hostashi.com depends on the maintainer's server for its small files; Pages stays deployed as a fallback reachable by one DNS change.
- The maintainer's server stores client IP addresses of get.hostashi.com for 7 days, as for hostashi.com; the counts themselves hold none.
- The `.deb` traffic moves from Pages to GitHub release assets; Pages bandwidth no longer limits growth.
- Release assets must not be deleted or replaced while their version is in the apt repository, or apt fails on the hash [A: the release workflow never replaces assets; to be checked].

## Open questions for Kim

None. Option B was chosen on 2026-12-04.

## Addendum 1: a statistics page on hostashi.com (2026-12-04)

**Status:** Accepted (Kim, 2026-12-05). Kim wants the counts shown as a graph on hostashi.com (2026-12-04). Kim decided that the page is not linked from the menu at first and that the path is protected with basic auth (2026-12-04).

**Context**

- The counts live only in `/var/lib/apt-stats/<site-user>.csv` on the maintainer's server (recommendation 3) [V: `tools/apt-stats/`].
- hostashi.com is a static Zensical site deployed from the branch `website` with Git deploy; a deploy replaces the release directory, shared paths are symlinks into `<home>/.deploy/shared` that survive deploys [V: ADR-0062, ADR-0079].
- A Hostashi site can protect only some path prefixes with basic auth in the panel (Access, "only these paths"); a prefix covers the path and everything below it, on every location of the site [V: ADR-0066].

**Recommendation**

1. **Data.** After appending the day, `apt-stats.sh` also writes `stats.json` from the whole CSV: one entry per day with `servers`, `installs`, `debs` (per version) and `apt` (per apt version). Only the numbers that are in the CSV, never an address. Written to a temporary file in the same directory and renamed, so the page never reads half a file.
2. **Where it is served.** The JSON goes to a shared path of the hostashi.com site, `stats/data/stats.json`, so a deploy keeps it and nginx serves it as a static file without a snippet [A: Git deploy creates a nested shared path inside a directory of the build; else a snippet `location = /stats/data/stats.json { alias …; }` below the home]. The unit gets `ReadWritePaths=` for exactly that directory, so the root service can write nowhere else in the site's home, even if the site replaced a path component with a link [A: the bind mount pins the directory resolved at start].
3. **Page.** `website/docs/stats.md` (hostashi.com/stats/), German and English like the privacy page: a line chart of active servers per day, bars of package downloads per day by version, and the apt versions of the latest day. Plain JavaScript and inline SVG in `website/docs/javascripts/stats.js`, loaded only by that page, no chart library, colours from the site's theme for light and dark. The page states that the numbers are estimates (recommendation 4). If the JSON is missing it says "no data yet".
4. **Visibility.** Not in the navigation, `noindex`, not in the sitemap if Zensical allows it. Kim protects `/stats` with basic auth in the panel (Access, "only these paths"), which also covers the JSON. Linking it later is one line in `zensical.toml` and removing the protection.
5. **Steps:** this addendum; `apt-stats.sh` writes the JSON (with test); the page (screenshots light and dark, desktop and phone first); README steps for the shared path, `ReadWritePaths=` and the access protection.

**Consequences**

- One more file written by root into a site's home, limited by `ReadWritePaths=`.
- The counts are reachable by whoever has the basic auth password; nothing else changes for privacy.
