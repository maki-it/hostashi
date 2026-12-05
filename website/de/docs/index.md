---
tags:
  - Erste Schritte
source_hash: 45dc7c9438bf
---

# Hostashi-Dokumentation

Hostashi ist ein quelloffenes Control Panel für einen einzelnen Linux-Server. Es betreibt PHP-, Node.js-, Python-, statische, Reverse-Proxy- und Weiterleitungs-Sites mit nginx und Let's-Encrypt-Zertifikaten, installiert und aktualisiert WordPress, verwaltet MariaDB-Datenbanken (auch auf externen MariaDB-, MySQL- oder PostgreSQL-Servern), sichert mit restic auf SFTP- oder S3-kompatiblen Speicher und kann Sites von CloudPanel übernehmen. Es ist ein Produkt von [Maki IT](https://maki-it.de/).

## Für wen diese Doku ist {#who-this-is-for}

| Du bist … | Du brauchst | Fang an mit |
|-----------|-------------|-------------|
| **Server-Admin** | root auf dem Server | [Installation](Install.md) |
| **Panel-Admin** | die Rolle `admin` im Panel | [Erste Schritte im Panel](First-steps.md) |
| **Manager**, **Agentur** oder **Benutzer** | eine Einladung ins Panel | [Sites](Sites.md) und [Benutzer und Rollen](Users-and-roles.md) |

## Was Hostashi nicht macht {#what-hostashi-does-not-do}

Hostashi verwaltet einen Server. Es ist kein Mailserver und kein DNS-Server, und es hat keine Abrechnung und keine Reseller-Konten.

## Hilfe {#help}

- Aus dem Panel ausgesperrt? Siehe [Wiederherstellung](Recovery.md).
- Etwas funktioniert nicht? Fang mit der [Fehlersuche](Troubleshooting.md) an.
- Einen Fehler gefunden? Eröffne ein Issue im [Repository](https://github.com/maki-it/hostashi/issues).
- Ein Sicherheitsproblem? Folge der [SECURITY.md](https://github.com/maki-it/hostashi/blob/main/SECURITY.md) und eröffne kein öffentliches Issue.
