---
tags:
  - TYPO3
  - PHP
---

# TYPO3

**For:** everyone who can change the site.
{ .hs-for }

When a PHP site runs TYPO3, Hostashi shows it on the site's **App › TYPO3** tab: the installed version, waiting updates and the end of free support. From there you also flush the caches, run TYPO3's scheduler from a cron job and lock the backend. The tab appears by itself once Hostashi finds TYPO3 in the site's web root or in the folder above it, with Composer or as a classic installation.

![The TYPO3 tab](images/site-typo3.png)

Hardening rules for TYPO3 come from the site's [application profile](Application-profiles.md).

## Version and updates

The card shows the installed version, the newest release of the same major version, and how long that version gets free updates. **Security update** means that the installed release has a known security problem that a newer one fixes.

Hostashi only shows updates, it does not install them. Install them

- with Composer, over [SSH](SSH-and-SFTP.md) or with a [Git deploy](Git-deploy.md), or
- in a classic installation in TYPO3 itself, under **Admin Tools › Upgrade**.

Make a [backup](Backups.md) first, or try the update on a [copy of the site](Staging-and-copies.md).

When the free updates of a version have ended, only the paid ELTS releases fix new security holes. The panel then shows a warning. It does not know whether you have bought ELTS.

![A TYPO3 version without free updates](images/site-typo3-old.png)

The version of TYPO3 9 and older is not shown.

### Where the release data comes from

If at least one site runs TYPO3, the panel asks `get.typo3.org` about once a day for the releases and support dates of the major versions in use. That service sees your server's IP address and which major versions you use. No site name, domain or exact version is sent. When it does not answer, the tab shows the last answer and when it was fetched.

## Flush the caches

**Flush caches** runs TYPO3's own `cache:flush` and then empties the site's [page cache](Page-cache.md), if it is on. The next visits are slower until the caches are filled again.

To flush several sites at once, select them in the list of sites and choose **Flush TYPO3 caches**, see [Bulk actions](Bulk-actions.md). Sites without TYPO3 are skipped.

## Run the scheduler

TYPO3's scheduler runs tasks such as indexing or cleaning up, but something has to start it regularly. Switch on **Run the scheduler every 5 minutes** and the panel adds a [cron job](Cron-jobs.md) for it. The job uses the site's PHP version and follows when you change it. You can pause it under **App › Cron**; delete it by switching it off here.

The switch is not available

- while TYPO3's `scheduler` extension is not installed, or
- while one of your own cron jobs already runs `scheduler:run`. Delete or pause that job first, so tasks do not run twice.

## Lock the backend

**Lock the backend** keeps everyone out of the TYPO3 backend, administrators included, for example during an upgrade or an import. The website stays online. Switch it off to open the backend again. A lock that was set on the command line shows up here too.

## When something fails

Flushing and locking run TYPO3's command line tool as the site's own user, for at most 5 minutes, and one at a time per site. If TYPO3 reports an error, the tab shows it with TYPO3's output under **Show log**. The usual cause is an error in TYPO3 itself, such as a database it cannot reach or a broken extension. The version card works anyway, because it only reads files.
