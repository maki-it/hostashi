# Security Policy

Hostashi is a hosting control panel. A vulnerability in it can mean full server compromise, so we take reports seriously.

This policy covers the released code and the design documents in `docs/`, for example flaws in the threat model in [`docs/05-security.md`](https://github.com/maki-it/hostashi/blob/main/docs/05-security.md).

## Reporting a vulnerability

**Please do not open a public issue for security problems.**

Report privately by one of these routes:

1. **GitHub (preferred):** [open a private vulnerability report](https://github.com/maki-it/hostashi/security/advisories/new). You need a GitHub account; only you and the maintainer see the report. GitHub explains the form in [Privately reporting a security vulnerability](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability).
2. **Email:** <kontakt@maki-it.de>, if you have no GitHub account or prefer mail.

Please include affected version or commit, steps to reproduce, impact, and any proof of concept. If you want to encrypt your report, ask for a PGP key in a first, content-free mail.

Bugs that are not security problems go to the public [issue tracker](https://github.com/maki-it/hostashi/issues/new/choose). Published advisories are listed under [Security advisories](https://github.com/maki-it/hostashi/security/advisories).

## What to expect

These are targets, not guarantees, until a team exists:

- Acknowledgement within 5 working days.
- A first assessment within 14 days.
- Coordinated disclosure: we agree on a date with you, usually within 90 days of the report.
- Credit in the advisory, unless you prefer to stay anonymous.

## Scope

In scope: the web service, the privileged agent and its RPC interface, the installer, generated configuration, and release artifacts, including the install script and the apt repository on [get.hostashi.com](https://get.hostashi.com/). Problems with the website [hostashi.com](https://hostashi.com/) can be reported the same way.

Out of scope: vulnerabilities in third-party software we only configure (Nginx, PHP, MariaDB, ...). Please report those upstream.

## Supported versions

Only the newest release is supported. Fixes, security fixes included, come as a new release through the signed apt repository (`apt upgrade`, or automatically with `--auto-update`); older releases get no backports. Upgrade to the newest release before you report a problem.

| Version | Supported |
|---------|-----------|
| newest release ([latest](https://github.com/maki-it/hostashi/releases/latest)) | yes |
| any older release | no |

Hostashi supports Debian 13 and Ubuntu 26.04 for as long as their vendors support them.
