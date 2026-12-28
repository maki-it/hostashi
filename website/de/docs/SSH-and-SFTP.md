---
tags:
  - Dateien
  - SSH
  - Sicherheit
source_hash: f9447f8888c3
---

# SSH und SFTP

**Für:** alle, die eine Site öffnen können, auch Benutzer.
{ .hs-for }

Jede Site mit Dateien hat eine Anmeldung: ihren Linux-Benutzer, benannt wie die Site. Du meldest dich mit einem **SSH-Schlüssel** an; Passwörter werden nicht akzeptiert. Eine Site kann mehrere Schlüssel haben, zum Beispiel einen pro Person oder pro Deploy-Tool. Einen einfachen FTP-Server gibt es nicht, weil FTP alles unverschlüsselt überträgt; gängige FTP-Programme wie FileZilla können auch SFTP.

## Schlüssel hinzufügen {#add-a-key}

1. Erzeuge auf deinem Rechner einen Schlüssel, falls du noch keinen hast:

   ```sh
   ssh-keygen -t ed25519
   ```

2. Öffne den Tab **Sicherheit › SSH & SFTP** der Site und füge den Inhalt der `.pub`-Datei hinzu, zum Beispiel `~/.ssh/id_ed25519.pub`. Akzeptiert werden Ed25519, ECDSA oder RSA mit mindestens 3072 Bit.
3. Gib dem Schlüssel eine Bezeichnung, damit du später weißt, wessen Schlüssel es ist.
4. Wähle den Zugang:
   - **Nur SFTP** (Standard): Dateiübertragung mit SFTP und `scp`, kein Terminal.
   - **Shell**: zusätzlich ein Terminal, für Werkzeuge wie `wp`, `composer` oder `git`.

Der Schlüssel funktioniert nach wenigen Sekunden.

## Anmelden {#log-in}

```sh
sftp <site>@<server>
ssh <site>@<server>      # nur mit einem Shell-Schlüssel
```

`<server>` ist der Hostname oder die Adresse des Servers, Port 22. Vergleiche bei der ersten Anmeldung den Fingerprint, den dein Programm zeigt, mit den **Fingerprints der Host-Keys** im Tab. Weichen sie ab, mach nicht weiter.

Das Web-Root der Site ist `htdocs` im Home-Verzeichnis, in dem du landest.

## Was ein Site-Benutzer sehen kann {#what-a-site-user-can-see}

Sites können die Dateien der anderen nicht lesen, und ein Site-Benutzer sieht die Prozesse anderer Benutzer nicht. SFTP ist nicht im Home-Verzeichnis eingesperrt, aber alles außerhalb, was anderen Sites gehört, ist verschlossen.

Shell-Sitzungen laufen als Site-Benutzer, außerhalb der Limits der PHP-Prozesse der Site.

## WP-CLI {#wp-cli}

Auf einer PHP-Site führt der Befehl `wp` [WP-CLI](https://wp-cli.org/) mit der PHP-Version der Site aus, zum Beispiel:

```sh
cd htdocs
wp plugin list
wp core update
```

Es ist das WP-CLI-Release, mit dem Hostashi WordPress installiert. Der Server bekommt es mit der ersten WordPress-Installation aus dem Panel, siehe [WordPress installieren](WordPress.md#install-wordpress); bis dahin sagt `wp` das. Ein Server-Admin kann es auch mit `systemctl start hostashi-wpcli-install.service` installieren. `wp` läuft nicht als root, weil WP-CLI den eigenen Code der Site ausführt; als root nimm `runuser -u <site> -- wp …`.

## Schlüssel entfernen {#remove-a-key}

Lösch ihn in der Liste. Offene Sitzungen laufen weiter, bis sie enden. Solange eine Site deaktiviert ist, kann sich niemand anmelden; die Schlüssel bleiben erhalten.

Mehrere Keys lassen sich auf einmal löschen: siehe [Massenaktionen](Bulk-actions.md).

## Zu viele fehlgeschlagene Anmeldungen {#too-many-failed-logins}

fail2ban sperrt eine Adresse nach wiederholten fehlgeschlagenen SSH-Anmeldungen für eine Weile. Warte, oder bitte den Server-Admin, sie zu entsperren.
