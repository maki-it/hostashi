---
tags:
  - Fehlersuche
  - Monitoring
  - Server-Admin
source_hash: 109f77f7a4ad
---

# Fehlersuche

**Für:** Panel-Admins und Server-Admins.
{ .hs-for }

Funktioniert etwas auf dem Server oder einer Site nicht, fang mit den Zustandsprüfungen an. Sie nennen die meisten Probleme samt dem, was zu tun ist.

## 1. Zustandsprüfungen ansehen {#1-look-at-the-health-checks}

Öffne im Panel **Server → Zustand**. Auf dem Server führ aus:

```sh
sudo hostashi doctor
```

Beide führen dieselben Prüfungen aus, ohne etwas zu ändern: nginx, PHP, MariaDB, Zertifikate, Backups, Storage-Pools und Disk-Quota, fail2ban, Updates und jede Site. Jede Warnung und jeder Fehler kommt mit einem Hinweis, zum Beispiel dem genauen Befehl, um einen Dienst neu zu starten. `hostashi doctor -json` gibt dasselbe als JSON aus, und der Exit-Code ist `3`, wenn eine Prüfung fehlgeschlagen ist. Mit [Checkmk](Checkmk.md) oder [Metriken](Metrics.md) siehst du dieselben Probleme in deinem Monitoring.

## 2. Logs ansehen {#2-look-at-the-logs}

| Was | Wo |
|-----|----|
| Anfragen, nginx-Fehler und PHP-Fehler einer Site | der Tab **Betrieb › Logs** der Site, siehe [Site-Logs](Site-logs.md) |
| Die Ausgabe einer Node.js-, Python- oder App-Site und von WordPress-Läufen | derselbe Tab; auf dem Server unter `/var/log/hostashi/app/<site>/` |
| Cronjobs | der Tab **Cron** zeigt die Ausgabe jedes Laufs, siehe [Cronjobs](Cron-jobs.md) |
| Git-Deploys | der Tab **Git-Deploy** behält das Log jedes Deploys |
| Panel und Agent | `journalctl -u hostashi -u hostashi-agent` |
| PHP einer Site | `journalctl -u hostashi-php-<version>@<site>` |
| Installer und Upgrades | `/var/log/hostashi-install.log`, `/var/log/hostashi-upgrade.log` |
| Wer was im Panel geändert hat | das [Audit-Log](Audit-log.md) |

Alle Dienste und Dateien stehen unter [Ports und Dateien](Ports-and-files.md).

## Häufige Probleme {#common-problems}

### Eine Site zeigt 502 oder 503 {#a-site-shows-502-or-503}

1. Öffne die **Übersicht** der Site: Ist sie deaktiviert, im Wartungsmodus oder wird sie noch angelegt?
2. Lies das PHP-Fehlerlog im Tab **Logs** der Site. Ein fataler Fehler der Anwendung zeigt sich dort, nicht im Panel.
3. Prüf das PHP der Site auf dem Server. Die Zustandsprüfungen nennen seine Unit, zum Beispiel:

    ```sh
    systemctl status hostashi-php-8.4@shop
    ```

4. Eine Site, die an ihr Speicher- oder Prozesslimit stößt, bekommt unter Last Fehler. Der Tab **Nutzung** zeigt, wie nah sie dran ist, siehe [Site-Nutzung](Site-usage.md) und [Limits](Limits.md).

Mit [PHP bei Bedarf](PHP-on-demand.md) dauert die erste Anfrage nach einer ruhigen Phase etwas länger, während PHP startet; das ist kein Fehler.

### Eine Site zeigt einen 500-Fehler oder eine weiße Seite {#a-site-shows-a-500-error-or-a-white-screen}

Der PHP-Code der Site ist mit einem Fehler abgebrochen. Besucher sehen keine Details, weil PHP Fehler standardmäßig nicht in Seiten anzeigt.

