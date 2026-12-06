---
tags:
  - Umzug
  - Server-Admin
source_hash: 757be6fb0180
---

# Umzug auf einen neuen Server

**Für:** Panel-Admins.
{ .hs-for }

Hostashi kann eine ganze Instanz auf einen neuen Server umziehen: Sites, Konten mit ihren Passkeys, Einstellungen, Zertifikate, Cronjobs, SSH-Schlüssel, Dateien, Datenbanken mit ihren Benutzern und Passwörtern, das Audit-Log und die Backup-Konfiguration. Metriken und der Job-Verlauf bleiben auf dem alten Server. Beide Server brauchen dieselbe Hostashi-Version, und der neue Server muss frisch installiert sein, ohne Sites.

Öffne auf beiden Servern **Verwaltung → Migration** und den Tab **Hostashi-Server**. Der neue Server liest den alten per SSH mit einem gesperrten Schlüssel; auf dem alten Server läuft nichts außer seinem eigenen Panel.

## Bevor du anfängst {#before-you-start}

- Installiere Hostashi auf dem neuen Server mit **derselben Panel-Domain** wie der alte: Passkeys funktionieren nur unter der Domain, für die sie angelegt wurden. Stelle das DNS der Panel-Domain zusammen mit den Sites um.
- Lege die Storage-Pools an, die der alte Server nutzt, und installiere seine PHP-Versionen. Das Panel prüft das, bevor es etwas übernimmt.
- Der alte Server muss root die Anmeldung per Schlüssel über SSH erlauben (`PermitRootLogin prohibit-password` oder `yes`). Den Rest richtet der Installer ein.

## 1. Server verbinden {#1-connect-the-servers}

1. **Neuer Server:** Wähle bei **Dieser Server ist** die Option **Der neue Server**. Gib unter **Das ist der neue Server** die Adresse und den SSH-Port des alten Servers ein und wähle **Migrationscode erzeugen**. Kopiere den Code.
2. **Alter Server:** Wähle bei **Dieser Server ist** die Option **Der alte Server**. Füge unter **Das ist der alte Server** den Code ein, gib die IP-Adresse des neuen Servers ein und wie viele Tage der Schlüssel gelten soll (7 als Vorgabe, höchstens 30), und wähle **Freigeben und einfrieren**.
3. **Alter Server:** Kopiere den **Host-Key dieses Servers**. **Neuer Server:** Füge ihn unter **Host-Key des alten Servers** ein und wähle **Host-Key vertrauen**.

Der Schlüssel gilt nur von der Adresse des neuen Servers, kann nur Dateien per SFTP lesen und die Datenbank des alten Servers erreichen, und läuft von selbst ab.

!!! warning "Das alte Panel wird eingefroren"
    Ab **Freigeben und einfrieren** kann niemand im alten Panel etwas ändern, bis die Migration abgebrochen oder beendet ist: keine neuen Sites, Datenbanken, Cronjobs oder Benutzer, keine Domain- oder Passwortänderungen und keine Git-Deploys, auch nicht per Webhook. Die Sites laufen weiter wie bisher, und ihre Wartungsseiten lassen sich weiter schalten. Der neue Server übernimmt den Panel-Stand vom Einfrieren, so kann nichts verloren gehen, was später geändert würde.

## 2. Panel-Stand übernehmen {#2-take-the-panel-state-over}

1. **Neuer Server:** Wähle unter **Altes Panel holen** den Punkt **Panel-Stand holen**. Das Panel kopiert die Panel-Datenbank des alten Servers und versiegelt ihre Geheimnisse neu mit dem Schlüssel dieses Servers; hier ändert sich noch nichts.
2. Passt der neue Server nicht (andere Version, fehlender Storage-Pool oder fehlende PHP-Version), sagt das Panel, was fehlt. Behebe es und hole erneut.
3. Gib **panel ersetzen** ein und wähle **Panel-Stand übernehmen**. Die Konten des alten Servers ersetzen die dieses Panels: Jede Sitzung endet, auch deine. Melde dich wieder mit deinem Konto vom alten Server an.

Danach legt der neue Server die Sites an und kopiert ihre Home-Verzeichnisse und Datenbanken im Hintergrund, mehrere Sites gleichzeitig. Datenbankbenutzer behalten ihre Passwörter. Bis zum Abschluss holt der neue Server keine Zertifikate, hält alle Cronjobs pausiert und verschickt keine E-Mails: Der alte Server ist noch der aktive.

## 3. Final Sync und DNS {#3-final-sync-and-dns}

Für jede Site oder alle auf einmal:

1. **Alter Server:** Schalte die Wartungsseite der Site ein (**Wartungsseiten**), damit Besucher nichts ändern, was der Final Sync nicht mehr mitnimmt.
2. **Neuer Server:** Wähle unter **Final Sync** die Sites aus und wähle **Synchronisieren** (oder **Alle synchronisieren**). Nur was sich seit der ersten Kopie geändert hat, wird erneut kopiert; die Datenbanken werden erneut exportiert und geladen.
3. Stelle die Domains der Site auf den neuen Server um. Der neue Server hat das Zertifikat der Site schon, HTTPS funktioniert also sofort. Seine Wartungsseite ist aus.

## 4. Abschließen und beenden {#4-close-and-finish}

1. Prüfe, dass jede Domain und die Panel-Domain auf den neuen Server zeigen.
2. **Neuer Server:** Gib unter **Migration abschließen** die Adresse des alten Servers ein und wähle **Migration abschließen**. Der neue Server übernimmt: Zertifikate, Cronjobs, E-Mails und Backups starten, mit dem Backup-Ziel und dem Repository-Passwort des alten Servers.
3. **Alter Server:** Wähle **Beenden…**, gib **migration beenden** ein und bestätige. Seine Backups und Cronjobs enden endgültig, der Schlüssel des neuen Servers und der Datenbankbenutzer für die Kopie werden entfernt, und das Panel bleibt eingefroren. Danach kannst du den alten Server abschalten.

Beende den alten Server bald nach dem Abschluss: Bis dahin sichern beide Server in dasselbe Repository.

## Abbrechen {#cancel}

Bis zum Abschluss entfernt **Migration abbrechen** auf dem alten Server den Zugang des neuen Servers und taut das alte Panel wieder auf. Schalte die Wartungsseiten wieder aus und stelle das DNS zurück, falls du es geändert hast. Der neue Server behält, was er kopiert hat; installiere ihn neu, bevor du noch einmal anfängst.

## Grenzen {#limits}

- Dateien behalten Inhalt und Zeitstempel; ihre Rechte setzt Hostashi neu, so wie für jede Site.
- Absolute Symlinks in einem Home-Verzeichnis brechen, wenn der Storage-Pool auf dem neuen Server einen anderen Pfad hat.
- Sites mit einer Datenbank auf einem anderen Datenbankserver nutzen diesen weiter; kopiert werden nur Datenbanken im eigenen MariaDB des alten Servers.
