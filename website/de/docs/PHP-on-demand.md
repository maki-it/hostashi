---
tags:
  - PHP
  - Leistung
source_hash: ed790d9ebb7b
---

# PHP bei Bedarf

**Für:** Admins; den Schalter pro Site alle, die die Site ändern dürfen.
{ .hs-for }

Jede PHP-Site hat ihren eigenen PHP-FPM-Prozess. Er braucht etwa 12 MB Arbeitsspeicher, auch wenn niemand die Site besucht. Auf einem Server mit vielen ruhigen Sites geht der meiste Arbeitsspeicher an diese ruhenden Prozesse. Mit **PHP bei Bedarf** startet das PHP einer Site bei der ersten Anfrage und stoppt nach 15 Minuten ohne Anfragen wieder ([ADR-0085](https://github.com/maki-it/hostashi/blob/main/docs/adr/0085-php-pools-on-demand.md)).

Die Einstellung ist standardmäßig aus.

## Einschalten {#switch-it-on}

1. Geh zu **Server → Runtimes › PHP**.
2. Schalte **PHP bei Bedarf starten** ein.

![Der Schalter unter Runtimes › PHP](images/php-on-demand.png)

Hostashi stellt das PHP jeder Site um, die der Server-Einstellung folgt, etwa eine Sekunde pro Site. Schaltest du es wieder aus, startet ihr PHP und läuft dauerhaft.

## Was sich für eine Site ändert {#what-changes-for-a-site}

- Die erste Anfrage nach einer ruhigen Phase dauert länger: etwa 0,1 Sekunden bei kleinen Skripten, etwa 0,1 bis 0,5 Sekunden bei Anwendungen wie WordPress, weil PHP startet und seinen Code-Cache neu füllt. Spätere Anfragen sind so schnell wie vorher.
- Sessions bleiben: Sie liegen im eigenen Ordner der Site, nicht in den temporären Dateien von PHP, Besucher bleiben also angemeldet.
- Ein Uptime-Monitor, der die Site alle paar Minuten abruft, hält sie wach.
- Eine Änderung einer PHP-Einstellung oder -Version weckt eine schlafende Site nicht. Sie nutzt die neuen Werte bei ihrem nächsten Start.

Eine Site gilt als ruhend, wenn sie 15 Minuten lang keinen PHP-Worker hatte und fast keine CPU genutzt hat. Meldet systemd keine der beiden Zahlen, stoppt Hostashi sie nie.

## Pro Site wählen {#choose-per-site}

Jede Site kann die Einstellung des Servers übersteuern. Öffne die Site, geh zu **App › PHP** und wähle unter **PHP bei Bedarf**:

- **Wie für den Server eingestellt**: der Standard, folgt **Server → Runtimes › PHP**. Die Auswahl nennt, was der Server gerade macht.
- **Bei Bedarf starten, im Leerlauf stoppen**: Das PHP dieser Site startet bei Bedarf, auch wenn die Server-Einstellung aus ist. Damit lässt du nur ein paar ruhige Sites schlafen.
- **Dauerhaft laufen lassen**: Das PHP dieser Site läuft immer, auch wenn die Server-Einstellung an ist, zum Beispiel für einen Shop oder eine API, bei der jede Anfrage schnell sein soll.

![Der Tab PHP einer Site mit ihrem PHP-Modus](images/site-php-mode.png)

## Seite Dienste {#services-page}

Das PHP einer schlafenden Site erscheint auf der [Seite Dienste](Services-and-dashboard.md#services) als **Ruht**, nicht als gestoppt oder fehlgeschlagen, und nutzt auf der Seite [Site-Nutzung](Site-usage.md) 0 MB. Seine Starts nach einer ruhigen Phase stehen nicht als Dienst-Ereignisse in der Liste. Schlägt der Socket fehl, der auf Anfragen wartet, erscheint PHP als fehlgeschlagen, und die übliche Dienst-E-Mail geht raus.

## Arbeitsspeicher {#memory}

Gemessen auf einem Testserver mit 250 ruhenden PHP-Sites: 4,2 GB mit dauerhaft laufendem PHP, 1,1 GB mit PHP bei Bedarf. Wie viel ein echter Server spart, hängt davon ab, wie viele Sites innerhalb von 15 Minuten Besucher bekommen.
