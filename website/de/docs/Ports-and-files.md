---
tags:
  - Server-Admin
  - Sicherheit
source_hash: 5c7aa4d093c9
---

# Ports und Dateien

**Für:** Server-Admins.
{ .hs-for }

## Ports {#ports}

| Port | Protokoll | Was | Offen für |
|------|-----------|-----|-----------|
| 22 | TCP | SSH und SFTP für dich und für Site-Benutzer | Internet; im Panel auf eine Allowlist beschränkbar |
| 80 | TCP | Websites über HTTP, Let's-Encrypt-Prüfungen, Weiterleitungen auf HTTPS | Internet, immer |
| 443 | TCP und UDP | Websites über HTTPS und HTTP/3 | Internet, immer |
| 8443 | TCP und UDP | das Panel (der Port lässt sich mit `--panel-port` ändern) | Internet; im Panel auf eine Allowlist beschränkbar |
| 8444 | TCP | das Datenbank-Tool (Adminer), aus dem Panel geöffnet; fehlt mit `--no-db-tool` | Internet; die Allowlist des Panels gilt |

Mit `--panel-port 443` hat das Panel keinen eigenen Port: nginx liefert es auf 443 unter seinem Hostnamen aus, neben den Sites. Die Firewall kann Panel- und Site-Verkehr auf einem gemeinsamen Port nicht unterscheiden, deshalb wendet nginx dort stattdessen die Allowlist des Panels an.

Die Firewall von Hostashi lässt nur diese Ports herein, plus was du im Panel oder mit `--firewall-allow` öffnest. Ausgehender Verkehr wird nicht eingeschränkt. Läuft auf einer Site TYPO3, fragt das Panel bei `get.typo3.org` nach dessen Releases, siehe [TYPO3](TYPO3.md#where-the-release-data-comes-from). Hast du zusätzlich eine Firewall bei deinem Anbieter, öffne dort dieselben Ports.

## Dateien und Verzeichnisse {#files-and-directories}

| Pfad | Was |
|------|-----|
| `/usr/bin/hostashi` | das Programm (Panel, Agent und Kommandozeile in einer Datei), aus dem Paket `hostashi`. Installer vor 1.0 haben es nach `/usr/local/bin` gelegt; das nächste Upgrade entfernt diese Kopie |
| `/usr/local/bin/wp` | der Befehl `wp` der Site-Benutzer: WP-CLI mit der PHP-Version ihrer Site, siehe [SSH und SFTP](SSH-and-SFTP.md#wp-cli) |
| `/etc/hostashi-php/<site>` | die PHP-Version einer PHP-Site, vom Agent für den Befehl `wp` geschrieben |
| `/opt/hostashi/wp-cli/<version>/wp-cli.phar` | das festgelegte WP-CLI, mit der ersten WordPress-Installation installiert |
| `/etc/hostashi/hostashi.env` | vom Installer geschriebene Einstellungen, etwa die Panel-Adresse |
| `/etc/hostashi/secret.key` | der geheime Schlüssel des Panels. **Sichere ihn außerhalb des Servers**; siehe unten. |
| `/var/lib/hostashi/hostashi.db` | die Panel-Datenbank: Sites, Benutzer, Einstellungen |
| `/home/<site>/htdocs` | das Web-Root einer Site; `/home/<site>` ist das Home-Verzeichnis des Linux-Benutzers der Site |
| `/home/.hostashi-cache/<site>` | der Seiten-Cache einer Site, wenn er an ist. Nur der Webserver kann ihn lesen; er zählt zum Speicherlimit der Site und wird nicht gesichert. |
| `/run/hostashi-valkey/<site>/valkey.sock` | der Objekt-Cache (Valkey) einer Site, wenn er an ist. Nur der eigene Benutzer der Site kann ihn öffnen; er enthält nichts Aufbewahrenswertes und ist nach einem Neustart leer. |
| `/var/log/nginx/sites/<site>/` | Zugriffs- und Fehlerlogs einer Site, nur für root und im Panel lesbar |
| `/var/log/hostashi/php/<site>/` | PHP-Fehlerlog einer Site, nur für root und im Panel lesbar |
| `/var/log/hostashi/app/<site>/` | die Ausgabe der App einer Site (`app.log`) und ihrer letzten WordPress-Installation (`wordpress.log`) und ihres letzten TYPO3-Vorgangs (`typo3-tasks.log`), nur für root und im Panel lesbar |
| `/var/log/nginx/hostashi/` | Zugriffs- und Fehlerlogs von Anfragen, die zu keiner Site gehören; `error.log` bekommt auch die fehlgeschlagenen Site-Passwörter, die fail2ban liest |
| `/var/lib/hostashi-web-auth/` | die Passwortdateien von Sites mit [Zugriffsschutz](Access-protection.md): Benutzernamen und Passwort-Hashes, nur für root und den Webserver lesbar |
| `/etc/logrotate.d/hostashi` | tägliche Rotation dieser Logs; das Panel legt fest, wie viele Tage sie aufbewahrt werden (Standard 7) |
| `/var/log/hostashi-install.log` | das Log des Installers |
| `/usr/share/hostashi/adminer/` | das Datenbank-Tool: das festgelegte Adminer (sein Build mit allen Treibern; die Vorschaltung von Hostashi lässt nur die Treiber für MySQL und PostgreSQL laufen), die Vorschaltung von Hostashi dafür und `adminer.css` mit den Schriften des Panels für dessen Aussehen |
| `/run/hostashi-adminer/tickets/` | Einmal-Tickets für das Datenbank-Tool; jedes wird bei der ersten Nutzung oder nach 60 Sekunden entfernt |
| `/run/hostashi-adminer/sessions/` | wann jede offene Sitzung des Datenbank-Tools endet, vom Agent geschrieben, wenn eine Sitzung im Panel geöffnet, verlängert oder beendet wird |
| `/etc/hostashi-adminer/servers/` | die externen Datenbankserver, die das Datenbank-Tool erreichen darf: ihre Adressen, eine Hosts-Datei und ihre CA-Zertifikate, vom Agent geschrieben |

### Schlüssel, die außerhalb des Servers liegen sollten {#keys-to-keep-outside-the-server}

Backups sind verschlüsselt. Ohne das Repository-Passwort und den Panel-Schlüssel kannst du sie auf einem neuen Server nicht wiederherstellen. Gib beide einmal aus und bewahre sie in einem Passwortmanager auf:

```sh
sudo hostashi backup key show
```

## Dienste {#services}

| Unit | Was |
|------|-----|
| `hostashi.service` | das Panel (läuft ohne root) |
| `hostashi-agent.service` | der Agent, der Änderungen am System vornimmt (läuft als root, nur feste Operationen) |
| `hostashi-php-<version>@<site>.service` | der PHP-FPM-Prozess einer Site |
| `hostashi-files@<site>.socket`, `hostashi-files@<site>.service` | der Dateimanager einer Site: von seinem Socket gestartet, wenn der Tab „Dateien“ genutzt wird, läuft als Benutzer der Site, stoppt nach 5 Minuten ohne Anfragen |
| `hostashi-backup.timer` | startet die geplanten Backups |
| `hostashi-adminer.service` | der PHP-FPM-Prozess des Datenbank-Tools (läuft als `hostashi-adminer`; Netzwerk nur zu den externen Datenbankservern, über das Drop-in `hostashi-adminer.service.d/servers.conf`) |

Prüf einen Dienst mit `systemctl status <unit>` und sein Log mit `journalctl -u <unit>`.
