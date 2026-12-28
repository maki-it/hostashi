---
tags:
  - Sicherheit
  - Dateien
source_hash: 3c6c0c803631
---

# Virenscan

**Für:** Admins schalten den Scan für den Server ein. Alle, die eine Site öffnen dürfen, auch Benutzer, können sie prüfen und auffällige Dateien in Quarantäne verschieben. Admins und Manager der Site ändern ihren Zeitplan, markieren Fehlalarme und holen Dateien aus der Quarantäne zurück.
{ .hs-for }

Der Virenscan prüft die Dateien deiner Sites mit [ClamAV](https://www.clamav.net/), dem quelloffenen Scanner aus der Distribution des Servers. Er findet bekannte Schadsoftware wie Web-Shells, Mailer und infizierte Uploads, listet die auffälligen Dateien auf und lässt dich sie in eine Quarantäne verschieben. Er löscht nie eine Datei.

Bei Sites mit WordPress [vergleicht ein Scan außerdem WordPress und seine Plugins mit den Originalen](#wordpress-compared-with-the-originals) von WordPress.org. Das findet Änderungen, die ClamAV nicht kennt, und geht auch ohne ClamAV.

Ein sauberes Ergebnis heißt nicht, dass die Site sauber ist: ClamAV findet nur bekannte Muster. Halte die Software der Sites aktuell und die [Firewall](Firewall.md) an.

## Einschalten {#switch-it-on}

Auf einem neuen Server ist ClamAV aus; bis es an ist, werden nur Sites mit WordPress geprüft. Ein Admin schaltet es unter **System → Logs & Virenscan** ein. Hostashi installiert dann ClamAV und seinen Signatur-Updater aus der Distribution; das dauert ein bis zwei Minuten.

![Den Virenscan einschalten](images/system-malware.png)

ClamAV braucht beim Prüfen Arbeitsspeicher: Plane etwa 1,5 GB freien RAM ein, solange eine Site geprüft wird. Die Karte zeigt den Arbeitsspeicher des Servers und warnt unter 2 GB. Auf dem ganzen Server wird immer nur eine Site auf einmal geprüft, der Speicher fällt also einmal an, nicht pro Site, und zählt nicht zum [Speicherlimit](Limits.md) einer Site. Die Signaturen belegen etwa 300 MB auf der Disk und werden mehrmals am Tag aktualisiert. ClamAV selbst wird einmal am Tag aus der Distribution aktualisiert: Hostashi aktualisiert nur die ClamAV-Pakete, auch mit Versionen, die die Distribution außerhalb ihrer Sicherheitsupdates ausliefert. Die Karte zeigt die installierte Version.

**Ausschalten…** neben dem Status entfernt ClamAV und seine Signaturen wieder. Funde, Verlauf und Quarantäne bleiben.

Du kannst ihn auch mit dem Server installieren: `install.sh apply --malware-scan` (siehe [Installation](Install.md)).

## Echtzeit-Scan {#real-time-scan}

Bei eingeschaltetem Virenscan kann ein Admin unter **System → Logs & Virenscan** auch den **Echtzeit-Scan** einschalten. ClamAV beobachtet dann die Home-Verzeichnisse der Sites und prüft jede Datei, gleich nachdem sie geschrieben oder geändert wurde, zum Beispiel einen Upload über ein Formular, SFTP oder den [Dateimanager](File-manager.md).

Der Echtzeit-Scan meldet nur. Er blockiert, verschiebt oder löscht keine Datei: Auffällige Dateien erscheinen im Tab **Sicherheit › Virenscan** der Site als **Echtzeit, heute**, und du verschiebst sie wie gewohnt in die Quarantäne. Admins bekommen höchstens eine E-Mail pro Site und Stunde.

Er hält den ClamAV-Daemon ständig am Laufen und braucht deshalb dauerhaft etwa 1,5 GB RAM, nicht nur während eines Scans. Schalte ihn nur auf Servern mit genug Arbeitsspeicher ein; die Karte warnt unter 4 GB. Solange er an ist, nutzen geplante und manuelle Scans ebenfalls den Daemon.

**Echtzeit-Scan ausschalten** stoppt den Daemon und entfernt sein Paket. Funde bleiben.

## Eine Site prüfen {#scan-a-site}

Öffne den Tab **Sicherheit › Virenscan** der Site.

![Der Tab „Virenscan“ einer Site](images/site-malware.png)

- **Jetzt prüfen** prüft die Site sofort oder nach der Site, die gerade geprüft wird.
- Während ein Scan läuft, zeigt ein Balken, wie viele Dateien er von den Dateien der Site gelesen hat. Der Server listet die Dateien zuerst („Gesamtzahl wird ermittelt“); große Dateien dauern länger, deshalb kann der Balken stehen bleiben.
- **Zeitplan**: wöchentlich (Standard), jede Nacht oder nur auf Wunsch. Geplante Scans laufen nachts zwischen 1 und 5 Uhr Serverzeit, jede Site zu ihrer eigenen festen Zeit.

ClamAV liest jede Datei im Home-Verzeichnis der Site, nur lesend und ohne Netzwerk, als eigener Benutzer der Site. Der Ordner `.cache` wird übersprungen. Site-Datenbanken werden nicht geprüft.

### Einzelne Dateien oder Ordner prüfen {#scan-some-files-or-folders}

Wähle im [Dateimanager](File-manager.md) bis zu 100 Dateien und Ordner aus und klick auf **Auf Viren prüfen**. Der Button ist da, solange der Virenscan an ist. Der Scan wartet wie jeder andere, und seine Ergebnisse erscheinen im Tab **Virenscan**; der Verlauf listet die ausgewählten Pfade.

![Für einen Virenscan ausgewählte Dateien im Dateimanager](images/files-virus-scan.png)

Ein Scan einer Auswahl markiert nur auffällige Dateien innerhalb der Auswahl als nicht mehr da, wenn sie fehlen. Auffällige Dateien anderswo in der Site bleiben, wie sie sind.

## Auffällige Dateien {#flagged-files}

Jede auffällige Datei zeigt ihren Pfad, den Namen der passenden Signatur, ihre Größe und wann sie zuerst gesehen wurde. **Ordner öffnen** öffnet ihren Ordner im [Dateimanager](File-manager.md).

| Aktion | Was sie macht |
|---|---|
| **Quarantäne** | Verschiebt die Datei nach deiner Bestätigung aus der Site. Besucher und die Site bekommen dafür ein 404. Verschoben wird nur eine Datei, die seit dem Scan unverändert ist. |
| **Fehlalarm** | Markiert die Datei als harmlos. Derselbe Inhalt mit derselben Signatur wird nicht wieder gemeldet, unter keinem Pfad. Eine geänderte Datei wird wieder gemeldet. |
| **Original wiederherstellen** | Bei einer geänderten Datei von WordPress oder einem Plugin, statt **Quarantäne**: Legt das Original von WordPress.org an ihren Platz. Die geänderte Datei kommt in die Quarantäne; **Geänderte Datei zurückholen** macht das rückgängig. |
| **Wiederherstellen** | Legt eine Datei aus der Quarantäne zurück an ihren Platz, im Besitz des Site-Benutzers. Das schlägt fehl, wenn dort jetzt eine andere Datei liegt. |
| **Wieder melden** | Macht **Fehlalarm** rückgängig. |

### WordPress im Vergleich mit den Originalen {#wordpress-compared-with-the-originals}

Ein Scan einer ganzen Site vergleicht WordPress und seine Plugins mit dem, was WordPress.org für die installierten Versionen veröffentlicht hat. Er meldet:

- **Weicht vom Original auf WordPress.org ab**: Eine Datei wurde geändert. Die Site braucht sie noch, nimm deshalb **Original wiederherstellen**, statt sie zu verschieben.
- **Zusätzliche PHP-Datei, die nicht zum Original gehört**: Eine PHP-Datei mit Code in einem Ordner von WordPress oder einem Plugin, die dort nicht hingehört. Verschieb sie in die Quarantäne, wenn du sie nicht kennst.

Das braucht kaum Arbeitsspeicher und funktioniert auch, solange ClamAV aus ist: **Jetzt prüfen** und den Zeitplan gibt es dann nur für Sites mit WordPress.

Die Karte **WordPress-Originale** zeigt, was der letzte Scan verglichen hat, und nennt, was er nicht prüfen konnte und warum. Das sind meist Bezahl-Plugins, Plugins mit eigener Update-Quelle und Versionen, die WordPress.org nicht kennt. *Nicht prüfbar* heißt nicht *sauber*: Steht dort ein Plugin, das von WordPress.org kommt, sieh es dir an.

Nicht verglichen werden Themes, Must-Use-Plugins, `wp-config.php`, andere Dateien im Web-Root und in `wp-content` und ein WordPress in einem Unterordner des Document-Roots. ClamAV liest sie alle trotzdem.

**Original wiederherstellen** lädt die installierte Version von WordPress.org herunter, bei WordPress selbst kann das einige Sekunden dauern. Dateien über 2,5 MB lassen sich hier nicht wiederherstellen; installiere dann das Plugin neu. Eine wiederhergestellte Datei schließt nicht die Lücke, durch die sie geändert wurde: Aktualisiere WordPress und seine Plugins und ändere die Passwörter.

Für den Vergleich spricht der Server `api.wordpress.org` und `downloads.wordpress.org` über HTTPS an. Er schickt Version und Sprache von WordPress und Namen und Versionen der Plugins, nie eine Domain oder einen Site-Namen. Um das für eine Site abzustellen, setz ihren Zeitplan auf **Nur auf Wunsch**.

### PHP im Upload-Ordner von WordPress {#php-in-the-wordpress-upload-folder}

Bei jedem Scan sieht sich Hostashi außerdem die PHP-Dateien unter `wp-content/uploads` an. WordPress legt dort Bilder und Dokumente ab, ein Skript an dieser Stelle ist oft das, was ein Angreifer hinterlassen hat. Eine Datei mit Code wird als **PHP-Code im Upload-Ordner von WordPress** gemeldet, auch wenn ClamAV sie nicht kennt. Leere Platzhalter wie `<?php // Silence is golden.` werden nicht gemeldet, ebenso wenig Dateien, die sofort abbrechen und danach nur Daten enthalten, zum Beispiel `<?php die('Access denied.'); ?>` mit den Einstellungen eines Plugins darunter.

Einzelne Plugins legen dort wirklich PHP-Dateien mit Code ab. Wenn du die Datei kennst, markiere sie als **Fehlalarm**. Die Regeln des [WordPress-Profils](Application-profiles.md) verhindern, dass nginx in diesem Ordner PHP ausführt, egal was darin liegt.

Der [Echtzeit-Scan](#real-time-scan) macht diese Prüfung nicht; das übernimmt der nächste Scan der Site.

### Nicht mehr vorhandene Dateien {#files-that-are-gone}

Eine auffällige Datei, die bei einem späteren Scan fehlt, wird als nicht mehr da geführt; **Nicht mehr vorhandene Dateien zeigen** zeigt auch diese.

Meldet ein Scan Dateien, die er vorher nicht gemeldet hatte, bekommen Admins eine E-Mail (siehe [E-Mail-Benachrichtigungen](Email-notifications.md)).

Die Seite **Zustand** listet jede Site mit offenen Funden und warnt, wenn die Signaturen älter als drei Tage sind: Dann kann freshclam sie nicht mehr aktualisieren.

Mehrere Dateien lassen sich auf einmal in Quarantäne verschieben, durch ihre Originale ersetzen oder als Fehlalarm markieren: siehe [Massenaktionen](Bulk-actions.md).

## Kommandozeile und API {#command-line-and-api}

Alles auf dieser Seite gibt es auch in der API und auf der [Kommandozeile](Command-line.md):

```sh
hostashi api malware get-scan
hostashi api malware set-scan on=true
hostashi api malware set-scan realtime=true
hostashi api malware start-site-scan blog
hostashi api malware start-site-scan blog paths=htdocs/wp-content/uploads
hostashi api malware get-site-scan blog
hostashi api malware quarantine-site-finding blog 21
hostashi api malware replace-site-finding blog 22
```

Tokens brauchen den Scope `malware:read` zum Lesen, `malware:write` zum Prüfen und für Aktionen an Funden und `malware.engine:write`, um ClamAV ein- oder auszuschalten.
