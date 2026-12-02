# ADR-0088 An agency role between user and manager

**Status:** Accepted (Kim, 2026-12-02). **Date drafted:** 2026-12-02. **Decides:** Kim. **Related:** ADR-0010 (v1 scope, no reseller), ADR-0018 (API, token scopes), ADR-0029 (custom nginx snippets), ADR-0033 (hardening), ADR-0035 (users and roles), ADR-0048 (parked domains), ADR-0062 (Git deploy), ADR-0064 (malware scan), ADR-0070 (staging clones), ADR-0074 (backups of deleted sites), ADR-0076 (DNS-01), ADR-0084 (excluding a site from backups).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim hosts the sites of a web designer's customers on their server. The designer wants to manage those sites themselves, for example their backups, more than a `user` may today, but must not reach Kim's other sites or the server [V: Kim, 2026-12-02].
- ADR-0035 has three fixed roles [V: `internal/authz/authz.go`]:
  - `admin`: everything.
  - `manager`: every site, including creating and deleting sites, domains and TLS; no server settings, no users.
  - `user`: only the sites granted to them (`site_grants`), the day-to-day work there; no domains, TLS, limits, snippets, disabling or deleting.
- Neither fits. As a `manager` the designer would see and change every site on the server, including Kim's own customers. As a `user` it cannot add a domain, renew a certificate by hand, take a site offline, delete it, or set up a Git deploy [V: `authz.go` rules `mgrSite`].
- Every check goes through one closed table from action to roles, and a route matrix test covers every route for every role [V: `internal/authz`, `internal/serve/routes_test.go`]. A new role is one more column in that table, not new checks in handlers [A].
- Grants are stored only for the role `user`: a trigger refuses others, and leaving the role `user` deletes the grants [V: `internal/store/migrations/0021_roles_and_grants.sql`]. The role `CHECK` lists the three roles [V].
- Notifications reach a `user` only for events of granted sites [V: `internal/notify/notify.go` `reaches`].
- v1 has no reseller and no billing (ADR-0010). Custom roles and per-grant permissions are out of scope (ADR-0035) [V].

## Options

| Option | Pro | Contra |
|--------|-----|--------|
| **A. A fourth fixed role `agency`: grants like a `user`, on those sites the site rights of a `manager`** | One more column in the existing table; the matrix test covers it at once. Matches the request: full care of its own sites, nothing else | One more role to explain [A]. A fixed bundle: what an agency may do is decided once for all agencies |
| B. Per-grant permissions (a `user` with extra rights on some sites) | Fine-grained | Out of scope in ADR-0035; a UI and a test surface per grant, the kind of free combination ADR-0035 rejected as error-prone [A] |
| C. Make the designer a `manager` | No code | It sees and changes every site, including other customers' data. Not acceptable [A] |
| D. Keep `user` and let Kim do the rest | No code | The request stays unsolved; Kim does domain, TLS and deploy changes for it |

## Recommendation

**Option A.** A role `agency` ("Agency", in the German UI "Agentur"). Name decided by Kim (2026-12-02).

### What an agency sees

Only the sites granted to it, exactly like a `user`: lists leave out every other site, and a request for one answers `404`. It has no server pages (backups target and schedule, firewall, services, users, audit log, metrics, doctor).

### What an agency may do on a granted site

Everything a `user` may do (files, databases, cron, SSH keys, PHP settings, backups and restore, logs, maintenance mode, page and object cache, WordPress, deploys), plus:

| Action (authz) | `user` | `agency` | `manager` | Why the agency may |
|----------------|--------|-----------|-----------|---------------------|
| Domains, www redirect (`sites.domains:write`, `sites.www:write`) | no | **yes** | yes | Its customers' domains change; a claim on a name is limited to its sites and the panel already refuses a name another site uses [A] |
| Certificates by HTTP-01 (`sites.tls:write`) | no | **yes** | yes | Follows from the domains |
| Disable or enable the site (`sites.disabled:write`) | no | **yes** | yes | A customer stops paying the agency; reversible |
| Delete the site, remove its account (`sites:delete`, `sites.account:delete`) | no | **yes** (question 3) | yes | Backups of a deleted site stay until an admin removes them (ADR-0074), so Kim can still restore |
| Change the site type (`sites.type:write`) | no | **yes** | yes | Runs inside the site's own account and limits |
| Git repository and build commands (`sites.git:write`) | no | **yes** | yes | Builds run as the site user inside its isolation (ADR-0062) |
| Malware schedule, false positives, putting a file back (`sites.malware:manage`) | no | **yes** | yes | Only the site's own files |
| Refresh a staging clone (`sites.clone:refresh`) | no | **yes**, if it has both sites | yes | Both sites are the agency's |
| Page cache and object cache size (`sites.pagecache.size:write`, `sites.objectcache.size:write`) | no | **yes** | yes | Both count against the site's limits, which it cannot raise |
| Create a site, clone a granted site (`sites:create`, `sites:clone`) | no | **yes**, up to its maximum number of sites (below) | yes | Decided (Kim, 2026-12-02, question 2) |
| Exclude the site from backups (ADR-0084), new action `sites.backups.exclusion:write` | no | **yes** (question 4) | no today, **yes** with this ADR | Its customers, its call; the panel shows it on the site and in Kim's backup page [A] |

What stays with managers and admins, also on its own sites:

