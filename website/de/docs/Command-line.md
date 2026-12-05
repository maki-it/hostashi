---
tags:
  - CLI
  - API
  - Server-Admin
source_hash: 8dbfbfc0aadd
---

# Kommandozeile

**Für:** Server-Admins. Jeder Befehl läuft auf dem Server als root, zum Beispiel mit `sudo`, außer es steht etwas anderes dabei.
{ .hs-for }

Die meiste Arbeit erledigst du im Panel. Die Kommandozeile ist für das, was das Panel nicht für dich tun kann: die erste Anmeldung, wieder hineinkommen, Prüfungen und Notfälle.

## Hineinkommen {#getting-in}

| Befehl | Was er macht |
|--------|--------------|
| `hostashi setup-token` | Gibt das Einmal-Token für die erste Anmeldung aus. |
| `hostashi user recover [-public-url URL] NAME` | Entfernt Passwort und zweite Faktoren des Kontos `NAME`, aktiviert es und gibt einen neuen Einladungslink aus. Siehe [Wiederherstellung](Recovery.md). |

## Die API von der Kommandozeile nutzen {#using-the-api-from-the-command-line}

Diese Befehle funktionieren als beliebiger Benutzer und auf jedem Rechner, nicht nur auf dem Server. Sie sprechen mit einem API-Token mit der API des Panels, deine Rolle, die Scopes des Tokens und das Audit-Log gelten also wie im Panel.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi login [URL]` | Meldet dich über den Browser an. Er gibt einen Link und einen Code wie `WDJB-MJHT` aus. Öffne den Link in einem Browser, in dem du im Panel angemeldet bist (mit Passkey oder Passwort und zweitem Faktor), prüf, ob das Panel denselben Code und den Namen deines Computers zeigt, wähle, was das Token darf, und gib es frei. Der Befehl speichert das Token dann in `~/.config/hostashi/credentials.json` (nur für dich lesbar). `URL` ist die Adresse des Panels, zum Beispiel `https://panel.example.com`; auf dem Server selbst ist der Standard `http://127.0.0.1:8080`. |
| `hostashi login -token [URL]` | Liest stattdessen ein vorhandenes API-Token von stdin, für Skripte (siehe unten). |
| `hostashi whoami` | Zeigt das Konto, seine Rolle und die Scopes des Tokens. |
| `hostashi api` | Listet die Bereiche der API, etwa `sites`, `databases` oder `backups`. |
| `hostashi api BEREICH` | Listet die Befehle eines Bereichs mit ihren Argumenten. |
| `hostashi api BEREICH BEFEHL -h` | Erklärt einen Befehl: die Anfrage, die er schickt, den Token-Scope, den er braucht, und seine Felder. |
| `hostashi api BEREICH BEFEHL ARGS` | Führt ihn aus und gibt die Antwort als JSON aus, oder einen Download, wie er ist. |
| `hostashi logout` | Entfernt das gespeicherte Token. Es bleibt gültig, bis es abläuft; widerrufe es im Panel unter **Dein Konto → API-Tokens**, wenn es durchgesickert sein könnte. |

Zum Beispiel mit dem Token in einem Passwortmanager:

```sh
pass show hostashi | hostashi login -token https://panel.example.com
```

Jede Operation der API ist ein Befehl von `hostashi api`, alles, was das Panel über seine API kann, kann also auch die Kommandozeile. Argumente nach dem Befehl sind, in dieser Reihenfolge:

- die Namen in der Route, etwa die Site: `hostashi api sites get blog`
- Felder als `key=value`; Zahlen, `true`/`false` und kommagetrennte Listen werden in den Typ des Felds umgewandelt: `hostashi api limits set-site blog preset=small`
- ein beliebiger JSON-Wert als `key:=JSON`: `hostashi api limits set-site blog 'custom:={"memory":1073741824}'`
- der ganze Body mit `-d JSON`, `-d @DATEI` oder `-d -` für stdin
- eine Datei für einen Upload als `key=@DATEI`: `hostashi api pages create-status name=sorry kind=maintenance file=@sorry.html`

Befehle mit „panel only“ lehnen API-Tokens ab, zum Beispiel das Anlegen von Tokens; nimm dafür das Panel (siehe [API-Tokens](API-tokens.md)).

