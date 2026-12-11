# ADR-0019 PHP package source and multiple PHP versions

**Status:** Accepted (Kim, 2026-11-18). **Date drafted:** 2026-11-18. **Decides:** Kim. **Related:** ADR-0015 (one FPM master per site), ADR-0005 (nginx.org as third-party apt source), ADR-0009 (supported distributions), Spike S5 (installer).

## Context

- Kim decided: **use official packages, no own fork** of PHP [V: Kim, thread, 2026-11-18].
- Kim also named the constraint: sites such as WordPress installations need **different, sometimes old, PHP versions** [V: Kim, thread, 2026-11-18].
- The distributions ship exactly one PHP: **8.4 on Debian 13, 8.3 on Ubuntu 24.04** [V: Spike S5, installed in containers].
- ADR-0015 plans one PHP-FPM master per site, so each site can use its own binary and configuration [V: ADR-0015].
- Hostashi installs only on fresh servers, so there is no existing PHP setup to respect [V: ADR-0009].

## Options

| Option | Pro | Con |
|--------|-----|-----|
| **A. Distribution packages only** | Boring, signed by the distro, security updates through the normal channel | One PHP version per server. Sites that need 7.4 or 8.1 cannot be hosted. Does not meet Kim's constraint |
| **B. Distribution default plus the sury.org repository for more versions** | Same repository mechanism on both distros. Covers PHP 5.6 to 8.5 on amd64 and arm64 [V: package indexes, 2026-11-18]. Versions install side by side [V: test below] | A third party that installs root-level packages. Its maintenance is not under our control |
| **C. Own fork or own builds** | Full control, own patches | We would build, test and ship every PHP security release for two distros and two architectures, alone. Rejected by Kim |
| **D. One container per PHP version** | Strong separation, any version | New runtime, networking and update model on a single-server panel. Conflicts with "boring tech" and ADR-0007 isolation plans |

## Recommendation

**B, with A as the default.** A fresh server gets the distribution PHP and works without any third-party source. Additional versions are an explicit admin action ("enable more PHP versions") that adds the sury.org repository, the same way ADR-0005 treats nginx.org [A].

What was checked [V unless marked]:

- `packages.sury.org/php` has `trixie` and `noble`, each with `amd64` and `arm64`. The package index lists `php5.6-fpm` to `php8.5-fpm` for both architectures on both distributions. A PPA mirror for Ubuntu (`ppa.launchpadcontent.net/ondrej/php`) exists as well, but the single `packages.sury.org` source avoids a second mechanism.
- In a Debian 13 container, with the repository added: `php8.4-fpm`, `php8.1-fpm` and `php7.4-fpm` installed together. Each has its own binary (`php-fpm7.4`, `php-fpm8.1`, `php-fpm8.4`), its own `/etc/php/<version>/` and passes `php-fpm<version> -t`.
- The key file contains two keys (`15058500A0235D97F5D10063B188E2B695BD4743`, `45BEA3E529112086C622F8A4B214EAC28059B8AC`). Like for nginx.org, the installer would pin these fingerprints and refuse any other key [A].
- **Side effect, resolved by Spike S10 [V]:** once the repository is added, the distribution's PHP packages are offered from sury.org as upgrades (23 packages on Debian 13, 13 on Ubuntu 24.04). Installing an extra version also replaces `php-common` with sury.org's. Without a pin this switches the default version silently at the next unattended upgrade. **With a pin, the default version stays on the distribution**: priority 100 for sury.org in general, 600 only for `php-common` and the versioned packages of every version except the distribution default. Tested on Debian 13 and Ubuntu 24.04: install works, `apt` is consistent, no pending PHP upgrades, `php-fpm<version> -t` passes for all versions. A pin that is too strict (100 for everything) breaks the install, because the extra versions need `php-common` from sury.org. See `spike/s10-php-sources/REPORT.md`.

Rules:

