---
description: "Welche Verschlüsselung Hostashi für HTTPS, SSH, Backups und gespeicherte Geheimnisse nutzt und wie viel davon schon gegen Quantenrechner hilft."
tags:
  - Sicherheit
  - Server-Admin
source_hash: d5823c7d50fa
---

# Verschlüsselung und Post-Quanten {#encryption-and-post-quantum}

**Für:** Server-Admins.
{ .hs-for }

Hostashi bringt keine eigene Kryptografie mit. Es nutzt, was Debian 13 oder Ubuntu 26.04 mitbringen (OpenSSL, OpenSSH), und die Go-Standardbibliothek, und es legt **nirgends** Schlüsseltausch-Verfahren oder TLS-Gruppen fest. Schaltet die Distribution oder Go ein neueres Verfahren ein, bekommt Hostashi es mit dem nächsten Paket-Update.

Diese Seite erklärt, was das für „jetzt mitschneiden, später entschlüsseln“ bedeutet: Jemand zeichnet heute verschlüsselten Verkehr auf und entschlüsselt ihn, sobald es einen großen Quantenrechner gibt. Dagegen hilft ein Schlüsseltausch, der ein klassisches Verfahren mit ML-KEM kombiniert (ein „hybrides“ Verfahren). Signaturen (Zertifikate, Host-Keys, Paketsignaturen) werden erst wichtig, wenn es so einen Rechner gibt, und lassen sich dann austauschen.

Jede Zeile sagt, woher wir es wissen:

- **Geprüft:** im Hostashi-Code oder in den Paketversionen der Distribution nachgelesen oder an einem laufenden Hostashi-Server mit Debian 13 gemessen (Dezember 2026).
- **Annahme:** folgt aus den Voreinstellungen der Upstream-Projekte, nicht gemessen.

## Überblick {#summary}

| Verbindung oder Daten | Gegen Quantenrechner geschützt? | Woher wir es wissen |
|---|---|---|
| HTTPS zu Sites und zum Panel (nginx) | Ja, hybrid mit X25519MLKEM768, wenn der Browser es kann | Geprüft (gemessen) |
| SSH und SFTP auf den Server | Ja, hybrid mit mlkem768x25519-sha256, wenn der Client es kann | Geprüft (gemessen) |
| Backups auf SFTP (restic) | Ja, hybrider Schlüsseltausch (OpenSSH-Client) | Geprüft (Version) |
| Backups auf S3, ausgehende Mails, externe Datenbanken | Ja, wenn die Gegenseite X25519MLKEM768 kann | Geprüft (Go-Voreinstellung, nichts festgelegt) |
| Git-Deploy, Instanz-Migration, CloudPanel-Import (SSH) | Ja, wenn der andere Server mlkem768x25519-sha256 kann | Geprüft (Go-Voreinstellung, nichts festgelegt) |
| Backup-Inhalte, gespeicherte Panel-Geheimnisse | Ja (AES-256) | Geprüft |
| Zertifikate, SSH-Host-Keys, Release-Signaturen | Nein, klassische Signaturen | Geprüft |

## HTTPS {#https}

Sites und Panel liefert nginx aus der Distribution aus, und nginx nutzt das OpenSSL der Distribution. Hostashi setzt `ssl_protocols` und `ssl_ciphers` (Letzteres wirkt nur bei TLS 1.2), aber kein `ssl_ecdh_curve` und kein `ssl_conf_command Groups`. Es gelten also die Standardgruppen von OpenSSL.

- **Geprüft:** Debian 13 liefert OpenSSL 3.5 (3.5.9 im Dezember 2026), Ubuntu 26.04 liefert OpenSSL 3.5.5. OpenSSL 3.5 bietet standardmäßig X25519MLKEM768 zuerst an.
- **Geprüft:** Ein laufender Hostashi-Server mit Debian 13 handelte für das Panel TLS 1.3 mit X25519MLKEM768 aus (Dezember 2026).
- **Annahme:** HTTP/3 (QUIC) nutzt dieselben Gruppen, weil nginx dieselben OpenSSL-Einstellungen an QUIC weitergibt.
- Browser ohne ML-KEM fallen auf X25519 zurück, das ist klassisch. Aktuelle Versionen von Chrome, Edge, Firefox und Safari können ML-KEM.
- OpenSSL 3.5 vor 3.5.6 hatte einen Fehler (CVE-2026-2673), durch den die hybride Gruppe übersprungen werden konnte, aber nur, wenn die Gruppenliste das Schlüsselwort `DEFAULT` nutzt. Hostashi setzt keine Gruppenliste, und die Distributionen liefern behobene Versionen.

