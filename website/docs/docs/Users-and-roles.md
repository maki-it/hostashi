---
tags:
  - Users
  - Security
  - Panel admin
---

# Users and roles

**For:** panel admins.
{ .hs-for }

## Roles

| Role | Sees | May |
|------|------|-----|
| `admin` | everything | everything, including users, server settings and other admins |
| `manager` | all sites | everything about sites, including creating and deleting them; no server settings and no users |
| `agency` | only the sites given to it | a manager's work on those sites, and creating new sites up to a maximum, see below |
| `user` | only the sites given to them | the day-to-day work on those sites, see below |

Server settings are only for admins: users, firewall, backups, PHP and Node.js versions, email, system settings, the CloudPanel import and the health checks.

![The Users page](images/users.png)

### What a user may do on their sites

| Allowed | Not allowed |
|---------|-------------|
| files, SSH and SFTP keys, cron jobs | domains and certificates |
| PHP version and settings | changing limits (they can see them) |
| maintenance mode, HSTS | letting PHP start programs |
| databases of the site, including import and export | own nginx directives |
| restoring a backup of the site | disabling or deleting the site |

A manager may do the "not allowed" column as well, except own nginx directives, which stay with admins.

Users and agencies find the backups of their sites under **Hosting → Backups**: the snapshots, restoring one as a copy or over the live site, **Back up now** for one site (at most every 30 minutes, also under **Actions → Create backup** on the site's page), and whether the site is backed up. The backup state also shows in the site list and on the site's page. The backup target and schedule stay with admins. See [Back up one site now](Backups.md#back-up-one-site-now).

### What an agency may do

The role `agency` is for someone who builds and looks after sites for their own customers, such as a web designer who hosts them on your server. On the sites given to it, an agency may do what a user may, and also:

- add and remove domains, set up `www` and request certificates (HTTP-01),
- change the web type, set up Git deploys, manage the malware scanner and set cache sizes,
- disable, clone or delete the site, and remove its SFTP/SSH account,
- turn backups of the site off and on again,
- read and write the site's agency note, but not its internal note ([Notes](Sites.md#notes)).

It may not change limits, let PHP start programs, choose the PHP mode, proxy to private addresses, use DNS-01, add own nginx directives or move a site to another storage pool. It sees no server settings and no users. It parks the domains of its sites and sees only its own parked domains ([Parked domains](Parked-domains.md)).

An agency may also create sites itself, up to the **Maximum number of sites** you set on the account's page under **Own sites** (0 to 1000; 0, the default, means none). A new site goes to the default storage pool with the default limits and is given to the agency right away. Every site given to the agency counts, including the ones you gave it. When it has reached the maximum, **New site** and cloning are refused until you raise the number or take a site away.

A site that is not given to a user is invisible to them: it is not listed, and its address answers as if it did not exist.

### What the overview shows

Managers, agencies and users see an overview of their own sites on the first page, and nothing of the server:

![The overview of an agency](images/overview-agency.png)

- **Needs attention** lists their sites' problems: a failed certificate, an own certificate that expires soon, files flagged by the virus scan, failing cron jobs, a failed backup, and a disk that is 90 % or more of its limit.
- **Backups** counts how the sites did in the last backup run: OK, failed and excluded. The reason a backup failed is only on the admin's backups page, because it can name the backup target.
- **Traffic** sums up the requests and the data sent in the last 24 hours, and the disk the sites use.
- **Your sites** lists up to eight sites, problems first and then the busiest: state, disk and its limit, requests, last backup and, for sites with Git deploy, the last deploy.

Admins see the server instead: health, backups, storage pools, server load and all sites by their usage.

## Invite someone

1. Open **Administration → Users** and choose **Invite someone**.
2. Enter a user name (3 to 32 characters: lowercase letters, digits, dot, dash and underscore) and the role.
3. Optionally an email address: the link is sent there if [email is set up](Email-notifications.md), and the address becomes the account's once the link is used.
4. Copy the **invitation link** and send it. It works once, within 24 hours. The new person sets their own password and, for admins, managers and agencies, a second factor.

For the roles `user` and `agency`, pick the sites the account gets under **Sites** in the same form. You can change them later on the account's page.

For an agency the same list also holds the parked domains without an agency, marked **Parked**, both while inviting it and later on the account's page. The ones you pick belong to the agency from then on; one you take off the list goes back to the server. What an agency does with its parked domains is under [Parked domains](Parked-domains.md).

![Picking the parked domains of a new agency](images/user-invite-agency.png)

### When the link was not used

The **Users** list shows each account's email address, marked when it is not confirmed yet, and when it last logged in. An account whose invitation is still open is **Invited**; its link may have run out.

Choose **Invite again** next to it, or open the account. With an email address, **Send new invitation** mails a new link there; leave the address empty and **Make new invitation link** only shows the link. The old link stops working. An account that has already set its password cannot be invited again: use **Reset password and second factor** instead, see [below](#when-someone-is-locked-out).

## Second factor

Admins, managers and agencies always need a second factor (authenticator app or passkey). For users it is optional; you can require it per account under **Sign-in**.

To require it of **every** account, turn on **Require a second factor for every account** in the **Second factor** box at the bottom of the **Users** page. The panel first lists the accounts that have none yet. Those accounts can still log in, but only to set one up, and their API tokens stop working until they have. Turning the option off makes it optional for users again; a per-account setting applies again from then on.

## Your own password, authenticator app and passkeys

Under **Your account → Sign-in and security** every account manages its own login:

- **Password:** enter the current one and the new one twice. Your other sessions are logged out; the browser you are in stays logged in.
- **Authenticator app (TOTP):** set it up, or turn it off with your password and a current code or recovery code. Admins, managers and agencies must keep a second factor, so they can turn it off only while they have a passkey.
- **Move to a new device:** for a new phone or another app, choose **Move to a new device**. Enter your password and a current code from the old app, or a recovery code if the old phone is gone. Scan the new QR code and enter the first code of the new app. Until then the old app keeps working. After that, the old app and the old recovery codes stop working, and you get new recovery codes.
- **Passkeys:** add one with a name (for example the device), or remove one. A passkey counts as a second factor.

If an email address is set, Hostashi sends a note for each of these changes.

## When someone is locked out

On the account's page, **Reset password and second factor** removes both, ends the account's sessions and makes a new invitation link. If you are the last admin and locked out yourself, see [Recovery](Recovery.md).

## Disable or delete an account

**Disable** ends the account's sessions and stops its API tokens until you enable it again. **Delete** removes the account and its API tokens for good. The last enabled admin cannot be disabled or deleted, and nobody can change their own role.

Every change to accounts is in the [audit log](Audit-log.md).

Several accounts can be invited again, disabled, enabled or deleted at once from the list: see [Bulk actions](Bulk-actions.md).