1. Agent operations are typed: `EnablePhpRepository` and `InstallPhpVersion{version}` with an **allowlist of versions**, never a free package name.
2. Each site stores its PHP version. Its FPM master runs that version's binary (ADR-0015). Switching a site's version is a normal, reversible site change.
3. Hostashi **shows end-of-life status** per version and warns before a site is put on an unsupported one. By the PHP release schedule (checked 2026-11-18, Spike S10) 8.2 receives security fixes only until 2026-12-31, 8.3 and newer for longer, and 8.1 and older are end of life [V]. Old versions are offered under an explicit "legacy" label, because Kim needs them for old applications.
4. Updates: `unattended-upgrades` gets the sury.org origin added, as for nginx.org [A].

## Named conflicts

- **Third-party source with root-level installs.** A sury.org package runs maintainer scripts as root. This is the same kind of trust as nginx.org, but weaker because it is one maintainer's repository [U]. Mitigation: explicit opt-in, pinned key fingerprints, source shown in the UI. It stays a conscious exception to "official packages only", not a hidden default.
- **Old PHP versions are insecure by nature.** Offering them is the product's value for legacy applications and its risk. The EOL warning and the per-site isolation (ADR-0007, ADR-0015) are the mitigation, not a fix.

## Consequences

- The installer step `php` keeps installing the distribution's `php-fpm` and stays unchanged for v1 [V: S5]. A new step enables the repository on request.
- Extension sets must be defined per version (the S5 list `php-mysql`, `php-gd` and so on exists for the default only).
- Several versions installed means more disk and more patch surface. The UI should list versions with no site using them and offer removal.
- If the sury.org repository disappears or changes its terms, the fallback is option A (one version) plus a documented list of affected sites [A].

## Implementation (2026-11-20)

