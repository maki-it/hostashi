---
tags:
  - Erste Schritte
source_hash: f401d71ce506
---

# Hostashi-Dokumentation

Hostashi ist ein quelloffenes Control Panel für einen einzelnen Linux-Server: PHP-, Node.js-, Python- und statische Sites mit HTTPS, Datenbanken und Backups. Wähl aus, was du tun willst, oder drück `/` zum Suchen.

## Loslegen {#get-started}

<div class="hs-tasks" markdown>

- [Hostashi installieren](Install.md)

    Auf einem frischen Server mit Debian 13 oder Ubuntu 26.04.

- [Erste Schritte im Panel](First-steps.md)

    Admin-Konto, zweiter Faktor, Backups und die erste Site.

- [Von CloudPanel umziehen](CloudPanel-import.md)

    Sites, Datenbanken und Cron-Jobs übernehmen.

</div>

## Häufige Aufgaben {#common-tasks}

<div class="hs-tasks" markdown>

- [Site anlegen](Sites.md#create-a-site)

    PHP, Node.js, Python, statisch, Reverse Proxy oder Weiterleitung.

- [WordPress einrichten](WordPress.md)

    Installieren, aktuell halten, Adresse ändern.

- [Domains und HTTPS](Domains-and-HTTPS.md)

    DNS-Einträge, Let's Encrypt und eigene Zertifikate.

- [Backups einrichten](Backups.md)

    Verschlüsselt, auf einen SFTP-Server oder S3-Speicher.

- [Backup wiederherstellen](Restore-a-backup.md)

    Als Kopie oder über die Live-Site, mit einem Weg zurück.

- [Aus Git deployen](Git-deploy.md)

    Bei jedem Push, mit Rollback.

- [Dateien hochladen](SSH-and-SFTP.md)

    Per SFTP mit SSH-Schlüssel oder im [Dateimanager](File-manager.md).

- [Mit Datenbanken arbeiten](Databases.md)

    Anlegen, importieren, exportieren und ansehen.

- [Leute einladen](Users-and-roles.md#invite-someone)

    Kunden, Kollegen und Agenturen, jeweils mit einer Rolle.

</div>

## Wenn etwas nicht funktioniert {#when-something-does-not-work}

<div class="hs-tasks" markdown>

- [Fehlersuche](Troubleshooting.md)

    Fehlerseiten, langsame Sites, Zertifikate und fehlgeschlagene Backups.

- [Aus dem Panel ausgesperrt](Recovery.md)

    Passwort vergessen oder zweiter Faktor verloren.

- [Fehler melden](https://github.com/maki-it/hostashi/issues)

    Im Repository auf GitHub. Bei Sicherheitsproblemen folge stattdessen der [Sicherheitsrichtlinie](https://hostashi.com/docs/Security/).

</div>

## Für wen diese Doku ist {#who-this-is-for}

| Du bist … | Du brauchst | Fang an mit |
|-----------|-------------|-------------|
| **Server-Admin** | root auf dem Server | [Installation](Install.md) |
| **Panel-Admin** | die Rolle `admin` im Panel | [Erste Schritte im Panel](First-steps.md) |
| **Manager**, **Agentur** oder **Benutzer** | eine Einladung ins Panel | [Sites](Sites.md) und [Benutzer und Rollen](Users-and-roles.md) |

## Was Hostashi nicht macht {#what-hostashi-does-not-do}

Hostashi verwaltet einen Server. Es ist kein Mailserver und kein DNS-Server, und es hat keine Abrechnung und keine Reseller-Konten.

Hostashi ist ein Produkt von [Maki IT](https://maki-it.de/).
