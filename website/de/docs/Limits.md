---
tags:
  - Sites
  - Leistung
source_hash: 05d6a2039094
---

# Limits

**Für:** Panel-Admins und Manager setzen Limits; Benutzer können sie sehen.
{ .hs-for }

Jede Site mit Linux-Benutzer hat ihre eigenen Limits, damit eine stark belastete oder kaputte Site die anderen nicht ausbremsen kann. Der Tab **Betrieb › Limits** der Site zeigt sie und was die Site nutzt.

## Was sich begrenzen lässt {#what-can-be-limited}

| Limit | Bedeutung |
|-------|-----------|
| CPU-Kerne | harte Grenze, etwa `2` oder `0.5`. `0` heißt keine harte Grenze: Die Site darf jeden freien Kern nutzen. |
| CPU-Priorität | der Anteil an der CPU, den die Site bekommt, wenn der Server ausgelastet ist |
| Arbeitsspeicher | MiB für PHP, Cron-Jobs und andere Prozesse der Site |
| Prozesse | wie viele Prozesse die Site gleichzeitig laufen lassen darf |
| PHP-Worker | wie viele Anfragen PHP gleichzeitig bearbeitet |
| Speicherplatz und Dateien | Platz und Anzahl der Dateien im Home-Verzeichnis der Site |
| Datenbankgröße | eine Warngröße für die lokalen Datenbanken der Site (sie können darüber hinaus wachsen) |
| Datenbankverbindungen | gleichzeitige Verbindungen, pro Datenbankbenutzer |

Speicherlimits brauchen Projekt-Quota auf dem Dateisystem. Hat der Server keine, sagt der Tab das, und Speicherlimits werden nicht durchgesetzt.

Standardmäßig warnt das Panel, wenn eine Site 80 % eines Speicherlimits belegt hat, und zeigt ab 95 % einen Fehler. Ist es voll, schlägt das Schreiben neuer Dateien fehl. Admins können diese Schwellen unter [System › Panel](System-settings.md#site-disk-warnings) ändern oder die Warnungen ausschalten.

## Vorlagen {#presets}

Eine Vorlage ist ein benannter Satz von Limits. Unter **Hosting → Limit-Vorlagen** legst du sie an und änderst sie.

- Eine neue Site bekommt die **Standard**-Vorlage.
- Im Tab **Betrieb › Limits** einer Site wählst du eine Vorlage oder **Eigene Werte**.
- Eine Vorlage zu ändern, ändert jede Site, die sie nutzt. Eine Site mit eigenen Werten bleibt, wie sie ist.
- Eine Vorlage zu löschen, lässt ihre Werte auf den Sites, die sie nutzten, als eigene Werte stehen.

Vorlagen legen auch fest, ob neue Sites einen [Objekt-Cache](Object-cache.md) und einen Seiten-Cache bekommen.

Siehe auch [Datenbank-Limits](Database-limits.md).
