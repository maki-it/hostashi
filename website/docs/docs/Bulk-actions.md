---
tags:
  - Sites
---

# Bulk actions

**For:** everybody. Each role sees the actions it may also take on a single item, and only on the items it reaches.
{ .hs-for }

Many lists in the panel can run one action on several items at once: back up ten sites, delete old databases, unblock a handful of addresses. A bulk action does exactly what the single action does, one item after the other, so the same rules and checks apply to each item.

## Select items

1. Click **Select** at the right end of the filters, or at the top right of the card when the list has no filters.
2. Tick the items. The box in the header selects every item shown, so filter the list first to select, for example, all sites of one customer. Items hidden by a filter are never selected.
3. The bar above the list shows how many items are selected and the actions. **Clear selection** empties it; **Done** ends the select mode.

An action that does not fit every selected item says so in its button: **Purge page cache (3/5)** runs for three of five sites and skips the other two with the reason, for example *the site has no PHP*.

![The sites list with four sites selected and the bulk actions above it](images/sites-bulk-bar.png)

## Confirm and run

Actions that delete, revoke, quarantine or take a site offline ask you to type the number and the noun first, for example **`3 databases`**. The panel lists every item it will touch and marks the ones it skips. The other actions start at once.

![Deleting three databases after typing the count](images/databases-bulk-delete.png)

While the action runs, the panel shows each item as *waiting*, *running*, *done*, *skipped* or *failed*:

- Up to four items run at the same time. Backups run one after the other, because the server backs up one site at a time.
- Keep the tab open until the run ends. **Stop** lets the running items finish and leaves the rest.
- **Try again for N failed** runs only the failed items once more. After **Close**, the failed items stay selected; when nothing failed, the select mode ends.

![The result of a bulk action with one site skipped](images/sites-bulk-result.png)

Every item gets its own entry in the [audit log](Audit-log.md), marked as part of the run. In the lists of sites, databases, users, parked domains and blocked addresses, admins (and managers where they read the log) get **Show in audit log**, which opens the entries of exactly that run.

## Lists and actions

| List | Actions |
|------|---------|
| [Sites](Sites.md) | back up now, purge page cache, change PHP version, flush object cache, flush [TYPO3](TYPO3.md) caches, maintenance on or off, start virus scan, renew certificate, apply limit preset, enable, disable |
| [Databases](Databases.md) | delete |
| [Users](Users-and-roles.md) | invite again, disable, enable, delete |
| [API tokens](API-tokens.md) | revoke |
| [Parked domains](Parked-domains.md) | change page, change owner (admins), renew certificate, unpark |
| [Firewall › Blocked addresses](Firewall.md) | unblock |
| Site › [Cron jobs](Cron-jobs.md) | pause, resume, delete |
| Site › [Virus scan](Virus-scan.md) findings | restore original, quarantine, false positive |
| Site › [SSH keys](SSH-and-SFTP.md) | delete |
| Site › [Access protection](Access-protection.md) users | remove |

Some actions keep their own rules:

- **Your own account** is always skipped in the list of users.
- **Invite again** only sends new links by email, to the address of each invitation. An invitation without an address is skipped; open the account to copy its link.
- **Disable sites** asks you to type the count, because disabled sites show their maintenance page.
- A **cron job the panel keeps for WordPress or TYPO3** can be paused, not deleted.
- While **password protection** is on, one access user stays.
- **Blocked addresses** are selected per page of the list.

Deleting sites and restoring backups stay single actions: they remove or replace a lot at once, and a slip in a selection would cost too much.