- The installer option `--php-versions LIST` (for example `8.1,7.4`) runs `packaging/php/php-install` (since ADR-0036 a separate script, which the panel also uses): it fetches `packages.sury.org/php/apt.gpg` with `apt-helper`, accepts it only with exactly the two fingerprints above, and fetches it again when it expires within 60 days. It writes the source (`/etc/apt/sources.list.d/hostashi-sury-php.sources`), the pin of Spike S10 generated from the requested versions (`/etc/apt/preferences.d/hostashi-sury-php`), installs `php<version>-{fpm,cli,mysql,curl,gd,mbstring,xml,zip,intl,bcmath}` and disables the packages' own FPM units. The requested versions are kept in the installer's state, so a later run without the option keeps them. Without the option nothing of this happens.
- `unattended-upgrades` always allows `origin=deb.sury.org,archive=<codename>` (since ADR-0036, because the panel can add versions later); without the source it matches nothing. sury.org has no separate security archive, so every update of an extra version is installed; the pin keeps the default PHP on the distribution.
- Verified in the container test on Debian 13 (2026-11-20) [V]: PHP 7.4 and 8.1 from sury.org next to the distribution's 8.4; `php8.4-fpm` stays on Debian, `php-common` and the extra versions come from sury.org, `apt-get -s upgrade` has no pending PHP package, a second run changes nothing, and one site is served by 7.4, 8.1 and 8.4 in turn with mysqli, gd and intl loaded. This closes the runtime part of open question 2 for a test site; real traffic is still untested [U]. Ubuntu 26.04 runs in CI.
- Removing a version or the repository is not implemented yet.
- **sury.org's CDN (2026-11-21) [V]:** `packages.sury.org` caches every index file on its own for up to an hour (`max-age=3600`), while sury.org publishes several times an hour. `InRelease` and `Packages.xz`/`.gz` then often do not match for a long time (`File has unexpected size ... Mirror sync in progress?`), there is no `Acquire-By-Hash`, and apt does not fall back to another compression. This broke the installer test and would break a real server the same way: `--php-versions`, every later `apt-get update` of the installer, and the panel's PHP installation. `php-install update` now waits this out: on that error alone it tries again every 30 s for up to 10 minutes (below the unit's 15-minute timeout), switching between xz and gz indexes, which the CDN caches apart. The installer's steps use it for every `apt-get update`. The key download is tried three times. Source, key pin and priority pin are unchanged. The Launchpad PPA `ondrej/php` was checked as a source for Ubuntu (it has `Acquire-By-Hash`), but its `resolute` index is empty [V: 2026-11-21].

## Open questions

1. ~~Which versions are offered?~~ Decided (Kim, 2026-11-18, adjusted after Spike S10): PHP 8.3, 8.4 and 8.5 as standard, 8.2 (security support ends 2026-12-31), 8.1 and 7.4 as legacy on explicit request, 8.0 and older not offered. Checked on 2026-11-18 against `php.net/supported-versions.php` [V] (Spike S10): 8.2 gets security fixes only until 2026-12-31, 8.3 until 2027-12-31, 8.4 until 2028-12-31, 8.5 until 2029-12-31; 8.1 and older are end of life. Kim agreed (2026-11-18): 8.2 is legacy from the start. Added (Kim, 2026-11-20): PHP 8.6 as standard, released 2026-11-19, active support until 2028-12-31, security fixes until 2030-12-31 [V: php.net]; sury.org ships the fixed package set for trixie and resolute [V: package index, 2026-11-20].
2. ~~All PHP from sury.org once enabled, or pin the default version to the distribution?~~ Answered by Spike S10: pin as above. Open: the distribution PHP running with sury.org's `php-common` is verified at configuration level only, not under real traffic [U].
3. Is a PHP version also needed for the CLI per site (cron, SSH)? Probably yes, via the site's FPM version [A].

## Addendum 1: Imagick, SOAP and GMP for every PHP version (Kim's request, 2026-12-06)

**Status:** Accepted (Kim, 2026-12-06). **Date drafted:** 2026-12-06. **Decides:** Kim. **Related:** ADR-0036 (PHP versions from the panel), ADR-0045 (phpredis), ADR-0015 (limits per site), ADR-0033 (hardening).

**Context.**

- Every PHP version gets `fpm, cli, mysql, curl, gd, mbstring, xml, zip, intl, bcmath`, plus `redis` (ADR-0045); the distribution's version also has `pgsql` for the database tool (ADR-0051) [V: `packaging/install.sh`, `packaging/php/php-install`]. `opcache`, `exif`, `fileinfo`, `sodium`, `iconv` and `pdo` come with `php<version>-common` and `php<version>-fpm` [V: Debian 13 package index, 2026-12-06].
- Kim asked for Imagick next to GD (2026-12-06). WordPress's Site Health recommends it, and TYPO3 and Nextcloud use it [A]. Kim agreed to add SOAP and GMP too, and to leave APCu out until someone asks for it [V: Kim, thread, 2026-12-06].
- Availability, checked in the package indexes on 2026-12-06 [V]: Debian 13 has `php8.4-imagick` 3.8.0, Ubuntu 26.04 (universe) has `php8.5-imagick` 3.8.0, and sury.org has `php7.4-imagick` to `php8.6-imagick` 3.8.1 for `trixie` and `resolute`. All of them link the distribution's ImageMagick 7 (`libmagickcore-7.q16-10`: Debian 7.1.1.43+dfsg1-1+deb13u14, Ubuntu 7.1.2.18). sury.org does not ship ImageMagick itself. `php<version>-soap` and `php<version>-gmp` are built from PHP's own source, like `gd`.
- sury.org's `php<version>-imagick` provides `php-imagick` and breaks the distribution's `php-imagick` older than 3.8.1, the same way as `php<version>-redis` [V: package index]. So the distribution's version is installed by its versioned name.
- **ImageMagick's risk.** ImageMagick parses many formats, some of them through interpreters (MVG, MSL, SVG, PostScript via Ghostscript), and has a long CVE history, including remote code execution through crafted images ("ImageTragick", CVE-2016-3714) [V: public CVE record]. A site that runs Imagick on an uploaded file parses data from visitors. Debian's `/etc/ImageMagick-7/policy.xml` only blocks the URL/HTTP(S) coders and `@` file lists and sets resource limits [V: package `imagemagick-7-common`]. Without Ghostscript, PDF/PS fail anyway; in a test the default policy let a crafted HTML conversion crash PHP with "double free or corruption" [V: Debian 13 container, 2026-12-06].
- ImageMagick 7 reads `policy.xml` from every configuration path, `/etc/ImageMagick-7/` and `/usr/share/ImageMagick-7/` among them, and applies all of them [V: `magick -list policy`, Debian 13 and Ubuntu 26.04 containers]. `/usr/share/ImageMagick-7/policy.xml` is not part of any package. `/etc/ImageMagick-7/policy.xml` is a conffile: a changed copy makes dpkg ask on updates, and `unattended-upgrades` skips a package with a conffile prompt [U: unattended-upgrades documentation], which would hold back ImageMagick's security updates.
- WordPress creates AVIF sub-sizes when the image editor supports AVIF. Decoding comes with `libheif1`; encoding needs `libheif-plugin-aomenc`, a recommendation that `--no-install-recommends` leaves out [V: container test, both distributions].

**Options.**

| Option | Pro | Contra |
|---|---|---|
| **A. Imagick, SOAP and GMP for every version, with a strict policy of our own in `/usr/share/ImageMagick-7/policy.xml`** | Applies to FPM, cron, WP-CLI and SSH alike; no conffile change, so security updates keep flowing; the distribution's policy stays and only adds restrictions | One more file the installer keeps; formats outside the allowlist fail, also for site code that wants them |
| B. The same, but edit `/etc/ImageMagick-7/policy.xml` | Where admins look first | Conffile prompt on updates; `unattended-upgrades` would hold ImageMagick updates back |
| C. Point `MAGICK_CONFIGURE_PATH` at our policy in each pool and unit | No file below `/usr/share` | Needs to be set in FPM pools, cron, WP-CLI, deploy and SSH separately; easy to miss one |
| D. Imagick without our own policy | Least work | Parses every format ImageMagick knows from visitor uploads |
| E. No Imagick | No new attack surface | WordPress and other apps fall back to GD; Kim's request not met |

**Decision: A.**

- **Packages.** The distribution's PHP gets `php-soap`, `php-gmp` and `php<distro version>-imagick` (versioned name, like phpredis). Extra versions get `php<version>-soap` and `php<version>-gmp` always, and `php<version>-imagick` where apt has a candidate, because sury.org may build it later for a new PHP version (as for phpredis). Plus `libheif-plugin-aomenc` for AVIF.
- **Policy** `/usr/share/ImageMagick-7/policy.xml` (root, 0644), shipped in `packaging/php/` and kept by the installer step `php`:
  - no delegates (external programs), no filters, no `@` file lists;
  - coders: everything off, then read and write only for GIF, JPEG/JPG, PNG (with PNG8/24/32/48/64/00), WEBP, AVIF and HEIC/HEIF, plus the built-in XC, CANVAS and GRADIENT that libraries use to create blank images. SVG, PDF, PS/EPS, MVG, MSL, TXT/TEXT, LABEL, HTML, URL and the rest stay off;
  - resource limits per process: memory 256 MiB, map 512 MiB, disk 1 GiB, area 128 megapixels, width and height 16K pixels each, 120 s, list length 128. They only lower Debian's (1 GiB, 2 GiB, 2 GiB, 256 MP, 32K); the site's own limits (ADR-0015) still apply on top.
- **Package upgrades.** `php-soap`, `php-gmp` and `libheif-plugin-aomenc` become dependencies of the hostashi package. The versioned Imagick and the new packages of the sury.org versions cannot be: an upgrade runs the installer without apt (ADR-0050), so it starts `hostashi-php-extensions.service` (`php-install extensions`) in the background, whose `apt-get` waits for dpkg's lock, the same pattern as `hostashi-runtimes-install.service` (ADR-0077). Until it has run, sites on a version without Imagick keep working without it.
- **No panel change.** No new setting, migration, agent operation, API route or `os/exec` exception.

**Consequences.**

- `Imagick` is loaded on every site. Plugins that want SVG, PDF thumbnails or TIFF through Imagick get an error and usually fall back to GD or skip the step [A]. Widening the list needs a new addendum, not a per-site switch.
- **Residual risk.** The allowed coders (JPEG, PNG, GIF, WEBP, AVIF/HEIF) are the formats WordPress needs anyway and are parsed by the same libraries GD uses for most of them; the policy reduces ImageMagick's attack surface to roughly that, it does not remove it. Security updates come from the distribution: on Debian through `debian-security`; on Ubuntu ImageMagick and `php8.5-imagick` are in universe, which gets security updates only through community effort or Ubuntu Pro [A: Ubuntu's support policy for universe].
- Disk: about 20 MB more per PHP version for ImageMagick, libheif and the encoders [E].
- Existing servers get the packages and the policy with the next `install.sh upgrade` (also run by the package update).
- Work: one PR (installer, `php-install`, policy file, installer tests in both halves, docs EN/DE) [E].

