# ADR-0098 Configurable site disk warnings

**Status:** Accepted (Kim, 2026-12-15: option A, server-wide only). **Date drafted:** 2026-12-15. **Decides:** Kim. **Related:** ADR-0015 (per-site limits), ADR-0022 (metrics), ADR-0044 (outgoing email), ADR-0052 (server dashboard), ADR-0057 (database size), ADR-0083 (CheckMK local check).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants to set when the disk warnings of sites appear and when they are reported, and to be able to turn them off completely [V: Kim, 2026-12-15]. The server's own file systems are not part of the request.
- Today every threshold is a constant in the code [V, 2026-12-15]:
  - Server file systems (`system.disk`): warning below 15 % free, failure below 5 % free or below 1 GiB free (`internal/doctor/doctor.go`).
  - Site disk space and files (`site.disk`) and site databases (`site.database`): warning from 80 %, failure from 95 % of the limit (`internal/doctor/doctor.go`, `internal/serve/limits_api.go`).
  - Email: from 90 % used for all three (`internal/notify/watch.go`).
  - The panel draws meters at 80/90 % (`web/src/ui/Chart.tsx`) and the overview lists sites from 90 % (`web/src/OverviewSites.tsx`).
- The doctor checks run in the agent. The panel, `hostashi doctor` and the CheckMK local check all ask the agent for them, so the agent must know the thresholds; a value passed only by the panel would make CLI and CheckMK disagree with the Health page [V: `internal/agent/doctor.go`, `cmd/hostashi/doctor.go`].
- The panel already has a key/value table `settings`, so no migration is needed [V: migration 0004].
- A server-wide setting is enough; no override per site [V: Kim, 2026-12-15].
- Some sites get a disk limit only as a safety net, for example sites a customer manages, and a warning at 80 % of it is noise there [A].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. Server-wide setting for site disk warnings: on/off, warning, critical and email percent** | One place; Health, CLI, CheckMK, email and meters agree; defaults stay as today; no migration; agent stays stateless | Not per site |
| B. Like A, plus an override per site and per limit preset | Fine control for single customers | More UI and API; needs a migration |
| C. Email threshold only, the rest stays fixed | Small change | Health and CheckMK keep warning where Kim does not want it; no off switch |
| D. Nothing new | No work | Kim's request stays open |

## Recommendation

**Option A.** Kim chose server-wide only (2026-12-15); B can follow later as an addendum if a real case appears.

1. **Scope.** The setting covers `site.disk` (disk space and files against the site's limit) and `site.database` (database size against its warning threshold, ADR-0057), which share the 80/95 % today. The server's own file systems (`system.disk`) keep their fixed thresholds.
2. **Values.** Warning 80, critical 95, email 90, all in percent of the limit, whole numbers 1–100, warning ≤ critical. The defaults are today's behaviour.
3. **Off switch.** "Site disk warnings" on/off, default on. Off means: the checks report OK and still show the use, no warning or failure, no email, no meter colours and no entry in the overview list; CheckMK sees OK. The quota itself stays enforced: a site at its limit still cannot write, it just is not reported. The card says so.
4. **Storage and agent.** The panel keeps the values in its `settings` table. The agent stays stateless: `doctor.run` gets an optional `siteDisk` field with the switch and the two thresholds, validates it (whole numbers 1–100, warning ≤ critical) and uses the defaults when it is missing. The panel sends its values with every call. `hostashi doctor` (and so CheckMK) reads them from the panel's report file `/var/lib/hostashi/doctor-panel.json`, which the panel already writes every 5 minutes, and passes them on; without the file it uses the defaults. No new agent operation, no new file, no `os/exec`. `site.database` is a check of the panel and reads the setting directly.
5. **Email.** `internal/notify` uses the email value instead of the fixed 90 for site checks, and sends nothing when the switch is off.
6. **Panel.** A card "Site disk warnings" on System → Panel (admins only): switch, three numbers, reset to defaults. Meters and the overview list use the same values via the API. Screenshots before the UI PR.
7. **API.** `GET`/`PUT /api/v1/settings/site-disk-warnings`, admin scope, OpenAPI updated; audit log entry with the diff.
8. **Docs.** The limits and notification pages in English and German name the setting.

## Consequences

- ADR-0015, ADR-0044 and ADR-0057 keep their numbers as defaults for sites; they become settings.
- With the switch off, a full site is only noticed when its writes fail.
- CheckMK and `hostashi doctor` follow the panel's values within 5 minutes of a change.
- The root CLI reads three numbers and a switch from a file the unprivileged panel writes; the agent validates them, and the worst a bad value can do is hide or show a site disk warning.
