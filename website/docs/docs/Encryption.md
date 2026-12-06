---
description: "Which encryption Hostashi uses for HTTPS, SSH, backups and stored secrets, and how much of it already resists quantum computers."
tags:
  - Security
  - Server admin
---

# Encryption and post-quantum

**For:** server admins.
{ .hs-for }

Hostashi does not ship its own cryptography. It uses what Debian 13 or Ubuntu 26.04 bring (OpenSSL, OpenSSH) and the Go standard library, and it does **not** pin key exchange algorithms or TLS groups anywhere. So when the distribution or Go turns on a newer algorithm, Hostashi gets it with the next package update.

This page says what that means for "harvest now, decrypt later": someone records encrypted traffic today and decrypts it once a large quantum computer exists. A key exchange that mixes a classical algorithm with ML-KEM (a "hybrid") protects against that. Signatures (certificates, host keys, package signing) only matter once such a computer exists, so they can be replaced later.

Each line says how we know it:

- **Checked:** read in the Hostashi code or in the package versions of the distribution, or measured against a live Hostashi server on Debian 13 (December 2026).
- **Assumption:** follows from upstream defaults, not measured.

## Summary

| Connection or data | Protected against quantum computers? | How we know |
|---|---|---|
| HTTPS to sites and to the panel (nginx) | Yes, hybrid X25519MLKEM768 when the browser supports it | Checked (measured) |
| SSH and SFTP into the server | Yes, hybrid mlkem768x25519-sha256 when the client supports it | Checked (measured) |
| Backups to SFTP (restic) | Yes, hybrid key exchange (OpenSSH client) | Checked (version) |
| Backups to S3, outgoing mail, external databases | Yes, if the other side supports X25519MLKEM768 | Checked (Go default, no pinning) |
| Git deploy, instance migration, CloudPanel import (SSH) | Yes, if the other server supports mlkem768x25519-sha256 | Checked (Go default, no pinning) |
| Backup contents, stored panel secrets | Yes (AES-256) | Checked |
| Certificates, SSH host keys, release signatures | No, classical signatures | Checked |

## HTTPS

Sites and the panel are served by nginx from the distribution, which uses the distribution's OpenSSL. Hostashi sets `ssl_protocols` and `ssl_ciphers` (the latter only affects TLS 1.2) but no `ssl_ecdh_curve` and no `ssl_conf_command Groups`, so OpenSSL's default groups apply.

- **Checked:** Debian 13 ships OpenSSL 3.5 (3.5.9 in December 2026), Ubuntu 26.04 ships OpenSSL 3.5.5. OpenSSL 3.5 offers X25519MLKEM768 first by default.
- **Checked:** a live Hostashi server on Debian 13 negotiated TLS 1.3 with X25519MLKEM768 for the panel (December 2026).
- **Assumption:** HTTP/3 (QUIC) uses the same groups, as nginx hands the same OpenSSL settings to QUIC.
- Browsers that do not support ML-KEM yet fall back to X25519, which is classical. Current Chrome, Edge, Firefox and Safari support it.
- OpenSSL 3.5 before 3.5.6 had a bug (CVE-2026-2673) that could skip the hybrid group, but only when the group list uses the `DEFAULT` keyword. Hostashi does not set a group list, and the distributions ship fixed versions.

Check it yourself, from a machine with OpenSSL 3.5 or later:

```bash
openssl s_client -connect example.com:443 -groups X25519MLKEM768 </dev/null 2>/dev/null | grep -i 'group'
```

The output should name `X25519MLKEM768`. On the server, `openssl version` shows the version nginx uses.

## SSH and SFTP

Hostashi adds two drop-in files to `/etc/ssh/sshd_config.d/` (see [SSH and SFTP](SSH-and-SFTP.md)). They limit what site users may do and do not touch `KexAlgorithms`, `Ciphers` or `MACs`.

- **Checked:** Debian 13 ships OpenSSH 10.0, Ubuntu 26.04 ships OpenSSH 10.2. Since OpenSSH 10.0, mlkem768x25519-sha256 is the default key exchange.
- **Checked:** an SSH login to a live Hostashi server on Debian 13 used mlkem768x25519-sha256 (December 2026).
- **Assumption:** clients with OpenSSH 9.9 or later (and other clients that support ML-KEM) use it; older clients fall back to sntrup761x25519 (also post-quantum, OpenSSH 9.0 and later) or to curve25519 (classical).

Check it yourself:

```bash
ssh -v root@example.com exit 2>&1 | grep 'kex: algorithm'
```

The line should say `mlkem768x25519-sha256`. On the server, `sshd -T | grep kexalgorithms` lists what the server offers.

## Connections the panel makes

The panel and agent are written in Go 1.27. Go clients do not set `CurvePreferences` or `KeyExchanges`, so Go's defaults apply:

- **TLS** (S3 backup targets, outgoing mail over SMTP, external databases, Let's Encrypt): Go offers X25519MLKEM768 first by default since Go 1.24. The connection is post-quantum when the other side supports it.
- **SSH** (Git deploy, instance migration, CloudPanel import, backup host key check): `golang.org/x/crypto/ssh` offers mlkem768x25519-sha256 first. It does not support sntrup761x25519, so a server with an older OpenSSH (before 9.9) falls back to curve25519, which is classical. A CloudPanel server on Debian 12 is such a case.
- **restic** to SFTP uses the server's OpenSSH client (see above); restic to S3 uses the Go TLS defaults of the distribution's restic build.

## Data at rest

- **Backups:** restic encrypts the repository with AES-256 and authenticates it with Poly1305-AES. Symmetric encryption with 256-bit keys counts as safe against quantum computers.
- **Panel secrets** (backup passwords, SMTP and DNS credentials and similar) are stored encrypted with AES-256-GCM.
- Site databases and files are not encrypted by Hostashi; use disk encryption from your provider or the operating system if you need it.

## What is not post-quantum yet

These use classical signatures. Someone with a large quantum computer could forge them, but recorded traffic does not help: the threat starts only when such a computer exists, and the fix is to switch keys.

- **Certificates** from Let's Encrypt and your own certificates (ECDSA or RSA). Hostashi will switch when Let's Encrypt offers post-quantum certificates.
- **SSH host keys** (Ed25519, ECDSA, RSA from the distribution). OpenSSH has no post-quantum host keys yet.
- **Release signatures:** the apt repository is signed with Ed25519, releases with Sigstore (ECDSA).
- **Passkeys** in the panel (ECDSA, from the browser or the security key).
