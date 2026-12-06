---
tags:
  - Migration
  - Server admin
---

# Moving to a new server

**For:** panel admins.
{ .hs-for }

Hostashi can move a whole instance to a new server: sites, accounts and their passkeys, settings, certificates, cron jobs, SSH keys, files, databases with their users and passwords, the audit log and the backup configuration. Metrics and job history stay on the old server. Both servers need the same Hostashi version, and the new server must be freshly installed, without sites.

Open **Administration → Migration** and the tab **Hostashi server** on both servers. The new server reads the old one over SSH with a locked key; nothing runs on the old server but its own panel.

## Before you start

- Install Hostashi on the new server, with the **same panel domain** as the old one: passkeys only work under the domain they were made for. Move the panel domain's DNS together with the sites.
- Create the storage pools the old server uses and install its PHP versions. The panel checks this before it takes anything over.
- The old server must allow root to log in with a key over SSH (`PermitRootLogin prohibit-password` or `yes`). The installer sets the rest up.

## 1. Connect the servers

1. **New server:** at **This server is**, pick **The new server**. Under **This is the new server**, enter the old server's address and SSH port and choose **Make migration code**. Copy the code.
2. **Old server:** at **This server is**, pick **The old server**. Under **This is the old server**, paste the code, enter the new server's IP address and how many days the key may work (7 by default, at most 30), and choose **Allow and freeze**.
3. **Old server:** copy the **Host key of this server**. **New server:** paste it under **Host key of the old server** and choose **Trust host key**.

The key works only from the new server's address, can only read files over SFTP and reach the old server's database, and expires on its own.

!!! warning "The old panel freezes"
    From **Allow and freeze** on, nobody can change anything in the old panel until the migration is cancelled or finished: no new sites, databases, cron jobs or users, no domain or password changes and no Git deploys, also not by webhook. The sites keep running as before, and their maintenance pages can still be switched. The new server takes the panel state as it was at the freeze, so nothing changed later can be lost.

## 2. Take the panel state over

1. **New server:** under **Fetch the old panel**, choose **Fetch panel state**. The panel copies the old server's panel database and seals its secrets again with this server's key; nothing changes here yet.
2. If the new server does not fit (another version, a missing storage pool or PHP version), the panel says what is missing. Fix it and fetch again.
3. Type **replace this panel** and choose **Apply panel state**. The old server's accounts replace this panel's: every session ends, also yours. Sign in again with your account from the old server.

The new server then builds the sites and copies their homes and databases in the background, several sites at a time. Database users keep their passwords. Until the close, the new server requests no certificates, keeps every cron job paused and sends no emails: the old server is still the live one.

## 3. Final sync and DNS

For each site, or all at once:

1. **Old server:** switch on the site's maintenance page (**Maintenance pages**), so visitors change nothing that the final sync would miss.
2. **New server:** under **Final sync**, pick the sites and choose **Sync** (or **Sync all**). Only what changed since the first copy is copied again; the databases are dumped and loaded again.
3. Point the site's domains to the new server. The new server has the site's certificate already, so HTTPS works at once. Its maintenance page is off.

## 4. Close and finish

1. Check that every domain, and the panel domain, point to the new server.
2. **New server:** under **Close the migration**, type the old server's address and choose **Close migration**. The new server takes over: certificates, cron jobs, emails and backups start, with the old server's backup target and repository password.
3. **Old server:** choose **Finish…**, type **finish migration** and confirm. Its backups and cron jobs stop for good, the new server's key and the database user for the copy are removed, and the panel stays frozen. You can then shut the old server down.

Finish the old server soon after the close: until then both servers back up into the same repository.

## Cancel

Until the close, **Cancel migration** on the old server removes the new server's access and unfreezes the old panel. Switch the maintenance pages off again and point the DNS back if you changed it. The new server keeps what it copied; reinstall it before you start again.

## Limits

- Files keep their contents and times; their permissions are set again as Hostashi sets them for every site.
- Absolute symlinks inside a home break when the storage pool has another path on the new server.
- Sites with a database on another database server keep using that server; only databases on the old server's own MariaDB are copied.
