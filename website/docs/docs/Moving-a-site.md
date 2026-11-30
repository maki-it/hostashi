---
tags:
  - Sites
  - Files
---

# Moving a site to another pool

**For:** panel admins.
{ .hs-for }

A site's home folder lives on a [storage pool](Command-line.md#storage-pools). **Move to another pool** moves it to another pool, for example when a site has grown too large for its volume. The site keeps its name, its domains and its settings. Its databases stay in MariaDB's own directory and do not move.

It is in the **Actions** menu of the site header (**Move to another pool…**), which opens the card on the site's Overview. Only admins see it, because a move takes space on another volume and stops the site for a short time.

![The Move to another storage pool card with the target pool and the confirmation](images/site-move.png)

## How it works

1. Choose **Actions → Move to another pool…**, pick the target pool and type the site's name to confirm. Then click **Move to <pool>**.
2. **Copy:** the files are copied to the new pool while the site keeps running. Hard links, file modes, owners, ACLs and extended attributes are kept.
3. **Final pass:** the site is stopped and shows its maintenance page. PHP, the app, cron jobs, SSH and SFTP logins and the file manager stop. A second pass copies only what changed since the first one, so this usually takes seconds to minutes.
4. **Switch:** the new copy becomes the site's home, and its disk limit moves with it.
5. **Start:** the site starts again on the new pool, with its maintenance page off.

![A running move in its final pass](images/site-move-status.png)

The site's Overview shows the steps and how far the move is. One site moves at a time. While a move runs, deploys, virus scans, WordPress actions, copies of the site, permission resets and the file manager are refused until it is done. A move does not start while a copy, deploy or scan of the site runs.

**Cancel move** stops the move before the switch; the site stays on its old pool and the new copy is deleted. After the switch a move can no longer be canceled.

If a step fails before the switch, the site stays on its old pool. If it fails after the switch, Hostashi moves the site back to its old pool. In both cases the site starts again, and the panel sends a *Disk space* [email notification](Email-notifications.md).

## Disk limits

A pool with `enforced` quota keeps the site's disk limit. A pool without quota cannot enforce it: the move then asks once more, and with **Move anyway** the site moves without its limit. The limit applies again when the site moves back to a pool that enforces it. See [Limits](Limits.md).

## The old files

After the move, the old home stays on the old pool for 7 days, below `.hostashi-moved/<site>-<time of the move>` in the pool's folder, in case something is missing. Hostashi then deletes it.

**Server → Storage pools** lists these old files under **Old files after moves**, with the date they are deleted. **Delete…** deletes them earlier once the site works on its new pool; type the site's name to confirm.

![The old files after moves on the Storage pools page](images/pools-moved.png)

## Command line and API

```bash
hostashi site move -wait shop vol2
```

`-wait` follows the move until it ends, `-allow-no-quota` confirms a pool without quota. See [Command line](Command-line.md). The API has `POST /api/v1/sites/{name}/move`, `GET /api/v1/sites/{name}/move` and `POST /api/v1/sites/{name}/move/cancel`, and `GET /api/v1/pools/moved` and `DELETE /api/v1/pools/{name}/moved/{entry}` for the old files. An API token needs the `system:write` scope to move a site.
