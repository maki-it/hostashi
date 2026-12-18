---
tags:
  - Security
  - Logs
---

# Audit log

**For:** admins. Managers and users do not see the audit log.
{ .hs-for }

Hostashi writes every change made in the panel or through the API to an audit log: who did it, when, what it was and what it concerned. Failed logins and rejected API tokens are in it too. Entries cannot be changed or deleted, not even by an admin.

## View the log

1. Open **Audit log** in the Administration part of the menu.
2. The newest entries come first, grouped by day: **Today**, **Yesterday**, then the date. **Show older entries** loads the next 50.
3. Narrow the list with the filters above the table:
   - **Action**: one action, such as *Site created*, or a whole group, such as *All: Sites*.
   - **Account**: the exact username. An account that was deleted since keeps its name in the log and shows *(deleted)*.
   - **Target**: part of what the action concerned, usually a site, database or account name.
   - **IP address**: the exact address the change came from.
   - **Made through**: all entries, **Only API tokens** or **Only AI assistants (MCP)**.
   - **From** and **To**: days in your browser's time zone, both included.

   A click on an account, target, action code or address in a row sets that filter too. **Reset filters** clears them all.

The filters are part of the address, so you can bookmark or share a filtered view.

![The audit log with entries grouped by day](images/audit-log.png)

Each row has four columns:

- **Time**: the time of day. Hover over it for the full date and how long ago it was.
- **Event**: what happened, in words, with the target and the action's code below it, such as `site.pagecache.purge`. The export and the API use the code. A failed sign-in, a refused API token and a failed service action are marked in red with **Failed**.
- **By**: the account, the [API token](API-tokens.md) or [AI assistant](AI-assistants.md) it used, and the IP address of the browser or API client. The copy button beside the address copies it in full. An entry without an account shows where it came from instead: **Git webhook**, **Schedule**, **Not signed in** (for example a failed sign-in) or **Hostashi** (work the panel does by itself, which has no address).
- **Details**: what the panel recorded with the action. For an update it lists each field that changed, with the old value struck through and the new value next to it. Passwords, keys and cron commands never appear: the log only says that they changed.

Equal entries that follow each other, such as one file downloaded twelve times, show as one row with the number of times and the time range. Click the number to see each entry to the second, and **Fold** to close them again. The export always has every entry.

An entry made by a bulk action on a list shows **Bulk action**; a click on it shows only the entries of that run.

In the export and the API, a change made with an API token has `via: token` in its details, with the token's name (`apiToken`) and number (`apiTokenId`). A change by an AI assistant has `via: mcp` and the tool's name (`tool`). An entry without `via` was made in the panel in a browser, or by the panel itself. Entries written before Hostashi recorded tokens have no `via` either.

When the Hostashi plugin for WordPress empties the page cache on its own, no entry is written: it does not go through an account.

## Export

**CSV** and **JSON** at the top right download the log with the filters you set, oldest entry first, including the IP address and the changes of each entry. CSV opens in a spreadsheet; JSON suits scripts. Each export is itself written to the log, with its format and filters.

In the CSV file a cell that starts with `=`, `+`, `-` or `@` gets a leading `'`, so that a spreadsheet does not run a crafted username as a formula.

## API

The same data is available to API tokens with the scope `audit:read`, only for admins:

- `GET /api/v1/audit` with the optional query values `action`, `actor`, `target`, `ip`, `via` (`token` or `mcp`), `since`, `until` (RFC 3339), `limit` (1 to 200) and `before` (the `next` value of the previous page).
- `GET /api/v1/audit/actions` lists every action in the log.
- `GET /api/v1/audit/export?format=csv` or `format=json` with the same filters.