## Addendum 2: PCRE2 from sury.org for the extra PHP versions (2026-12-11)

**Status:** Accepted (Kim, 2026-12-11). **Date drafted:** 2026-12-11. **Decides:** Kim. **Related:** Spike S10 (the pin), ADR-0036 (PHP versions from the panel), ADR-0077 (security updates).

**Context.**

- Since about 2026-12-10, every PHP build on sury.org (`php7.4` to `php8.6`, `cli` and `fpm`, for `trixie` and `resolute`) depends on `libpcre2-8-0 (>= 10.47)` [V: sury.org package indexes, 2026-12-11]. Debian 13 ships 10.46-1~deb13u3 (also in `trixie-security`) [V: Debian package index, 2026-12-11]; Ubuntu 26.04 has no newer one either [V: apt's resolver in the CI container]. sury.org ships its own `libpcre2-8-0` 10.49-1+debsuryorg [V].
- The pin of Spike S10 gives everything from sury.org priority 100 except `php-common` and the versioned packages of the extra versions. With 100, apt never picks sury.org's PCRE2 over the distribution's, so installing an extra PHP version fails ("Unable to satisfy dependencies"), on both distributions [V: installer tests on PRs 956, 964, 965, 2026-12-11]. On a server that already has extra versions, their security updates would be held back for the same reason [A].
- No other library that the PHP packages need is newer on sury.org than in the distribution [V: dependency comparison of `php7.4-*` and `php8.1-*` against Debian 13 and `trixie-security`, 2026-12-11].

**Options.**

| Option | Pro | Contra |
|---|---|---|
| **A. Add `libpcre2-*` to the priority-600 list** | Smallest change; the default PHP and every other package stay on the distribution | PCRE2, a library that `grep` and other base tools also use, then comes from sury.org on servers with extra PHP versions; its security updates come from sury.org |
| B. Raise sury.org to 500 for all packages | Fixes this and any future library of the same kind | Every package sury.org also ships (the default PHP among them) would switch whenever sury.org has a higher version; this undoes Spike S10 |
| C. Wait for sury.org or the distribution | No change | Extra PHP versions cannot be installed or updated until then; no date known |

**Recommendation: A.** It keeps the Spike S10 rule (only what the extra versions need comes from sury.org) and names the one new package family explicitly.

**Consequences.**

- Servers with extra PHP versions get PCRE2 10.49 from sury.org at the next installer run or upgrade; servers without extra versions are unchanged (no source, no pin).
- When an extra version is removed and none is left, PCRE2 stays at the installed sury.org version until the distribution ships a newer one [A].
- The installer test on both distributions checks that `libpcre2-8-0` comes from sury.org.
- No panel change, migration, API route or `os/exec` exception.
