---
tags:
  - Getting started
---

# Hostashi documentation

Hostashi is an open-source control panel for a single Linux server: PHP, Node.js, Python and static sites with HTTPS, databases and backups. Pick what you want to do, or press `/` to search.

## Get started

<div class="hs-tasks" markdown>

- [Install Hostashi](Install.md)

    On a fresh server with Debian 13 or Ubuntu 26.04.

- [First steps](First-steps.md)

    Admin account, second factor, backups and the first site.

- [Move from CloudPanel](CloudPanel-import.md)

    Take over sites, databases and cron jobs.

</div>

## Common tasks

<div class="hs-tasks" markdown>

- [Create a site](Sites.md#create-a-site)

    PHP, Node.js, Python, static, reverse proxy or redirect.

- [Set up WordPress](WordPress.md)

    Install it, keep it up to date, move its address.

- [Domains and HTTPS](Domains-and-HTTPS.md)

    DNS records, Let's Encrypt and your own certificates.

- [Set up backups](Backups.md)

    Encrypted, to an SFTP server or S3 storage.

- [Restore a backup](Restore-a-backup.md)

    As a copy or over the live site, with a way back.

- [Deploy from Git](Git-deploy.md)

    On every push, with rollback.

- [Upload files](SSH-and-SFTP.md)

    With SFTP and an SSH key, or in the [file manager](File-manager.md).

- [Work with databases](Databases.md)

    Create, import, export and browse.

- [Invite people](Users-and-roles.md#invite-someone)

    Customers, colleagues and agencies, each with a role.

</div>

## When something does not work

<div class="hs-tasks" markdown>

- [Troubleshooting](Troubleshooting.md)

    Error pages, slow sites, certificates and failed backups.

- [Locked out of the panel](Recovery.md)

    Password forgotten or second factor lost.

- [Report a bug](https://github.com/maki-it/hostashi/issues)

    In the repository on GitHub. For security problems, follow the [security policy](Security.md) instead.

</div>

## Who this is for

| You are … | You need | Start with |
|-----------|----------|------------|
| **Server admin** | root on the server | [Install](Install.md) |
| **Panel admin** | the role `admin` in the panel | [First steps](First-steps.md) |
| **Manager**, **agency** or **user** | an invitation to the panel | [Sites](Sites.md) and [Users and roles](Users-and-roles.md) |

## What Hostashi does not do

Hostashi manages one server. It is not a mail server, not a DNS server, has no billing and no reseller accounts.

Hostashi is a product of [Maki IT](https://maki-it.de/).