`HOSTASHI_URL` und `HOSTASHI_TOKEN` überschreiben die gespeicherte Anmeldung, zum Beispiel in CI-Jobs. Reines `http://` wird nur für den Server selbst angenommen (`127.0.0.1`, `::1`, `localhost`), damit ein Token nie unverschlüsselt durch ein Netz geht.

Gib nur eine Anmeldung frei, die du selbst gestartet hast: Wer sie gestartet hat, bekommt ein Token für dein Konto. Ein Code gilt zehn Minuten.

## Tab-Vervollständigung {#tab-completion}

Der Installer richtet die Tab-Vervollständigung für bash, zsh und fish ein. In einer neuen Shell wird `hostashi si` mit Tab zu `hostashi site`, und `hostashi api sites create` mit Tab zeigt die Felder dieses Befehls. Die Vervollständigung kennt die Befehle, ihre Flags, die Bereiche und Befehle von `hostashi api` und die Schlüssel von `hostashi site limits`. Sie braucht keine Anmeldung und fragt das Panel nicht, vervollständigt also keine Namen von Sites oder Datenbanken.

Für bash muss das Paket `bash-completion` installiert sein (auf den meisten Servern ist es das). Auf einem anderen Rechner oder für eine Shell, die der Installer nicht kennt, lade das Skript selbst:

```sh
source <(hostashi completion bash)        # in ~/.bashrc
source <(hostashi completion zsh)         # in ~/.zshrc, after compinit
hostashi completion fish | source         # in ~/.config/fish/config.fish
```

## Prüfungen {#checks}

| Befehl | Was er macht |
|--------|--------------|
| `hostashi doctor` | Prüft den Server und jede Site, ohne etwas zu ändern. Exit-Code `3`, wenn eine Prüfung fehlgeschlagen ist, sonst `0`. `-json` gibt das Ergebnis als JSON aus, `-checkmk` als [Checkmk](Checkmk.md)-Local-Check (immer Exit-Code `0`). |
| `hostashi ping` | Prüft, ob der Agent antwortet. |
| `hostashi version` | Gibt die Version aus. |

## Dienste {#services}

