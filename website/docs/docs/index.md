---
tags:
  - Getting started
---

# Hostashi documentation

Hostashi is an open-source control panel for a single Linux server. It runs PHP, Node.js, Python, static, reverse proxy and redirect sites with nginx and Let's Encrypt certificates, installs and updates WordPress, manages MariaDB databases (also on external MariaDB, MySQL or PostgreSQL servers), takes backups with restic to SFTP or S3-compatible storage, and can move sites over from CloudPanel. It is a product of [Maki IT](https://maki-it.de/).

## Who this is for

| You are … | You need | Start with |
|-----------|----------|------------|
| **Server admin** | root on the server | [Install](Install.md) |
| **Panel admin** | the role `admin` in the panel | [First steps](First-steps.md) |
| **Manager**, **agency** or **user** | an invitation to the panel | [Sites](Sites.md) and [Users and roles](Users-and-roles.md) |

## What Hostashi does not do

Hostashi manages one server. It is not a mail server, not a DNS server, has no billing and no reseller accounts.

## Help

- Locked out of the panel? See [Recovery](Recovery.md).
- Something looks wrong on the server? Open **Server → Health** or run `sudo hostashi doctor`; see [First steps](First-steps.md#3-look-at-the-servers-health).
- Found a bug? Open an issue in the [repository](https://github.com/maki-it/hostashi/issues).
- Security problem? Follow [SECURITY.md](https://github.com/maki-it/hostashi/blob/main/SECURITY.md) and do not open a public issue.
