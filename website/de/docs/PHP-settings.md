---
tags:
  - PHP
  - Leistung
source_hash: 59fac5c97274
---

# PHP-Einstellungen

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Jede Site betreibt ihr eigenes PHP. Im Tab **App › PHP** der Site wählst du die PHP-Version und setzt die gängigsten PHP-Einstellungen, etwa das Speicherlimit, den größten Upload und die Zeitzone. Nur die zwölf Einstellungen unten lassen sich setzen. Einstellungen, die Sites voneinander trennen, etwa `open_basedir` oder `disable_functions`, bleiben fest.

## Eine Einstellung ändern {#change-a-setting}

1. Öffne die Site und geh zum Tab **App › PHP**.
2. Füll unter **PHP-Einstellungen** die Felder aus, die du ändern willst. Ein leeres Feld nutzt den grau angezeigten Standard von Hostashi.
3. Klick auf **PHP-Einstellungen speichern**. PHP und nginx nutzen die neuen Werte sofort.

**Alles auf Standard zurücksetzen** leert jedes Feld. Um eine einzelne Einstellung zurückzusetzen, leere ihr Feld (oder wähle *Standard* in einer Liste) und speichere.

## Die Einstellungen {#the-settings}

| Feld | PHP-Einstellung | Bereich | Standard |
|------|-----------------|---------|----------|
| Speicherlimit | `memory_limit` | 32 bis 4096 MiB | 256 MiB |
| Größter Upload | `upload_max_filesize` | 1 bis 2048 MiB | 64 MiB |
| Größte Anfrage | `post_max_size` | 1 bis 2048 MiB, mindestens der größte Upload | 64 MiB |
| Ausführungszeit | `max_execution_time` | 10 bis 3600 s | 60 s |
| Eingabezeit | `max_input_time` | 10 bis 3600 s | 60 s |
| Eingabevariablen | `max_input_vars` | 1000 bis 100000 | 3000 |
| Dateien pro Anfrage | `max_file_uploads` | 1 bis 500 | 20 |
| Zeitzone | `date.timezone` | ein Name wie `Europe/Berlin` | UTC |
| Fehlerberichte | `error_reporting` | production, development, nur Fehler | production |
| Fehler in Seiten anzeigen | `display_errors` | an, aus | aus |
| Session-Dauer | `session.gc_maxlifetime` | 60 s bis 30 Tage | 1440 s |
| Short Open Tag | `short_open_tag` | an, aus | aus |

Erhöhst du nur den größten Upload, zieht die größte Anfrage mit.

## Was eine Site trotzdem begrenzt {#what-still-limits-a-site}

Die Werte sind Standardwerte für die Site. Die eigene `.user.ini` der Site oder `ini_set()` in ihrem Code kann sie trotzdem ändern, wie bei den meisten Hostern; viele Plugins verlassen sich darauf. Die Grenzen des Servers bleiben bestehen:

- nginx nimmt keine Anfrage an, die größer als **Größte Anfrage** ist, und wartet nicht länger auf PHP als **Ausführungszeit** plus 10 Sekunden (mindestens 60 Sekunden). Ein höherer Wert in `.user.ini` kommt an nginx nicht vorbei.
- Das Speicherlimit der Site (im Tab **Betrieb › Limits**) deckelt alle ihre PHP-Prozesse zusammen, egal was `memory_limit` sagt. Das Formular warnt, wenn `memory_limit` mal die PHP-Worker der Site mehr als dieses Limit ist. Es speichert trotzdem: Selten brauchen alle Worker gleichzeitig ihr Maximum.

Ein Server-Snippet im Tab **Betrieb › nginx**, das selbst `client_max_body_size` oder `fastcgi_read_timeout` setzt, gewinnt gegen diese Werte.

## PHP-Erweiterungen {#php-extensions}

Jede PHP-Version auf dem Server hat dieselben Erweiterungen: `mysqli` und `pdo_mysql`, `curl`, `gd`, `imagick`, `mbstring`, `xml`, `zip`, `intl`, `bcmath`, `soap`, `gmp`, `redis` (für den [Objekt-Cache](Object-cache.md)), `opcache`, `exif`, `fileinfo` und `sodium`. Erweiterungen lassen sich nicht pro Site hinzufügen oder entfernen.

Für die zusätzlichen PHP-Versionen kommen `imagick` und `redis` von sury.org. sury.org baut sie erst einige Zeit nach einer neuen PHP-Version. Bis dahin laufen Sites auf dieser Version ohne sie.

### Imagick {#imagick}

Imagick nutzt ImageMagick, das von Besuchern hochgeladene Bilder liest. ImageMagick hatte schon viele Sicherheitslücken, deshalb beschränkt Hostashi es auf die Bildformate des Webs:

- **Erlaubt:** JPEG, PNG, GIF, WebP, AVIF und HEIC/HEIF.
- **Gesperrt:** SVG, PDF, PostScript/EPS, MVG, MSL, Text und alle anderen Formate. ImageMagick darf keine anderen Programme wie Ghostscript starten.
- **Grenzen pro PHP-Prozess:** 256 MiB Speicher, 1 GiB temporärer Plattenplatz, 128 Megapixel und 16.000 Pixel pro Seite. Die Limits der Site gelten zusätzlich.

Ein Plugin, das über Imagick ein gesperrtes Format will, etwa PDF-Vorschaubilder oder SVG, bekommt einen Fehler. WordPress nimmt dann GD oder lässt den Schritt aus. Die Richtlinie liegt in `/usr/share/ImageMagick-7/policy.xml`. Der Installer schreibt sie bei jedem Lauf neu, lokale Änderungen bleiben also nicht.

## Sites von CloudPanel {#sites-from-cloudpanel}

Der Import übernimmt diese Einstellungen aus dem PHP-FPM-Pool der alten Site. Werte außerhalb der Bereiche oben werden auf den nächsten erlaubten Wert gesetzt, zum Beispiel wird `memory_limit = -1` zu 4096 MiB. Der Plan listet jeden geänderten Wert und jede Pool-Einstellung, die nicht übernommen wird, und sagt, wenn `client_max_body_size` im alten Vhost von der neuen größten Anfrage abweicht.
