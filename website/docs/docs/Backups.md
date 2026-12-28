---
tags:
  - Backups
  - Databases
---

# Backups

**For:** panel admins.
{ .hs-for }

Hostashi backs up every site's files and every database once a day with restic, encrypted, to an SFTP server or to S3-compatible object storage. How to get data back is described under [Restore a backup](Restore-a-backup.md).

## Set up the target

Any SSH server that offers SFTP and accepts key login works: a Hetzner Storage Box, a NAS, or another Linux server. The account only needs write access to the backup directory; it does not need a shell. For object storage, see [S3 object storage](#s3-object-storage). A server has one target at a time, either SFTP or S3.

1. Create an account on the SFTP server for the backups. On a Hetzner Storage Box, turn on SSH access in its settings (a sub-account limited to one directory works well).
2. Open **Server → Backups**; until the first setup the page shows only the status and the setup. Once backups are set up, it has two tabs: **Status and backups**, and **Configuration** with the target, the schedule and the host key. Under **Target and schedule**, keep **SFTP server** and enter the user, the host (DNS name or IP address), the port and a directory. The port is usually 22; a Storage Box uses 23. The directory is relative to the login directory, or absolute when it starts with `/`. It is created on the first run.
3. The panel shows a **public key**. Add it to `~/.ssh/authorized_keys` of that account (on a Storage Box also possible in Hetzner's console).
4. Under **Host key**, fetch the server's SSH host key and compare the fingerprint with the server's own, for example `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on that server, or the fingerprints your provider publishes. Backups start only after you confirm it.
   ![The target form for an SFTP server](images/backups-target.png)
5. Under **Run backups**, choose how often: once a day, or every 1, 2, 3, 4, 6, 8 or 12 hours. Once a day starts at a random time in the window between the two hours. Shorter intervals start at a fixed random minute after each of those hours, counted from midnight. All times are server time. A backup that is still running when the next one is due skips that one, so two backups never overlap.
6. Choose how many hourly, daily, weekly, monthly and yearly snapshots to keep. For each hour, day, week, month and year, the newest snapshot is kept, up to these counts. Hourly only matters when backups run more than once a day; hourly and yearly are 0 by default.
   ![Hourly backups that keep 48 hourly and 3 yearly snapshots](images/backups-hourly.png)

**Back up now** runs a backup right away; it runs in the background.

**Test connection** checks the target without a backup: it opens the repository with the server's password and says whether it is ready, still empty (the first backup creates it), or what failed, for example a refused login or a host that does not answer. For SFTP it works once the host key is confirmed.

## Keep the keys outside the server

The backups are encrypted with a repository password. Restoring on a new server also needs the panel key. Print both once and store them in a password manager:

```sh
sudo hostashi backup key show
```

Without them, the backups are useless if the server is lost. They are never shown in the panel or the API.

![The Backups page with status and backups](images/backups.png)

## What is saved

Every backup holds the files of a site and its databases.

For a site with [Git deploy](Git-deploy.md) the backup saves the live release, the release `0-initial`, the shared files and the databases. Older releases and the Git cache are left out: a deploy brings them back. See [Backups](Git-deploy.md#backups) on the Git deploy page.

PHP's sessions (the folder `.sessions` in a site's home) are not saved: they are only valid for minutes, hold visitors' logins, and a restore could make old logins valid again.

A run saves one site after the other. From 51 sites on it saves two at the same time, from 200 sites on four, so a run on a server with many small sites stays short. Nothing needs to be set for this.

## Back up one site now

Under **Backups**, choose a site and select **Back up now** next to it. Hostashi saves the files and databases of that site only, in addition to the scheduled backups; the new backup appears in the list when it is done. It never runs at the same time as a scheduled backup, and only one site is backed up this way at a time on the server. Sites with disabled backups do not offer it.

Users, agencies and managers can back up their own sites this way, at most once every 30 minutes per site; admins have no such wait. If the backup fails, they only see that it failed: the reason can name the backup target, so it is on the admin's backups page. Admins get the usual **Backup failed** mail for it.

![Back up now for one site](images/backups-site-run-user.png)

On the site's page, **Actions → Create backup** does the same without leaving the site: it starts at once and shows on the overview when it is done. The entry is missing while backups are not set up or are disabled for the site.

![Create backup in the Actions menu of a site](images/site-backup-now.png)

On the command line: `hostashi backup site-run ID` is what the systemd unit `hostashi-backup-site@ID.service` runs; start a site backup through the panel or the API (`POST /api/v1/sites/{name}/backups/run`).

## Restore a backup

See [Restore a backup](Restore-a-backup.md): as a copy next to the live site or in its place, with a way back. Backups of deleted sites are there too.

## S3 object storage

Any service with an S3 API over HTTPS works, for example Amazon S3, Hetzner Object Storage, Backblaze B2, Wasabi, Cloudflare R2, or a self-hosted MinIO or Garage.

1. Create a bucket at the provider, and an access key that may read, write, list and delete objects in it.
2. Open **Server → Backups**, under **Where backups go** choose **S3-compatible object storage**, and pick the provider. It fills in the endpoint, the region and the bucket addressing where it can; check the endpoint against the bucket's location.
3. Enter the bucket, optionally a directory in the bucket (several servers can share a bucket, each in its own directory), the access key ID and the secret access key.
4. Choose **Test connection**. It tests the target before you save it. **Connected. The target is empty** is the expected result for a new bucket.
5. Save. There is no host key and no public key for S3.

![An S3 target at Hetzner Object Storage after a successful connection test](images/backups-s3.png)

The secret access key is stored on the server, readable by root only, next to the repository password. It is never shown again, not in the panel, the API or `hostashi backup key show`. To keep it when you change other settings, leave the field empty. The audit log records that it changed, never its value.

Connections always use HTTPS and verify the certificate. For a self-hosted server with a certificate from your own certificate authority, tick **The server uses a certificate from its own CA** and paste the CA certificate (PEM). Most self-hosted servers also need **Bucket addressing: Path style**.

### Provider notes

| Provider | Endpoint | Notes |
|----------|----------|-------|
| Amazon S3 | `s3.<region>.amazonaws.com` | Region as in the endpoint. |
| Hetzner Object Storage | `fsn1`, `nbg1` or `hel1.your-objectstorage.com` | By the bucket's location; region `fsn1`, `nbg1` or `hel1`. Access keys apply to all buckets of the Hetzner project. |
| Backblaze B2 | `s3.<region>.backblazeb2.com` | Shown on the bucket's page. Use an application key limited to the bucket. |
| Wasabi | `s3.<region>.wasabisys.com` | Wasabi bills every object for at least 90 days. |
| Cloudflare R2 | `<account-id>.r2.cloudflarestorage.com` | Region `auto`. Use an API token with object read and write for the bucket. |
| MinIO, Garage | your server, for example `s3.example.com:9000` | Path-style addressing; your own CA if needed. Garage's default region is `garage`. |

On Amazon S3, a policy for the key's user that is enough for backups, with `BUCKET` replaced:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketLocation"], "Resource": "arn:aws:s3:::BUCKET" },
    { "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"], "Resource": "arn:aws:s3:::BUCKET/*" }
  ]
}
```

### Costs and protection

- The weekly cleanup (prune) deletes and rewrites objects. Providers with a minimum storage duration bill deleted data until that time has passed.
- Hourly backups cause more requests than daily ones; at usual request prices that is a few cents a month.
- Hostashi always writes the standard storage class. Cold classes such as Glacier would break the monthly data check and restores.
- The key can delete objects, because cleanup needs to. Someone with root on the server can therefore delete the backups, as with SFTP. Bucket versioning or object lock at the provider keeps deleted objects for a while; add a lifecycle rule that removes old versions, or they keep costing.

## Change the target

Choosing another kind, host, bucket or directory points the backups at a new, empty repository. The snapshots at the old target stay there untouched, but are no longer listed, also those of deleted sites. To save the change, type the new bucket or host as shown; the panel copies it on request. The repository password stays the same, so the old repository can still be opened with `restic` and the password from `hostashi backup key show`.

![Moving from an SFTP server to S3, with the bucket to type](images/backups-s3-move.png)

## Data check

Once a month Hostashi reads part of the stored data back and checks it, a different part each month. **Data check parts** on the **Configuration** tab sets how much: each month 1 of that many parts is read; `0` turns it off. **Status** shows the last backup and the last data check.

## Disable backups of a site

Some sites need no backup, for example a test site or a site whose data is saved elsewhere. Administrators can turn its backups off:

1. Open **Backups** and choose the site under **Backups**.
2. Below its backups, choose **Disable backups…** and confirm.

![Confirming that backups of a site are disabled](images/backups-exclude.png)

From the next run on, Hostashi saves neither the site's files nor its databases. The snapshots that exist stay and can be restored as before; the retention policy keeps the newest ones. The site shows **Disabled** as its backup state on its page, in the site list and in the backup status, and it never counts as a failed or missing backup, also not in **Health** or the Checkmk check. **Enable backups** below the backups takes the site back from the next run on.

![A site with disabled backups on the Backups page](images/backups-excluded.png)

Deleting an excluded site drops the exclusion, so a new site with the same name is backed up. On the command line: `hostashi backup exclude SITE` and `hostashi backup include SITE`.
