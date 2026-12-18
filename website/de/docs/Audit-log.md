---
tags:
  - Sicherheit
  - Logs
source_hash: 7b02102839c7
---

# Audit-Log

**Für:** Admins. Manager und Benutzer sehen das Audit-Log nicht.
{ .hs-for }

Hostashi schreibt jede Änderung im Panel oder über die API in ein Audit-Log: wer es war, wann, was es war und was es betraf. Fehlgeschlagene Anmeldungen und abgelehnte API-Tokens stehen ebenfalls darin. Einträge lassen sich weder ändern noch löschen, nicht einmal von einem Admin.

## Log ansehen {#view-the-log}

1. Öffne **Audit-Log** im Verwaltungsteil des Menüs.
2. Die neuesten Einträge kommen zuerst, nach Tagen gruppiert: **Heute**, **Gestern**, dann das Datum. **Ältere Einträge zeigen** lädt die nächsten 50.
3. Grenz die Liste mit den Filtern über der Tabelle ein:
   - **Aktion**: eine Aktion, etwa *Site angelegt*, oder eine ganze Gruppe, etwa *Alle: Sites*.
   - **Konto**: der genaue Benutzername. Ein inzwischen gelöschtes Konto behält seinen Namen im Log und zeigt *(gelöscht)*.
   - **Ziel**: ein Teil dessen, was die Aktion betraf, meist ein Site-, Datenbank- oder Kontoname.
   - **IP-Adresse**: die genaue Adresse, von der die Änderung kam.
   - **Gemacht über**: alle Einträge, **Nur API-Tokens** oder **Nur KI-Assistenten (MCP)**.
   - **Von** und **Bis**: Tage in der Zeitzone deines Browsers, beide eingeschlossen.

   Ein Klick auf Konto, Ziel, Aktionscode oder Adresse in einer Zeile setzt diesen Filter ebenfalls. **Filter zurücksetzen** leert alle.

Die Filter sind Teil der Adresse, du kannst eine gefilterte Ansicht also als Lesezeichen speichern oder teilen.

![Das Audit-Log mit Einträgen nach Tagen gruppiert](images/audit-log.png)

Jede Zeile hat vier Spalten:

- **Zeit**: die Uhrzeit. Fährst du darüber, siehst du das volle Datum und wie lange es her ist.
- **Ereignis**: was passiert ist, in Worten, darunter das Ziel und der Code der Aktion, etwa `site.pagecache.purge`. Export und API verwenden den Code. Eine fehlgeschlagene Anmeldung, ein abgewiesenes API-Token und eine fehlgeschlagene Dienstaktion sind rot mit **Fehlgeschlagen** markiert.
- **Von**: das Konto, das benutzte [API-Token](API-tokens.md) oder der [KI-Assistent](AI-assistants.md) und die IP-Adresse des Browsers oder API-Clients. Der Kopierknopf neben der Adresse kopiert sie vollständig. Ein Eintrag ohne Konto zeigt stattdessen, woher er kam: **Git-Webhook**, **Zeitplan**, **Nicht angemeldet** (etwa bei einer fehlgeschlagenen Anmeldung) oder **Hostashi** (Arbeit, die das Panel selbst erledigt, ohne Adresse).
- **Details**: was das Panel mit der Aktion vermerkt hat. Bei einer Änderung listet sie jedes geänderte Feld, mit dem alten Wert durchgestrichen und dem neuen daneben. Passwörter, Schlüssel und Cron-Befehle erscheinen nie: Das Log sagt nur, dass sie sich geändert haben.

Gleiche Einträge direkt hintereinander, etwa eine Datei, die zwölfmal heruntergeladen wurde, stehen in einer Zeile mit der Anzahl und dem Zeitraum. Ein Klick auf die Anzahl zeigt jeden Eintrag auf die Sekunde, **Zuklappen** schließt sie wieder. Der Export enthält immer jeden Eintrag.

Ein Eintrag aus einer Sammelaktion in einer Liste zeigt **Sammelaktion**; ein Klick darauf zeigt nur die Einträge dieses Laufs.

In Export und API hat eine Änderung mit einem API-Token `via: token` in den Details, mit dem Namen des Tokens (`apiToken`) und seiner Nummer (`apiTokenId`). Eine Änderung durch einen KI-Assistenten hat `via: mcp` und den Namen des Werkzeugs (`tool`). Ein Eintrag ohne `via` kam aus dem Panel im Browser oder vom Panel selbst. Einträge aus der Zeit, bevor Hostashi Tokens vermerkt hat, haben ebenfalls kein `via`.

Leert das Hostashi-Plugin für WordPress den Seiten-Cache selbst, entsteht kein Eintrag: Das läuft über kein Konto.

## Export {#export}

**CSV** und **JSON** oben rechts laden das Log mit den gesetzten Filtern herunter, ältester Eintrag zuerst, samt IP-Adresse und Änderungen jedes Eintrags. CSV öffnet sich in einer Tabellenkalkulation; JSON passt für Skripte. Jeder Export wird selbst ins Log geschrieben, mit Format und Filtern.

In der CSV-Datei bekommt eine Zelle, die mit `=`, `+`, `-` oder `@` beginnt, ein führendes `'`, damit eine Tabellenkalkulation einen präparierten Benutzernamen nicht als Formel ausführt.

## API {#api}

Dieselben Daten gibt es für API-Tokens mit dem Scope `audit:read`, nur für Admins:

- `GET /api/v1/audit` mit den optionalen Query-Werten `action`, `actor`, `target`, `ip`, `via` (`token` oder `mcp`), `since`, `until` (RFC 3339), `limit` (1 bis 200) und `before` (der Wert `next` der vorigen Seite).
- `GET /api/v1/audit/actions` listet jede Aktion im Log.
- `GET /api/v1/audit/export?format=csv` oder `format=json` mit denselben Filtern.