| Action | Who | Why not the agency |
|--------|-----|---------------------|
| Choose the storage pool of a new site (`pools:read`) | manager, admin | Disk space on Kim's volumes; an agency's new sites go to the default pool |
| Resource limits (`limits:write`) | manager, admin | Otherwise it raises its own quota |
| Let PHP start programs (`sites.programs:write`) | manager, admin | Undoes a hardening default (ADR-0033) |
| PHP pool mode "keep running" (`sites.php.mode:write`) | manager, admin | Holds memory of the whole server (ADR-0085) |
| Proxy targets in private networks (`sites.proxy.private:write`) | manager, admin | Reaches Kim's internal network |
| Park domains on delete (`sites:park`, `parked:*`) | manager, admin | Parked domains are server-wide |
| Custom nginx snippets, DNS-01, own real-IP ranges, move to another pool | admin | Server-wide effects (ADR-0029, ADR-0076, ADR-0059, ADR-0082) |
| Users and grants | admin | No reseller in v1 (ADR-0010) |

### Creating sites (question 2)

- An admin sets a **maximum number of sites** per agency account, a whole number from 0 to 1000, default 0 (cannot create sites). It is shown and changed in the user dialog.
- An agency may create a site, or clone one of its granted sites, only while it holds fewer site grants than its maximum. Grants an admin gives count as well, but an admin is never stopped by the maximum; it only limits what the agency creates itself. Deleting a site frees its place.
- The check runs in the same write transaction that creates the site row and its grant, so two parallel requests cannot both take the last place [A: SQLite serializes writers].
- A site the agency creates is granted to it in that transaction; until the grant exists the site is not visible to it.
- A new site of an agency gets the default storage pool and the default limits; the agency cannot choose either. The site name, its Linux account and the domains follow the same checks as for a manager.
- Reaching the maximum answers `409 site_limit_reached` with the maximum in the message. The panel shows "n of max sites" on the agency's site list.

### Accounts and grants

- Only an admin creates an agency and grants it sites, on the existing Users page. Grants work as for a `user`.
- A change between `user` and `agency` keeps the grants; a change to `manager` or `admin` deletes them, as today.
- **Second factor required**, like for `admin` and `manager`: an agency can change domains and delete sites [A].
- Notifications reach an agency for events of its granted sites, like a `user`.
- API tokens: the token dialog offers the scopes of the agency's actions; an agency's token is always limited to its sites, whether or not it names a site list. MCP works the same way, each tool through its own action.

### Implementation

- `internal/authz`: `RoleAgency`, a new rule kind "site, for agencies too" used by the rows above; `SeesAllSites` stays false for agencies; `NeedsSecondFactor` true. `ForSiteToken` keeps working because the agency is in the "everyone" list.
- Migration `0082`: the role `CHECK` gets `'agency'`, `users.max_sites INTEGER NOT NULL DEFAULT 0 CHECK (max_sites BETWEEN 0 AND 1000)`, the grant triggers accept `user` and `agency`, and only a change to `admin` or `manager` deletes the grants. SQLite needs the same column swap as migration 0021, with the triggers that name the column dropped and created again.
- The handler for the backup exclusion moves from `backups.server:write` to `sites.backups.exclusion:write` (site action for manager and agency). The OpenAPI document is regenerated.
- The route matrix test gets the agency with and without a grant.
- Panel: the role in the user dialog and the role list, grants shown for agencies, the site menu by role (the API still decides).
- Docs: roles page in the user documentation.
- Small PRs [E]: 1. migration and store; 2. authz and the matrix test; 3. backup exclusion action; 4. creating sites with the maximum (users API field `maxSites`, create and clone handlers); 5. panel (screenshots first); 6. docs.

## Consequences

- One more role to test; the matrix test grows by two columns [E: generated, little extra work].
- An agency who deletes a customer's site cannot undo that itself. Kim can restore it from the deleted site's backups as long as they are kept (ADR-0074).
- Who may exclude a site from backups changes: managers get it too, not only admins (question 4).
- The role is a fixed bundle. A wish like "agency, but without delete" means a new decision, not a setting.

## Scope

This is not reseller: the agency cannot create accounts, cannot give its customers access, and nothing is billed. If later the agency's customers should log in themselves (a `user` granted by the agency), that is reseller and needs its own ADR beyond v1 (ADR-0010).

## Risks to name openly

- **The maximum counts sites, not disk.** Each new site gets the default limits; if those are generous or unlimited, a few sites can still fill a volume. Kim should set default limits that fit before giving an agency a maximum above 0 [A].
- **Domains are claims on names.** An agency can add any domain that no other site uses, also one it does not own, and trigger Let's Encrypt rate limits for the server's IPv4/IPv6 [U: Let's Encrypt limits are per registered domain and per account; a failing validation counts against "failed validations"]. The same risk exists with managers today.
- **Shell access stays a lot of power**, as with a `user` (ADR-0035). The site isolation keeps it inside the site, not the role.
- **A forgotten table row** gives an agency too much or too little. The matrix test checks every route for the new role; the table itself needs review in the PR [A].
- Not a pentest.

## Out of scope

Per-grant permissions, custom roles, agencies who create users or grant sites to others, per-account disk or memory quotas (only the number of sites is limited).

## Open questions

1. A fourth fixed role with the site rights of a `manager` on its granted sites only, and no server pages (option A)? **Decided (Kim, 2026-12-02): yes, named `agency`.**
2. May an agency create sites (which would then be granted to it automatically)? **Decided (Kim, 2026-12-02): yes, up to a maximum number of sites per account that an admin sets.**
3. May an agency delete its granted sites? **Decided (Kim, 2026-12-02): yes**; the deleted site's backups stay for Kim (ADR-0074).
4. May an agency (and a manager) exclude its granted sites from backups (ADR-0084)? **Decided (Kim, 2026-12-02): yes**; the exclusion shows on the site and on the admins' backup page, and lands in the audit log.
