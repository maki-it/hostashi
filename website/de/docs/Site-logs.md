---
tags:
  - Logs
  - Fehlersuche
source_hash: 0f0279a0dcd9
---

# Site-Logs

**Für:** Admins und Manager für jede Site, Benutzer für ihre eigenen Sites.
{ .hs-for }

Jede Site hat drei Logs: das **Zugriffslog** mit jeder Anfrage, das **Webserver-Fehlerlog** von nginx und das **PHP-Fehlerlog** des PHP der Site. Eine PHP-Site hat außerdem das Log **WordPress-Installation**: die Ausgabe von WP-CLI bei der letzten [WordPress-Installation](WordPress.md#install-wordpress) aus dem Panel, leer, wenn es keine gab. Du kannst sie im Panel lesen und neue Zeilen verfolgen, sobald sie ankommen.

## Ein Log lesen und verfolgen {#read-and-follow-a-log}

1. Öffne die Site und wähle den Tab **Betrieb › Logs**.
2. Wähle **Zugriffe**, **Webserver-Fehler**, **PHP-Fehler** oder **WordPress-Installation** und wie viele der letzten Zeilen gezeigt werden (100 bis 1000).
3. Solange **Live** einen grünen Punkt zeigt, erscheinen alle 2 Sekunden neue Zeilen. **Pausieren** hält das an, **Folgen** startet es wieder. Die Ansicht fragt nur nach neuen Zeilen, solange der Browser-Tab sichtbar ist.
4. **Filter** zeigt nur die Zeilen, die jedes eingegebene Wort enthalten, zum Beispiel `404 wp-login`. Groß- und Kleinschreibung spielt keine Rolle.
5. Mit **Automatisch scrollen** bleibt die Ansicht bei der neuesten Zeile. Scroll nach oben, um ältere Zeilen zu lesen; die Ansicht bleibt dann stehen, bis du wieder ganz nach unten scrollst.

**Herunterladen** speichert die gezeigten Zeilen, mit angewendetem Filter, als Textdatei.

Zeilen mit einem Fehler, etwa einem 5xx-Status oder einem fatalen PHP-Fehler, sind rot. Warnungen und 4xx-Status sind orange. Rotiert der Server ein Log nachts, markiert die Ansicht die Stelle und macht mit der neuen Datei weiter.

Eine Zeile über 4 KiB wird abgeschnitten und endet mit `…`. Steuerzeichen und ungültiges UTF-8 erscheinen als `�`.

## Wie lange Logs aufbewahrt werden {#how-long-logs-are-kept}

Logs werden täglich rotiert und nach einer Anzahl Tage gelöscht, **standardmäßig 7**. Ein Admin stellt das auf der Seite **System** im Tab **Logs & Virenscan** unter **Aufbewahrung der Logs** ein, von 1 bis 365 Tagen. Der Wert gilt für jede Site auf dem Server und für die nginx-Logs von Anfragen, die zu keiner Site passen. Richte ihn danach, was deine Datenschutzerklärung und deine Auftragsverarbeitungsverträge zusagen, denn das Zugriffslog enthält die IP-Adressen der Besucher.

Eine kürzere Zeit löscht ältere Logs bei der nächsten täglichen Rotation. Die eigenen Logs des Panels und das Systemjournal folgen den Einstellungen der Distribution.

## Dateien {#files}

Die Logs gehören root, ein Site-Benutzer kann sie also über SFTP oder SSH weder lesen noch ändern. Das Panel liest sie über den Agent. Die Pfade stehen unter [Ports und Dateien](Ports-and-files.md).

## API {#api}

- `GET /api/v1/sites/{name}/logs/{kind}` mit `kind` gleich `access`, `error`, `php`, `app` oder `wordpress` und `lines` (1 bis 1000, Standard 200). Die Antwort enthält `lines` und einen `cursor`.
- Dieselbe Adresse mit `cursor` gleich dem Cursor der letzten Antwort liefert die Zeilen, die danach kamen. `rotated` ist true, wenn das Log zwischendurch rotiert wurde. `more` ist true, wenn sofort weitere Zeilen abzuholen sind.
- API-Tokens brauchen den Scope `logs:read`.
- `GET` und `PUT /api/v1/settings/logs` mit `{"days": 14}` lesen und setzen die Aufbewahrung. Das können nur Admins, in einer Browser-Sitzung.
