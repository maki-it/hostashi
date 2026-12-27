---
tags:
  - Sites
  - Automatisierung
source_hash: 4fa4d3350c4a
---

# Cron-Jobs

**Für:** alle, die eine Site öffnen können, auch Benutzer.
{ .hs-for }

Ein Cron-Job führt einen Befehl nach Zeitplan aus, als Linux-Benutzer der Site, innerhalb der Limits der Site. Öffne den Tab **App › Cron** der Site.

## Cron-Job hinzufügen {#add-a-cron-job}

| Feld | Bedeutung |
|------|-----------|
| **Zeitplan** | fünf Cron-Felder (Minute, Stunde, Tag des Monats, Monat, Wochentag), zum Beispiel `*/15 * * * *` für alle 15 Minuten, oder `@hourly`, `@daily`, `@weekly`, `@monthly` |
| **Befehl** | eine Zeile, von der Shell im Home-Verzeichnis der Site ausgeführt, zum Beispiel `php htdocs/wp-cron.php` |
| **Zeitlimit in Minuten** | der Job wird gestoppt, wenn er länger läuft |
| **Priorität (nice)** | 0 bis 19; höhere Zahlen lassen der Site selbst mehr CPU |

Die Liste zeigt den letzten und den nächsten Lauf jedes Jobs und wie der letzte Lauf geendet hat.

Ein Job mit der Markierung **WordPress** ist der, den das Panel für die geplanten Ereignisse einer WordPress-Site pflegt. Er lässt sich hier ausführen und pausieren; ein- und ausschalten tust du ihn im Tab **WordPress** der Site, siehe [Geplante Ereignisse](WordPress.md#scheduled-events-a-cron-job-instead-of-wp-cron). Ein Job mit der Markierung **TYPO3** führt genauso den Scheduler einer TYPO3-Site aus, siehe [TYPO3](TYPO3.md#run-the-scheduler).

## Ausgabe eines Laufs ansehen {#see-the-output-of-a-run}

Klick auf das Ergebnis unter **Letzter Lauf** oder wähle **Mehr → Ausgabe anzeigen**. Du siehst, was der Befehl bei seinem letzten Lauf auf die Standardausgabe und die Standardfehlerausgabe geschrieben hat: höchstens die letzten 200 Zeilen, solange das Systemjournal des Servers sie behält. **Kopieren** kopiert den Text. Alle, die die Cron-Jobs der Site sehen können, sehen auch ihre Ausgabe, lass einen Job also keine Passwörter ausgeben.

Neben der Ausgabe listet **Letzte Läufe** bis zu den letzten 10 Läufen mit Start, Ergebnis und Dauer. Klick auf einen, um zu sehen, was dieser Lauf geschrieben hat. Wie weit die Liste zurückreicht, hängt davon ab, wie lange das Systemjournal Einträge behält.

![Die Ausgabe eines fehlgeschlagenen Cron-Jobs unter seiner Zeile, mit seinen letzten Läufen](images/site-cron-output.png)

Auf der Kommandozeile: `hostashi api cron list-job-runs SITE ID` listet die Läufe, und `hostashi api cron get-job-output SITE ID run=RUN` zeigt die Ausgabe eines Laufs; ohne `run=` ist es der letzte Lauf.

## Ausführen, pausieren und löschen {#run-pause-and-delete}

- **Ausführen** startet einen Job sofort; sein Ergebnis erscheint unter **Letzter Lauf**.
- **Mehr → Ändern** öffnet das Formular des Jobs.
- **Mehr → Pausieren** behält den Job, hält aber seinen Zeitplan an. Er läuft dann nur noch, wenn er von Hand gestartet wird.
- **Mehr → Löschen** entfernt ihn.

Solange eine Site deaktiviert ist, laufen ihre Cron-Jobs nicht.

Mehrere Jobs lassen sich auf einmal pausieren, fortsetzen oder löschen: siehe [Massenaktionen](Bulk-actions.md).

## Tipps {#tips}

- Nimm den vollständigen Pfad unterhalb des Home-Verzeichnisses oder einen Pfad relativ dazu; der Job startet im Home-Verzeichnis.
- Schalte bei WordPress den eingebauten Cron aus (`define('DISABLE_WP_CRON', true);`) und führ stattdessen alle 5 bis 15 Minuten `php htdocs/wp-cron.php` aus.