1. Lies das PHP-Fehlerlog im Tab **Betrieb › Logs** der Site. Die letzten Zeilen nennen die Datei und den Fehler.
2. Fing es nach einem Update oder einer Änderung an, mach sie rückgängig: Schalte das Plugin oder Theme aus, das im Log steht, [roll den Deploy zurück](Git-deploy.md) oder [stell ein Backup wieder her](Backups.md#restore-a-backup).
3. Steht im Log `Allowed memory size … exhausted`, hat eine Anfrage mehr gebraucht als das Speicherlimit von PHP. Erhöh es in den [PHP-Einstellungen](PHP-settings.md).

### Eine Site ist langsam {#a-site-is-slow}

1. Öffne den Tab **Betrieb › Nutzung** der Site. Sind CPU oder Arbeitsspeicher am Limit, erhöh die [Limits](Limits.md) oder finde heraus, was so viel braucht, siehe [Site-Nutzung](Site-usage.md).
2. Schalte bei WordPress und anderen PHP-Sites den [Seiten-Cache](Page-cache.md) und den [Objekt-Cache](Object-cache.md) ein.
3. Verursachen Crawler viel vom Traffic, brems oder sperr sie, siehe [Anwendungsprofile](Application-profiles.md#ai-crawlers).

### PHP hat ein Update verpasst {#php-misses-an-update}

Nach einem PHP-Update warnen die Zustandsprüfungen, dass das PHP einer Site alten Code ausführt, und nennen die Units, die neu zu starten sind. Starte genau die Units aus dem Hinweis neu, eine pro Site:

```sh
sudo systemctl restart hostashi-php-8.4@shop hostashi-php-8.3@blog
```

Jede Site kann eine andere PHP-Version nutzen, bau die Unit-Namen also nie aus einer Version für alle Sites. Startest du eine Unit mit der falschen Version, startet ein zweites, kaputtes PHP für diese Site.

### nginx liefert nicht die aktuellen Einstellungen aus {#nginx-does-not-serve-the-current-settings}

Melden die Zustandsprüfungen, dass nginx eine ältere Generation ausliefert oder dass Dateien seiner Konfiguration von Hand geändert wurden, schick den gespeicherten Stand noch einmal an den Webserver. Melde dich zuerst mit der [Kommandozeile](Command-line.md) an und führ dann aus:

```sh
hostashi api system sync-web
```

Von Hand gemachte Änderungen in den erzeugten nginx-Dateien werden bei der nächsten Änderung ersetzt. Schreib eigene Direktiven stattdessen in die nginx-Snippets der Site (**Betrieb › nginx**, Admins).

### Kein Zertifikat für eine Domain {#no-certificate-for-a-domain}

Let's Encrypt prüft jeden Namen über Port 80. Prüf, ob die DNS-Einträge der Domain auf diesen Server zeigen und ob Port 80 in jeder Firewall davor offen ist. Der Tab **HTTPS** zeigt den Fehler und versucht es innerhalb der Stunde erneut; siehe [Domains und HTTPS](Domains-and-HTTPS.md). Für Wildcards oder wenn Port 80 nicht erreichbar ist, nimm ein [DNS-Konto](DNS-accounts.md).

### Jemand erreicht den Server oder das Panel nicht {#someone-cannot-reach-the-server-or-the-panel}

fail2ban hat die Adresse vielleicht nach fehlgeschlagenen Anmeldungen gesperrt. Schau unter **Server → Firewall → Gesperrte Adressen** nach oder führ `sudo hostashi firewall bans -address 203.0.113.7` aus, und entsperre sie dort oder mit `sudo hostashi firewall unban 203.0.113.7`. Adressen, die nie gesperrt werden dürfen, kommen auf die Nie-sperren-Liste. Siehe [Firewall](Firewall.md#blocked-after-failed-logins).

### Aus dem Panel ausgesperrt {#locked-out-of-the-panel}

Passwort oder zweiten Faktor verloren und es gibt keinen anderen Admin? Siehe [Wiederherstellung](Recovery.md).

### Ein Backup ist fehlgeschlagen {#a-backup-failed}

Die Seite **Backups** zeigt den Grund, und Admins bekommen eine E-Mail, wenn [E-Mail-Benachrichtigungen](Email-notifications.md) eingerichtet sind. **Verbindung testen** beim Backupziel prüft nur das Ziel. Siehe [Backups](Backups.md).

### Speicherlimits greifen nicht {#disk-limits-are-not-enforced}

Direkt nach der Installation wartet die Disk-Quota auf einen Neustart; die Zustandsprüfungen sagen das. Starte den Server einmal neu. Storage-Pools auf anderen Volumes brauchen eine eigene Projekt-Quota, siehe [Kommandozeile](Command-line.md).

### Ein Upgrade ist stehen geblieben {#an-upgrade-stopped}

Meldet `apt upgrade` einen Fehler für `hostashi`, läuft das Panel so weit wie möglich weiter. Lies `/var/log/hostashi-upgrade.log`, behebe die dort genannte Ursache und führ dann aus:

```sh
sudo dpkg --configure -a
```

Wie du zur vorherigen Version zurückkehrst, steht unter [Installation](Install.md#going-back-to-an-older-version).

## Hilfe bekommen {#asking-for-help}

Eröffne ein Issue im [Repository](https://github.com/maki-it/hostashi/issues) mit der Hostashi-Version, der Distribution und dem, was `sudo hostashi doctor` sagt. Ersetze Domainnamen, Adressen und Benutzernamen, die du nicht öffentlich machen willst. Issues werden auf Englisch geschrieben. Sicherheitsprobleme gehören nach [SECURITY.md](https://github.com/maki-it/hostashi/blob/main/SECURITY.md), nicht in ein öffentliches Issue.
