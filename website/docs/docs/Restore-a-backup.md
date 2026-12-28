---
tags:
  - Backups
  - Databases
---

# Restore a backup

**For:** everyone who can change the site. Backups of deleted sites are for panel admins.
{ .hs-for }

You can restore a backup **as a copy**, which changes nothing in the live site, or **replace the live site**. Hostashi then backs up the current state first, so you can undo it. How backups are made is described under [Backups](Backups.md).

## Choose a backup

Under **Backups**, choose the site. Each row is one backup: the site's files and its databases from the same run. **Size** shows how large they were when the backup ran; backups share unchanged data, so they take far less space in the repository together.

On the site's page, **Actions → Restore backup…** opens the same list for that site. The entry is there once the site has a backup.

![Restore backup in the Actions menu of a site](images/site-restore-menu.png)

Choose **Restore** in a row. Under **What to restore**, tick the parts you need: the files, each database, or all of them; each part shows its size. Then choose **As a copy** or **Replace the live site**.

## As a copy

1. Hostashi writes the files into a new folder `restore-<time>` in the site's home and the database dumps (`<database>.sql`, or `.dump` for PostgreSQL) into `restore-<time>-db` next to it. Without the files, the dumps go into `restore-<time>`. Nothing in the live site changes.
2. For each dump, the panel offers **Import into a new database**: the dump goes into a new database, and the old one stays as it is. Check the new database, then point the site's configuration to it. You can also import a dump into an existing database yourself, see [Databases](Databases.md).
3. Copy the files you need into place, with [SFTP](SSH-and-SFTP.md) or the [file manager](File-manager.md), and delete the folders afterwards. They count against the site's disk limit.

## Replace the live site

To go back to a backup completely, choose **Restore**, tick the parts, choose **Replace the live site**, and type the site's name. The dialog lists what gets replaced.

![Restoring the files and the database of one backup over the live site](images/backups-restore-in-place-user.png)

1. Hostashi first backs up the current state of every part it replaces: the site's files and each database you ticked. These **Safety backups** form one backup in the list. If one of them fails, nothing is replaced.
2. For files, the home of the site then holds exactly the files of the backup. Files created since then are gone. `.ssh` and the PHP sessions stay as they are, and for [Git deploy](Git-deploy.md) the Git cache and the deploy results stay too. If a move fails, the old files come back.
3. For each database, the database is emptied and the dump is loaded into it. Changes since the backup are gone.

While it runs, the panel shows each step and whether it is done.

![The steps of a restore: back up the current state, unpack the dump, replace the files, load the database](images/backups-restore-steps-user.png)

A database on an [external server](Databases.md#external-database-servers) can only be restored as a copy; it cannot be ticked for **Replace the live site**. A replaced site's files may need **Reset file permissions** on the site's **Files** tab, for example after a restore of an old backup.

### Undo a restore

When it is done, **Undo restore** restores the safety backups the same way, after you type the site's name again. That brings back every part as it was just before.

![The live site is replaced; Undo restore and the safety backup in the list](images/backups-restore-in-place-done-user.png)

If a part fails after others were replaced, the others stay replaced. The notice names the part that failed and also offers **Undo restore**.

Users, agencies and managers can replace their own sites as well. Each restore, with the parts it restored, and each database replaced is in the [audit log](Audit-log.md).

On the command line, `hostashi backup restore SITE SNAPSHOT` restores one part as a copy. To restore several parts together, use the panel or the API: `include` on `POST /api/v1/sites/{name}/backups/{snapshot}/restore` lists the other snapshots of the same backup.

## Backups of deleted sites

Deleting a site does not delete its snapshots, unless an administrator ticks **Also delete the site's backups** when deleting it ([Delete a site](Sites.md#delete-a-site)). Administrators find them under **Backups** in the site list, in the group **Deleted sites**.

![Backups of a deleted site with the choice of the site to restore into](images/backups-deleted.png)

1. Choose the deleted site.
2. Under **Restore into**, choose an existing site, for example a new site you created for it.
3. Restore a backup, with the parts you tick. Files go into a new folder `restore-<time>` in the home of that site and the dumps next to it; each dump can then be imported into a new database of that site, as described under [As a copy](#as-a-copy). A deleted site's backups are only restored as a copy.

If you create a new site with the name of a deleted one, the new site only shows the snapshots taken since it was created. The older ones are listed as **(earlier site)** under **Deleted sites** and can be restored into the site of the same name.

### Delete the backups of a deleted site

The snapshots of a deleted site stay until you delete them. Below the backups of a deleted site, type its name and choose **Delete backups of …**. The next backup run removes them; **Back up now** removes them at once. Until that run, **Keep backups** takes it back. The space is freed by the next weekly cleanup of the repository. For an earlier site, only the snapshots from before the current site was created are deleted.

![Deleting the backups of a deleted site, with the name to type](images/backups-deleted-remove.png)

To remove them automatically, set **Deleted sites (days)** under **Keep snapshots**. A backup run then removes the snapshots of a deleted site once its newest snapshot is older than that many days. 0, the default, keeps them until you delete them. Earlier sites of a reused name are never removed automatically. The status shows what the last run removed.

On the command line: `hostashi backup deleted` lists deleted sites with snapshots, `hostashi backup deleted SITE` their snapshots, and `hostashi backup restore-deleted SITE SNAPSHOT TARGET` restores one into the site `TARGET`. `hostashi backup delete-deleted SITE` marks the backups of a deleted site for removal by the next run, and `hostashi backup keep-deleted SITE` takes that back.
