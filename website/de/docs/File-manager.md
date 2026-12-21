---
tags:
  - Dateien
source_hash: c0282c2dd45d
---

# Dateimanager

Jede Site hat einen Tab **Dateien › Dateimanager** zwischen „Domains & HTTPS“ und „PHP“. Er zeigt das Home-Verzeichnis der Site (`/home/<site>`); das Web-Root ist `htdocs`.

## Was du tun kannst {#what-you-can-do}

- Ordner durchsuchen. Der Ordner ist Teil der Adresse, deshalb funktionieren der Zurück-Button des Browsers und Lesezeichen.
- Dateien und ganze Ordner mit **Hochladen** hochladen oder sie auf die Tabelle ziehen. Große Dateien gehen in Teilen zu 8 MiB hoch; eine abgerissene Verbindung macht dort weiter.
- Eine Datei herunterladen, oder einen Ordner oder eine Auswahl als ZIP.
- Mit **Neu** Ordner und leere Dateien anlegen. Einen Eintrag über sein Menü **⋯** umbenennen, verschieben, kopieren, seine Rechte ändern und löschen, oder mehrere auf einmal, indem du sie anhakst; Umbenennen geht direkt in der Zeile. **Kopieren** fragt nach dem Pfad der Kopie, Ordner und Name in einem, so wird aus `config.sample.php` in einem Schritt `config.php`. Fehlende Ordner werden angelegt; mehrere Einträge auf einmal kommen in einen Ordner und behalten ihre Namen. Eine vorhandene Datei wird nie ersetzt.
- Eine Auswahl auf Viren scannen, solange der [Virenscan](Virus-scan.md#scan-some-files-or-folders) an ist.
- Die Rechte ändern (zum Beispiel `644` oder `755`). setuid, setgid und das Sticky-Bit lassen sich nicht setzen.
- Ein ZIP in einen Ordner entpacken. Vorhandene Dateien bleiben erhalten, es sei denn, du wählst, sie zu ersetzen.
- Bilder bis 20 MiB ansehen: Klick auf den Namen einer PNG-, JPEG-, GIF-, WebP-, AVIF-, BMP-, ICO- oder SVG-Datei, um sie mit ihrer Größe in Pixeln zu sehen. Der Typ wird aus dem Inhalt der Datei gelesen, nicht aus ihrem Namen. SVG-Dateien werden nur als Bild gezeigt, Skripte darin laufen also nicht; zum Ändern ihres Codes öffnest du sie mit „Bearbeiten“ im Menü der Zeile. Jede Vorschau zählt im Audit-Log als Download.
- Textdateien bis 1 MiB bearbeiten: Klick auf den Namen der Datei, um sie im Code-Editor zu öffnen, mit Syntaxhervorhebung, Suchen und Ersetzen (die Lupe oder Strg+F), einem Vollbild-Schalter und Speichern mit Strg+S. Eine Datei, die für den Editor zu groß ist, wird beim Klick auf ihren Namen heruntergeladen. Hat jemand die Datei geändert, seit du sie geöffnet hast, wird das Speichern abgelehnt, statt seine Änderung zu überschreiben.

![Die Vorschau eines PNG-Bilds mit Typ, Größe in Pixeln und Dateigröße](images/files-image-preview.png)

Löschen fragt einmal nach und listet, was es löscht. Es gibt keinen Papierkorb; der Weg zurück sind Backups.

## Grenzen {#limits}

| Was | Grenze |
|-----|--------|
| angezeigte Einträge in einem Ordner | 20.000 (für mehr SFTP nehmen) |
| Dateigröße im Editor | 1 MiB, UTF-8-Text |
| Dateigröße in der Bildvorschau | 20 MiB |
| ZIP entpacken | 100.000 Einträge und 10 GiB entpackt |
| Ordner- und Dateinamen | 255 Byte |

Symlinks werden mit ihrem Ziel angezeigt, aber nie verfolgt: Du kannst über sie nichts öffnen, herunterladen oder bearbeiten. Nimm dafür SFTP.

## Wer ihn nutzen kann {#who-can-use-it}

Der Dateimanager braucht die Berechtigungen `files:read` (durchsuchen, herunterladen) und `files:write` (alles, was Dateien ändert). Admins und Manager haben beide für jede Site; ein Benutzer hat sie für die ihm zugewiesenen Sites. API-Tokens bekommen sie nur, wenn du sie auswählst. Jede Änderung und jeder Download landet im Audit-Log.

## Wie es funktioniert {#how-it-works}

Das Panel fasst die Dateien der Site nie selbst an. Es spricht mit einem kleinen Helfer, `hostashi-files@<site>.service`, den systemd startet, wenn der Tab genutzt wird. Der Helfer läuft als Linux-Benutzer der Site, innerhalb der Ressourcenlimits der Site, ohne Netzwerk und ohne Zugriff außerhalb des Home-Verzeichnisses. Er stoppt 5 Minuten nach der letzten Anfrage. Dateien, die er schreibt, gehören dem Benutzer der Site, genau wie bei SFTP.

`hostashi doctor` prüft, dass die Units des Helfers installiert sind, kein Helfer als root läuft und keiner länger als einen Tag gelaufen ist.

Um alle Dateien einer Site auf einmal ihrem Benutzer zurückzugeben und ihre Rechte zurückzusetzen, nimm [Dateirechte zurücksetzen](Reset-file-permissions.md) unter dem Dateimanager.