Diese Befehle gehen wie [`hostashi api`](#using-the-api-from-the-command-line) über die API des Panels, auch als root auf dem Server: Melde dich vorher einmal mit `hostashi login` an. Deine Rolle und die Scopes des Tokens (`services:…`, `system:…`) entscheiden, was geht, und jede Änderung steht im Audit-Log. Die Aktion auf der Kommandozeile zu nennen zählt als die Bestätigung, die das Panel verlangt.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi service list` | Listet die Dienste mit ihrem Status und automatischen Neustarts. `-json` gibt JSON aus. |
| `hostashi service ID [SITE] AKTION` | Führt eine Aktion aus, zum Beispiel `hostashi service nginx reload` oder `hostashi service php blog restart`. Nur die Aktionen aus dem [Dienstekatalog](Services-and-dashboard.md#services) funktionieren. |
| `hostashi system info` | Zeigt Hostname, Zeitzone, Uhr, Laufzeit und einen anstehenden Neustart als JSON. |
| `hostashi system timezones` | Listet die Zeitzonen, die der Server kennt. |
| `hostashi system timezone ZONE` | Setzt die Zeitzone, zum Beispiel `hostashi system timezone Europe/Berlin`. |
| `hostashi system hostname NAME` | Setzt den Hostnamen und aktualisiert `/etc/hosts` (siehe [Systemeinstellungen](System-settings.md)). |
| `hostashi system reboot HOSTNAME` | Startet den Server neu; der Hostname bestätigt das. |

## Sites {#sites}

`site create`, `site delete`, `site list`, `site move` und `site limits` gehen über die API des Panels und brauchen `hostashi login`. `site files` spricht mit dem Agent und braucht root auf dem Server.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi site list` | Listet die Sites mit Typ, Pool, Status und Domains. |
| `hostashi site create NAME DOMAIN[,DOMAIN...] [POOL]` | Legt eine statische Site mit ihren Domains an, zum Beispiel `hostashi site create blog blog.example.com,www.blog.example.com`. Ändere sie danach im Panel oder mit `hostashi api`. |
| `hostashi site delete NAME` | Löscht eine Site samt Dateien, Datenbanken und virtuellem Host. |
| `hostashi site move [-allow-no-quota] [-wait] NAME POOL` | Verschiebt die Dateien einer Site in einen anderen Storage-Pool, zum Beispiel `hostashi site move shop vol2`. Die Site zeigt während des letzten Durchgangs ihre Wartungsseite. `-allow-no-quota` bestätigt, dass auf einem Pool ohne Quota kein Speicherlimit mehr gilt, `-wait` verfolgt den Umzug bis zum Ende. Nur Admins. |
| `hostashi site files NAME` | Startet den Dateimanager einer Site und gibt seinen Socket aus. Das Panel erledigt das selbst; der Befehl ist für Prüfungen. |
| `hostashi site limits NAME` | Zeigt die Vorlage und die Limits einer Site. |
| `hostashi site limits NAME preset=VORLAGE` | Gibt der Site eine Limit-Vorlage. |
| `hostashi site limits NAME KEY=VALUE ...` | Ändert einzelne Limits, zum Beispiel `hostashi site limits blog memory=536870912 cpu-priority=high`. Weggelassene Werte bleiben, wie sie sind; 0 heißt kein Limit. |

`site limits` geht wie unter **Site → Limits** über die API des Panels: Es braucht `hostashi login` und ein Token mit `limits:read` (und `limits:write` zum Ändern). Die Schlüssel sind `memory` und `disk` (Bytes), `inodes`, `tasks`, `php-workers`, `cpu-priority` (`low`, `normal` oder `high`), `cpu-quota` (Prozent einer CPU), `db-size` (Bytes, warnt nur) und `db-connections`.

## Storage-Pools {#storage-pools}

Ein Storage-Pool ist ein zusätzliches Volume für die Home-Verzeichnisse von Sites, zum Beispiel ein Volume des Anbieters für große Sites. Hostashi formatiert oder mountet nie ein Volume. Du bereitest es zuerst vor:

<div class="admonition warning" markdown>
<p class="admonition-title">Vor dem Formatieren: das Gerät doppelt prüfen</p>

Formatieren löscht alles auf dem Volume, und `mkfs` weiß nicht, ob du es noch brauchst. Führ vor Schritt 1 `lsblk -f` und `cat /etc/fstab` aus und stell sicher, dass das Gerät das neue, leere Volume ist: Es hat keinen Mountpunkt, kein Label und keine UUID, die `/etc/fstab` noch nutzt, und ist nicht dort, wo `/home` liegt. Hypervisoren und Cloud-Konsolen hängen ein Volume womöglich unter einem Namen ein, den eine frühere Disk hatte (`/dev/sdb`), richte dich also nach Größe und Seriennummer (`lsblk -o NAME,SIZE,SERIAL,LABEL,UUID,MOUNTPOINTS`), nicht nach dem Namen.

Ersetzt das Volume ein altes, entferne die alte Zeile in `/etc/fstab` oder kommentier sie aus und führ `systemctl daemon-reload` aus. Eine Zeile, deren Gerät fehlt, lässt systemd bei jeder Anmeldung unterhalb dieses Mountpunkts 90 Sekunden darauf warten, und ohne `nofail` bleibt der nächste Start im Notfallmodus stehen. `hostashi doctor` meldet solche Zeilen (`system.fstab`).

</div>

1. Leg auf dem Volume ein ext4- oder XFS-Dateisystem an. Für Speicherlimits pro Site leg es mit Projekt-Quota an: `mkfs.ext4 -O quota,project -E quotatype=prjquota /dev/...` (ein vorhandenes, nicht gemountetes ext4-Volume: `tune2fs -O project,quota -Q prjquota /dev/...`). XFS braucht in diesem Schritt nichts.
2. Trag es per UUID (aus `lsblk -f`, nicht `/dev/sdX`) mit `nosuid,nodev,nofail` und, für Speicherlimits, `prjquota` in `/etc/fstab` ein, zum Beispiel `UUID=... /srv/vol1 ext4 nosuid,nodev,nofail,prjquota 0 2`, führ dann `systemctl daemon-reload` aus und mounte es.
3. Lass es leer (`lost+found` ist in Ordnung).

Ohne Projekt-Quota funktioniert ein Pool, aber seine Sites bekommen kein Speicherlimit. Der Agent schaltet die Durchsetzung der Limits auf jedem Pool ein, der die Belegung zählt, bei seinem Start und wenn ein Pool hinzukommt, `quotaon` ist also nicht nötig. `hostashi pool list` und `hostashi doctor` zeigen den Quota-Zustand jedes Pools: `enforced`, `counting` (Limits werden nicht durchgesetzt, doctor meldet einen Fehler) oder `off`.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi pool add [-default] NAME PFAD` | Fügt das unter PFAD gemountete Volume als Pool NAME hinzu. Er lehnt mit Begründung einen Pfad ab, der kein Mountpunkt ist, nicht ext4 oder XFS ist, nicht mit `nosuid,nodev` gemountet ist, nicht in `/etc/fstab` steht, nicht leer ist, in einem Systemverzeichnis liegt oder sich mit einem anderen Pool überschneidet. Mit `-default` landen neue Sites darauf, wenn sie keinen Pool nennen. |
| `hostashi pool list` | Listet die Pools mit Pfad, Zahl der Sites und Quota-Zustand; der Standard-Pool endet mit `default`. |
| `hostashi pool rename NAME NEUERNAME` | Gibt einem Pool einen neuen Namen. Sein Pfad, seine Sites und ihre Dateien bleiben, wo sie sind. Geht über die API des Panels (braucht `hostashi login`). |
| `hostashi pool default NAME` | Macht einen Pool zum Standard für neue Sites, die keinen Pool nennen. Geht über die API des Panels (braucht `hostashi login`). |
| `hostashi pool remove NAME` | Entfernt einen Pool ohne Sites, der nicht der Standard ist. Danach kannst du das Volume aushängen. |

Das Panel zeigt dasselbe unter **Server → Storage-Pools**, wo Admins einen Pool auch umbenennen und zum Standard machen können. Hinzufügen und Entfernen eines Pools bleiben auf der Kommandozeile, weil sie ein gemountetes Volume auf dem Server brauchen.

`hostashi doctor` meldet einen Fehler für einen Pool, dessen Volume nicht gemountet ist oder dessen Markierung fehlt, und warnt, wenn das Volume eines Pools ohne `nosuid,nodev` gemountet ist oder keinen Eintrag in `/etc/fstab` hat. Es prüft außerdem jedes Blockgerät in `/etc/fstab`: Ein Gerät, das nicht existiert, ist ohne `nofail` ein Fehler und mit `nofail` eine Warnung. Solange ein Volume fehlt, starten seine Sites nicht und lassen sich nicht ändern; mounte es und starte `hostashi-agent` neu.

Eine Site bekommt ihren Pool beim Anlegen. Ein Admin kann sie mit `hostashi site move` oder im Panel [in einen anderen Pool umziehen](Moving-a-site.md). Ihre Datenbanken bleiben im eigenen Verzeichnis von MariaDB.

## Datenbanken {#databases}

Diese Befehle gehen wie unter **Site → Datenbanken** über die API des Panels und brauchen `hostashi login` mit den Scopes `databases:…`.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi db list` | Listet die Datenbanken mit ihrer Site und ihren Benutzern. |
| `hostashi db create SITE NAME` | Legt eine Datenbank für eine Site an. |
| `hostashi db delete NAME` | Löscht eine Datenbank und ihre Benutzer. |
| `hostashi db user create DATENBANK BENUTZER` | Legt einen Datenbankbenutzer an. Liest das Passwort von der Standardeingabe; eine leere Zeile erzeugt eines und gibt es einmal aus. |
| `hostashi db import DATENBANK DATEI` | Lädt einen Dump in eine Datenbank. `DATEI` ist relativ zum Home-Verzeichnis der Site und endet auf `.sql` oder `.sql.gz`. |
| `hostashi db export DATENBANK DATEI` | Schreibt einen Dump einer Datenbank ins Home-Verzeichnis der Site. |
| `hostashi db user password BENUTZER` | Setzt ein neues Passwort für einen Datenbankbenutzer. Liest es von der Standardeingabe; eine leere Zeile erzeugt eines und gibt es einmal aus. |
| `hostashi db user delete BENUTZER` | Entfernt einen Datenbankbenutzer. |

## Backups {#backups}

Diese Befehle gehen über die API des Panels und brauchen `hostashi login`, außer `backup key show`, das nur root auf dem Server ausführen kann.

| Befehl | Was er macht |
|--------|--------------|
| `hostashi backup get` | Zeigt die Backup-Einstellungen, den öffentlichen Schlüssel und den Status als JSON. |
| `hostashi backup set` | Setzt Ziel, Aufbewahrung und Zeitfenster. Liest die Einstellungen als JSON von der Standardeingabe. |
| `hostashi backup hostkey` | Bestätigt den Host-Key des Backup-Servers. Liest eine Zeile mit einem öffentlichen Schlüssel von der Standardeingabe. |
| `hostashi backup start` | Startet jetzt ein Backup. |
| `hostashi backup status` | Zeigt den Status des letzten Backups. |
| `hostashi backup restore SITE SNAPSHOT` | Stellt einen Snapshot in einen neuen Ordner `restore-<Zeit>` im Home-Verzeichnis der Site wieder her. Nichts Vorhandenes wird überschrieben. |
| `hostashi backup restore-status ID` | Zeigt den Status einer Wiederherstellung. |
| `hostashi backup deleted [SITE]` | Listet gelöschte Sites, die noch Snapshots haben, oder die Snapshots einer davon. Ein Site-Name, den eine neuere Site wieder belegt, zeigt die Snapshots von vor dem Anlegen dieser Site. Nur Admins. |
| `hostashi backup restore-deleted SITE SNAPSHOT TARGET` | Stellt einen Snapshot einer gelöschten Site in einen neuen Ordner `restore-<Zeit>` im Home-Verzeichnis der bestehenden Site `TARGET` wieder her. Nur Admins. |
| `hostashi backup delete-deleted SITE` | Markiert alle Snapshots einer gelöschten Site, oder einer früheren Site eines wiederverwendeten Namens, zum Entfernen beim nächsten Backup-Lauf. Nur Admins. |
| `hostashi backup keep-deleted SITE` | Nimmt die Markierung vor dem nächsten Backup-Lauf zurück. Nur Admins. |
| `hostashi backup exclude SITE` | Lässt die Dateien und Datenbanken der Site ab dem nächsten Lauf aus den Backups heraus; ihre Snapshots bleiben. Nur Admins. |
| `hostashi backup include SITE` | Sichert eine ausgeschlossene Site ab dem nächsten Lauf wieder. Nur Admins. |
| `hostashi backup key show` | Gibt das Passwort des Backup-Repositorys und den Panel-Schlüssel aus. Bewahre sie außerhalb des Servers auf: Ohne sie lassen sich Backups auf einem neuen Server nicht wiederherstellen. |

## Umzug von CloudPanel {#moving-from-cloudpanel}

| Befehl | Was er macht |
|--------|--------------|
| `hostashi cloudpanel scan-remote` | Läuft auf dem **neuen** Server als root. Scannt den alten Server über den eingeschränkten SSH-Schlüssel, wie **Alten Server scannen** im Panel; `hostashi cloudpanel scan-status ID` zeigt, wie es gelaufen ist. Das Panel speichert den Bericht. |
| `hostashi cloudpanel scan` | Läuft auf dem **alten** CloudPanel-Server, wenn der neue ihn nicht erreichen kann. Zeigt, welche Sites sich umziehen lassen, ändert nichts. |

Der Rest des Umzugs läuft im Panel, siehe [Umzug von CloudPanel](CloudPanel-import.md).

## Alle Befehle {#all-commands}

`hostashi help` gibt jeden Befehl aus, auch die, die das Panel und die Systemdienste intern nutzen.

Das Paket installiert außerdem eine Manpage mit derselben Liste, `man hostashi` funktioniert also auf dem Server. Sie entsteht aus demselben Text wie `hostashi help` und ändert sich mit ihm.