Selbst prüfen, von einem Rechner mit OpenSSL 3.5 oder neuer:

```bash
openssl s_client -connect example.com:443 -groups X25519MLKEM768 </dev/null 2>/dev/null | grep -i 'group'
```

Die Ausgabe sollte `X25519MLKEM768` nennen. Auf dem Server zeigt `openssl version` die Version, die nginx nutzt.

## SSH und SFTP {#ssh-and-sftp}

Hostashi legt zwei Dateien in `/etc/ssh/sshd_config.d/` ab (siehe [SSH und SFTP](SSH-and-SFTP.md)). Sie schränken ein, was Site-Benutzer dürfen, und ändern `KexAlgorithms`, `Ciphers` und `MACs` nicht.

- **Geprüft:** Debian 13 liefert OpenSSH 10.0, Ubuntu 26.04 liefert OpenSSH 10.2. Seit OpenSSH 10.0 ist mlkem768x25519-sha256 der Standard-Schlüsseltausch.
- **Geprüft:** Ein SSH-Login auf einen laufenden Hostashi-Server mit Debian 13 nutzte mlkem768x25519-sha256 (Dezember 2026).
- **Annahme:** Clients mit OpenSSH 9.9 oder neuer (und andere Clients mit ML-KEM) nutzen es. Ältere Clients fallen auf sntrup761x25519 zurück (auch Post-Quanten, ab OpenSSH 9.0) oder auf curve25519 (klassisch).

Selbst prüfen:

```bash
ssh -v root@example.com exit 2>&1 | grep 'kex: algorithm'
```

Die Zeile sollte `mlkem768x25519-sha256` nennen. Auf dem Server listet `sshd -T | grep kexalgorithms`, was der Server anbietet.

## Verbindungen, die das Panel aufbaut {#connections-the-panel-makes}

Panel und Agent sind in Go 1.27 geschrieben. Die Go-Clients setzen weder `CurvePreferences` noch `KeyExchanges`, es gelten also die Voreinstellungen von Go:

- **TLS** (S3-Backupziele, ausgehende Mails über SMTP, externe Datenbanken, Let's Encrypt): Go bietet seit Go 1.24 standardmäßig X25519MLKEM768 zuerst an. Die Verbindung ist Post-Quanten, wenn die Gegenseite es kann.
- **SSH** (Git-Deploy, Instanz-Migration, CloudPanel-Import, Host-Key-Prüfung für Backups): `golang.org/x/crypto/ssh` bietet mlkem768x25519-sha256 zuerst an. sntrup761x25519 kann es nicht, ein Server mit älterem OpenSSH (vor 9.9) fällt also auf curve25519 zurück, das ist klassisch. Ein CloudPanel-Server auf Debian 12 ist so ein Fall.
- **restic** nutzt für SFTP den OpenSSH-Client des Servers (siehe oben), für S3 die Go-TLS-Voreinstellungen des restic-Pakets der Distribution.

## Gespeicherte Daten {#data-at-rest}

- **Backups:** restic verschlüsselt das Repository mit AES-256 und sichert es mit Poly1305-AES ab. Symmetrische Verschlüsselung mit 256-Bit-Schlüsseln gilt auch gegen Quantenrechner als sicher.
- **Panel-Geheimnisse** (Backup-Passwörter, SMTP- und DNS-Zugangsdaten und Ähnliches) liegen mit AES-256-GCM verschlüsselt.
- Datenbanken und Dateien der Sites verschlüsselt Hostashi nicht. Brauchst du das, nutze die Festplattenverschlüsselung deines Anbieters oder des Betriebssystems.

## Was noch nicht Post-Quanten ist {#what-is-not-post-quantum-yet}

Diese Teile nutzen klassische Signaturen. Wer einen großen Quantenrechner hat, könnte sie fälschen, aber mitgeschnittener Verkehr hilft dabei nicht: Die Gefahr beginnt erst, wenn es so einen Rechner gibt, und die Abhilfe ist ein Schlüsselwechsel.

- **Zertifikate** von Let's Encrypt und eigene Zertifikate (ECDSA oder RSA). Hostashi stellt um, sobald Let's Encrypt Post-Quanten-Zertifikate anbietet.
- **SSH-Host-Keys** (Ed25519, ECDSA, RSA aus der Distribution). OpenSSH hat noch keine Post-Quanten-Host-Keys.
- **Release-Signaturen:** Das apt-Repository ist mit Ed25519 signiert, Releases mit Sigstore (ECDSA).
- **Passkeys** im Panel (ECDSA, vom Browser oder Sicherheitsschlüssel).
