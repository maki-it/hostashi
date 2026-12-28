# ADR-0103 Virus scan for WordPress: originals and PHP in uploads

**Status:** Accepted (Kim, 2026-12-27); the check of the upload folder was removed on 2026-12-28 ([addendum 1](#addendum-1-no-check-of-the-upload-folder-2026-12-28)). **Date drafted:** 2026-12-27. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0017 (hardening presets), ADR-0033 (hardening), ADR-0061 (oneshot unit as the site user), ADR-0064 (virus scan), ADR-0069 (application profiles), ADR-0080 (WordPress management).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim asked on 2026-12-27 whether ClamAV can be made better for web hosting and WordPress.
- ClamAV finds samples it knows. A small web shell written for one site is not among them, and neither is a line added to a WordPress file.
- WordPress.org publishes checksums of every core release and of the plugins in its directory. There are none for themes (HTTP 404) and none for paid plugins [V: 2026-12-27].

Measured on 2026-12-27 on a WordPress 7.2 with popular plugins from the directory, in a test container [V]:

| Check | Result |
|---|---|
| Checksums, 14 plugins as downloaded | No false alarm. Four planted changes (a changed and an added file each in core and in a plugin) were all found. Largest plugin 0.5 s |
| Checksums, 49 plugins after activating them | No file changed. Two plugins had added files of their own, none of them with PHP code |
| PHP files below `wp-content/uploads` after activating the 49 plugins | 21 files; 20 do nothing (empty, a comment, or `exit` in the first statement), one answers 404 (WPForms) |
| Signatures of Linux Malware Detect (`rfxn.hdb`, `rfxn.ndb`) on 23,000 files | No false alarm, 71 MB of memory, 21 s. One of five small web shells written for the test was found |
| The YARA rules of the same project | No false alarm, none of the five found, 126 s, mixed licenses |

Not tested: sites that have run for years, imports, translation and template caches in the upload folder, multisite, paid plugins. The official ClamAV signatures could not be downloaded in the test container, so there is no direct comparison with them.

## Options

**Compare with the originals**

| Option | Pro | Contra |
|--------|-----|--------|
| A. `wp core` and `wp plugin verify-checksums` | Exists | The plugin check loads `wp-config.php` [V], so code of a hacked site runs and can fake the result |
| **B. Compare in Hostashi's own code, reading files only** | Runs nothing of the site; works without ClamAV | Own code to maintain |

**PHP in the upload folder**

| Option | Pro | Contra |
|--------|-----|--------|
| A. Report every PHP file | Simple | Every WordPress site gets a finding for its placeholders |
| **B. Report files that hold code, leave out what clearly does nothing** | One false alarm in 49 plugins, now a known exception | A file that hides its code from the check would be missed, so anything unclear is reported |

**Extra signatures**

| Option | Pro | Contra |
|--------|-----|--------|
| A. Always on | Nothing to decide | A third party gets a say in what is flagged; little gain in the test |
| B. A switch, off by default | Admins who want it have it | One more setting |
| C. A paid feed (malware.expert, 50 EUR a month) | Made for PHP | Cost; needs an account |
| **D. None** | Nothing to maintain, no third party | Small web shells outside WordPress stay unseen by ClamAV |

## Decision

The comparison with the originals and the check of the upload folder, each as option B, and no extra signatures. Kim decided this on 2026-12-27.

**1. Core and plugins against the originals**

- The version of WordPress and the names and versions of the plugins are read from the site's files as text. No PHP runs for it.
- The panel downloads the checksums from `api.wordpress.org` and `downloads.wordpress.org` and keeps them. It sends the name and version of a plugin, or the version and language of WordPress, and never a domain or a site name.
- The comparison runs in the site's scan unit: as the site's user, without network, with the home read-only.
- It runs with every scan of a whole site, by hand or on schedule, and also while ClamAV is switched off.
- Reported are changed files, and added files that hold PHP code. A changed `readme.txt` or `readme.md` is not reported.
- What cannot be compared is named: paid plugins, plugins that update from elsewhere, versions WordPress.org does not know.
- A changed file gets **Restore original** instead of quarantine, because WordPress may not run without it. An added file goes to the quarantine as any other.

**2. PHP in the upload folder** (removed, see addendum 1)

- The agent looks at the files ClamAV was given, below `wp-content/uploads` and with an ending PHP may run. It reads them as text, at most 1 MiB each. A link that leaves the home is not followed.
- A file is left out when it holds no code, or when its first statement ends the script. Anything else is a finding, `Hostashi.WordPress.UploadPHP`.
- Known harmless files of popular plugins are listed by their SHA-256.
- The real-time scan does not do this check.

**3. Extra signatures: not used**

- Kim first approved the switch and dropped it the same day, after learning that the signatures of Linux Malware Detect were last changed on 2026-05-24, by the date the server reports [V: 2026-12-27]. With one of five small web shells found, they are not worth a setting and a third party.

## Not in this ADR

- Themes, must-use plugins and loose files in `wp-content` or the web root: there is nothing to compare them with. ClamAV still reads them.
- The database. Injected scripts in posts or options are not found.
- Repairing a hacked site.

## Consequences

- Two new outbound addresses of the panel. WordPress.org learns the server's address and which plugin versions run on it. The docs name this.
- The checksums come over HTTPS and are not signed. Whoever controls WordPress.org could hide a change, but could also ship it as an update.
- A clean result still does not mean a clean site.
- No new `os/exec` exception for the comparison: systemd starts Hostashi's own binary. Restoring an original needs no WP-CLI either: the panel downloads the archive of the installed version from `downloads.wordpress.org`, takes out the one file and checks it against its published checksum; the agent moves the changed file to the quarantine and writes the original in its place.
- An original of more than 2.5 MB is not restored in the panel: it would not fit into a message to the agent.
- The version comes from the site's files. An attacker who changes it makes the plugin show up as not comparable, not as clean.
- Measured with the finished code on 2026-12-27: WordPress and 48 plugins, 72,744 published files, compared in 2.6 s without a false alarm; four planted changes were all found [V].
- Migration 0094 for the result of the comparison.
- Effort [E]: 3 PRs.

## Addendum 1: no check of the upload folder (2026-12-28)

**Status:** Accepted (Kim, 2026-12-28).

**Context**

- Version 1.38.0 had the check of decision 2 for one day. On Kim's server it flagged six files on two sites, all of them left by plugins: a settings file of BackupBuddy, and five test files of WP-Optimize 3.2 that only print 0 or 1 [V: contents seen, those of WP-Optimize compared with its source].
- Sites that have run for years hold many such leftovers. Each needs a look or an exception in Hostashi, for files nginx does not run anyway.

**Decision**

1. The check goes. A PHP file in the upload folder is flagged only if ClamAV knows it.
2. What keeps such a file from doing harm is the rule of the WordPress profile that nginx runs no PHP below `wp-content/uploads` (ADR-0017, ADR-0069).
3. The comparison with the originals stays as decided.
4. Migration 0095 deletes the findings of the check, except for files in the quarantine, which can still be put back.

**Consequences**

- A web shell in the upload folder that ClamAV does not know is not reported. It cannot be called over the web while the profile's rule is on. On a site without that rule it can. Code elsewhere on the site can still include such a file.
