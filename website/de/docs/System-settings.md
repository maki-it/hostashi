---
tags:
  - Server-Admin
  - Panel-Admin
source_hash: 5d18e3798d7e
---

# Systemeinstellungen

**Für:** Admins. Manager und Benutzer sehen die Seite nicht.
{ .hs-for }

Hostashi zeigt Hostname, Zeitzone, Uhr und Laufzeit des Servers, ändert Hostname und Zeitzone und startet den Server neu ([ADR-0060](https://github.com/maki-it/hostashi/blob/main/docs/adr/0060-time-zone-hostname-and-reboot.md)). Die Seite enthält auch die eigenen Einstellungen des Panels und die serverweiten Einstellungen für Logs und Virenscan.

Öffne **System** im Serverteil des Menüs. Die Seite hat vier Tabs:

- **Server**: die Daten des Servers, Hostname, Zeitzone, Updates und Neustart.
- **Panel**: das Zertifikat des Panels, seine echte IP, die Speicherwarnungen der Sites und die [Metriken](Metrics.md).
- **Logs & Virenscan**: wie lange [Site-Logs](Site-logs.md) aufbewahrt werden, und der [Virenscan](Virus-scan.md).
- **Branding**: dein eigener Name, dein Logo, deine Farbe und deine Links.

Links von der Seite **Zustand** und aus E-Mails öffnen den passenden Tab, zum Beispiel `#/system?tab=panel`.

## Server {#server}

Die erste Karte zeigt Hostname, Zeitzone, die Uhr des Servers und ob sie synchronisiert ist, und die Laufzeit. Darunter zeigt sie, worauf der Server läuft:

- **Betriebssystem** aus `/etc/os-release`, mit Kernel-Release und Architektur.
- **vCPUs / Kerne**: die logischen Prozessoren, die der Kernel nutzt, mit dem Prozessormodell, wenn der Kernel eines nennt.
- **Arbeitsspeicher**: der gesamte RAM.
- **Öffentliche IPv4** und **Öffentliche IPv6**: die öffentlichen Adressen an den Netzwerkschnittstellen des Servers, jeweils mit Kopier-Button. Hostashi fragt dafür keinen externen Dienst. **Hinter NAT** heißt, dass der Server nur eine private IPv4-Adresse hat: Die öffentliche liegt auf einem Router oder im Netz des Anbieters.

![Die Karte „Server“ auf der Seite „System“](images/system-server.png)

**Neustart nötig** erscheint, wenn installierte Updates auf einen Neustart warten, mit den Paketen, die ihn verlangt haben. Der Server startet nie von selbst neu.

## Hostname {#hostname}

Nimm Kleinbuchstaben, Ziffern und Bindestriche. Ein voller Name wie `web2.example.org` geht auch, bis zu 64 Zeichen. Die Adresse des Panels und die Sites ändern sich nicht.

Hostashi setzt den Namen über systemd und außerdem:

- richtet die Zeile `127.0.1.1` in `/etc/hosts` auf den neuen Namen, damit `sudo` und lokale Auflösungen weiter funktionieren;
- schreibt `/etc/cloud/cloud.cfg.d/90-hostashi-hostname.cfg`, wenn cloud-init installiert ist, damit es beim nächsten Start nicht wieder den Servernamen aus der Cloud setzt.

## Zeitzone {#time-zone}

Tipp, um in der Liste der Zonen zu suchen, die der Server kennt. Vor dem Speichern zeigt der Hinweis, was die Uhr des Servers dann anzeigen würde.

- Die Cronjobs der Sites folgen der neuen Zeitzone sofort.
- MariaDB nutzt sie nach seinem nächsten Neustart (**Dienste**, MariaDB, neu starten).
- PHP behält sein eigenes `date.timezone` (siehe [PHP-Einstellungen](PHP-settings.md)).

## Updates {#updates}

Erscheint auf Servern, die aus dem Paket `hostashi` eingerichtet wurden. Die Karte zeigt die installierte Hostashi-Version und die neueste, die apt im Hostashi-Repository gesehen hat (apt holt die Liste einmal am Tag). Die Versionen verlinken auf ihre Release Notes.

**Patches für Node.js und Python** zeigt das Paket `hostashi-runtimes`: neuere Patch-Releases der festgelegten Node.js- und Python-Linien, als signierte Daten in der Suite `runtimes` des Hostashi-Repositorys veröffentlicht und von unattended-upgrades jeden Tag installiert, unabhängig vom Schalter unten ([ADR-0077](https://github.com/maki-it/hostashi/blob/main/docs/adr/0077-automatic-security-updates-for-pinned-runtimes.md)). Der Agent installiert dann das neue Release mit seiner Prüfsummenkontrolle. **Nicht eingerichtet** heißt, dass der Installer seit Erscheinen des Pakets nicht gelaufen ist; das sagt auch die Seite „Zustand“.

Der Schalter **Automatische Updates** wirkt sofort und wird im Audit-Log vermerkt:

- **An**: unattended-upgrades installiert neue Hostashi-Versionen zusammen mit den täglichen Sicherheitsupdates. Jedes Update legt vorher eine Kopie der Panel-Datenbank an. Hostashi schreibt dafür `/etc/apt/apt.conf.d/53hostashi-auto-update`, dieselbe Datei wie die Installer-Option `--auto-update`.
- **Aus**: Neue Versionen warten auf `sudo apt upgrade`. Die Seite **Zustand** und eine E-Mail sagen, wenn eine erschienen ist.

Ein späterer Lauf des Installers ohne `--auto-update` lässt den Schalter, wie er ist.

![Die installierte Version und automatische Updates auf der Seite „System“](images/system-updates.png)

## Panel-Zertifikat {#panel-certificate}

Im Tab **Panel**. Erscheint, wenn das Panel einen eigenen Hostnamen hat (siehe [Installation](Install.md)). Es funktioniert wie das Zertifikat einer Site (siehe [Domains und HTTPS](Domains-and-HTTPS.md)): Let's Encrypt erneuert es von selbst, oder du lädst ein eigenes Zertifikat hoch oder erzeugst einen CSR. Das Zertifikat des Panels lässt sich nicht löschen.

![Das Panel-Zertifikat und die Einstellung zur echten IP auf der Seite „System“](images/system-panel.png)

Die Seite **Zustand** warnt vor dem Zertifikat als **Panel-Zertifikat**: 21 Tage vor Ablauf, als Fehler 7 Tage vorher und wenn das Holen oder Erneuern fehlgeschlagen ist. Sie nennt den Grund in wenigen Worten, etwa „kein DNS-Eintrag“. Die Zeile verlinkt zurück auf diese Seite; dort sagt die Karte, was zu tun ist, und zeigt unter **Technische Meldung** die vollständige Meldung von Let's Encrypt. Admins bekommen außerdem eine E-Mail (siehe [E-Mail-Benachrichtigungen](Email-notifications.md)).

![Eine Warnung zum Panel-Zertifikat auf der Seite „Zustand“](images/health-panel-tls.png)

## Echte IP des Panels {#real-ip-of-the-panel}

Im Tab **Panel**. Nur für eine Panel-Adresse hinter einem CDN oder Load Balancer. Siehe [Echte IP](Real-visitor-address.md).

## Speicherwarnungen der Sites {#site-disk-warnings}

Im Tab **Panel**. Legt fest, ab wann Speicherplatz, Dateien und [Datenbanken](Database-limits.md) einer Site als fast voll gelten, gemessen an den [Limits](Limits.md) der Site ([ADR-0098](https://github.com/maki-it/hostashi/blob/main/docs/adr/0098-configurable-site-disk-warnings.md)). Eine Einstellung für alle Sites:

| Feld | Standard | Wirkung |
|---|---|---|
| Warnung ab | 80 % | Eine Warnung auf der Seite **Zustand**, in `hostashi doctor` und [Checkmk](Checkmk.md), im Tab **Limits** der Site und in der Übersicht |
| Kritisch ab | 95 % | Dasselbe als Fehler |
| E-Mail ab | 90 % | Eine E-Mail in der Kategorie *Speicherplatz* der [E-Mail-Benachrichtigungen](Email-notifications.md) |

Nimm den Haken bei **Warnen, wenn eine Site ihre Limits füllt** heraus, um diese Warnungen auszuschalten: Dann zeigt keine Site eine Speicher- oder Datenbankwarnung und es gehen keine E-Mails raus. Die Limits gelten weiter, eine volle Site fällt also erst auf, wenn Schreibzugriffe scheitern. Die Zahlen bleiben gespeichert, falls du die Warnungen wieder einschaltest. **Auf Standard zurücksetzen** trägt die Werte oben ein.

Die Platten des Servers selbst gehören nicht zu dieser Einstellung und behalten ihre festen Schwellen. `hostashi doctor` und Checkmk übernehmen eine Änderung innerhalb von fünf Minuten.

![Die Speicherwarnungen der Sites im Tab Panel](images/system-site-disk-warnings.png)

## Branding {#branding}

Im Tab **Branding**. Dein eigenes Branding für alle, die das Panel nutzen ([ADR-0104](https://github.com/maki-it/hostashi/blob/main/docs/adr/0104-branding-of-the-panel.md)). Es gibt ein Branding pro Server, es erscheint schon beim Login, und leere Felder behalten das Aussehen von Hostashi.

| Feld | Wirkung |
|---|---|
| Logo | Ein PNG bis 1024 × 1024 Pixel oder ein SVG, höchstens 512 KiB. Steht in der Seitenleiste, beim Login und als Browser-Icon. Ein quadratisches Logo passt am besten |
| Name | Ersetzt *Hostashi* in der Seitenleiste, beim Login, im Browser-Titel und in den Texten, die Agenturen und User lesen. Höchstens 40 Zeichen |
| Akzentfarbe | Die Farbe von Hauptbuttons, Links und Markierungen, als `#rrggbb`. Wäre eine Farbe auf hellem oder dunklem Grund schlecht lesbar, passt Hostashi sie an, und die Vorschau zeigt das Ergebnis. Warnungen und Fehler behalten ihre Farben |
| Support, Impressum, Datenschutz | Links unter dem Login-Formular und in der Seitenleiste. `https://`-Adressen; beim Support geht auch `mailto:` |

![Der Tab Branding mit eigenem Logo, Namen und eigener Farbe](images/system-branding.png)

![Die Login-Seite mit eigenem Branding](images/login-branding.png)

Gut zu wissen:

- Texte für Admins über das Produkt selbst, zum Beispiel zu Updates und zum Zustand des Servers, nennen weiter Hostashi.
- Den Link zu dieser Dokumentation in der Seitenleiste sehen alle. Die Dokumentation nennt Hostashi: Schalte **Doku-Link auch für Benutzer zeigen** aus, dann sehen ihn nur Admins.
- **Open-Source-Lizenzen** unter dem Login-Formular und auf der Kontoseite führt immer zum Quellcode von Hostashi. Die Lizenz (AGPL-3.0) will, dass Nutzer ihn bekommen können. Betreibst du eine geänderte Version, bau sie mit `VITE_SOURCE_URL` und der Adresse deines Quellcodes.
- E-Mails des Panels nutzen den Namen und die Farbe, mit dem ersten Buchstaben des Namens statt des Logos: E-Mails enthalten keine Bilder. Der Absendername ist ein eigenes Feld unter [E-Mail](Email-notifications.md).
- [Adminer](Databases.md#browse-and-edit-the-data) zeigt die Farbe und das Logo oder den ersten Buchstaben des Namens. Eine Änderung gilt für Sitzungen, die ab dann geöffnet werden.
- Authenticator-Apps und Passkey-Dialoge zeigen den neuen Namen bei Logins, die ab dann eingerichtet werden. Vorhandene funktionieren weiter und behalten ihre alte Bezeichnung.
- Wer die Adresse des Panels öffnet, sieht das Branding, auch ohne Login.
- Ein SVG wird unverändert gespeichert. Browser führen Skripte darin nicht aus: Das Panel zeigt es nur als Bild und liefert es mit einer Richtlinie aus, die Skripte sperrt.

## Neustart {#reboot}

**Server neu starten …** verlangt, dass du den Hostnamen eintippst. Jede Site, die Datenbanken und das Panel stehen, bis der Server wieder da ist, meist innerhalb von ein bis zwei Minuten. Die Seite wartet und verbindet sich von selbst neu. Antwortet das Panel zehn Minuten lang nicht, prüf den Server in der Konsole deines Hosting-Anbieters.

## Audit-Log {#audit-log}

Jede Änderung steht im [Audit-Log](Audit-log.md): `system.hostname` und `system.timezone` mit altem und neuem Wert, `system.reboot` mit dem Hostnamen und ob Updates darauf gewartet haben, `settings.branding` mit den geänderten Feldern des Brandings.

## API und Kommandozeile {#api-and-command-line}

| Route | Scope |
|-------|-------|
| `GET /api/v1/system`, `GET /api/v1/system/timezones` | `system:read` |
| `PUT /api/v1/system/hostname`, `PUT /api/v1/system/timezone` | `system:write` |
| `POST /api/v1/system/reboot` mit `{"confirm": "<hostname>"}` | `system:write` |

Auf dem Server, als root: `hostashi system info`, `hostashi system timezones`, `hostashi system timezone ZONE`, `hostashi system hostname NAME` und `hostashi system reboot HOSTNAME` (siehe [Kommandozeile](Command-line.md)).

## Voraussetzungen {#requirements}

Der Agent spricht über den Systembus mit systemd-timedated, systemd-hostnamed und systemd-logind. Der Installer fügt die Pakete `dbus` und `tzdata` hinzu. Ohne laufenden Bus sagt die Seite das und ändert nichts.
