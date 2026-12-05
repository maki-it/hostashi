---
tags:
  - Sicherheit
  - Logs
source_hash: e5d7765cc674
---

# Audit-Log

**Für:** Admins. Manager und Benutzer sehen das Audit-Log nicht.
{ .hs-for }

Hostashi schreibt jede Änderung im Panel oder über die API in ein Audit-Log: wer es war, wann, was es war und was es betraf. Fehlgeschlagene Anmeldungen und abgelehnte API-Tokens stehen ebenfalls darin. Einträge lassen sich weder ändern noch löschen, nicht einmal von einem Admin.

## Log ansehen {#view-the-log}

1. Öffne **Audit-Log** im Verwaltungsteil des Menüs.
2. Die neuesten Einträge kommen zuerst. **Ältere Einträge zeigen** lädt die nächsten 50.
3. Grenz die Liste mit den Filtern über der Tabelle ein:
   - **Aktion**: eine Aktion, etwa `site.create`, oder eine ganze Gruppe, etwa `site.* (alle)`.
   - **Konto**: der genaue Benutzername. Ein inzwischen gelöschtes Konto behält seinen Namen im Log und zeigt *(gelöscht)*.
   - **Ziel**: ein Teil dessen, was die Aktion betraf, meist ein Site-, Datenbank- oder Kontoname.
   - **IP-Adresse**: die genaue Adresse, von der die Änderung kam.
   - **Von** und **Bis**: Tage in der Zeitzone deines Browsers, beide eingeschlossen.

Die Filter sind Teil der Adresse, du kannst eine gefilterte Ansicht also als Lesezeichen speichern oder teilen.

Die Spalte **IP-Adresse** zeigt die Adresse des Browsers oder API-Clients, der die Änderung gemacht hat. Arbeit, die das Panel selbst erledigt, etwa geplante Aufgaben, hat keine Adresse.

Die Spalte **Details** zeigt, was das Panel mit der Aktion vermerkt hat. Bei einer Änderung listet sie jedes geänderte Feld, mit dem alten Wert durchgestrichen und dem neuen daneben. Passwörter, Schlüssel und Cron-Befehle erscheinen nie: Das Log sagt nur, dass sie sich geändert haben.

## Export {#export}

**CSV** und **JSON** oben rechts laden das Log mit den gesetzten Filtern herunter, ältester Eintrag zuerst, samt IP-Adresse und Änderungen jedes Eintrags. CSV öffnet sich in einer Tabellenkalkulation; JSON passt für Skripte. Jeder Export wird selbst ins Log geschrieben, mit Format und Filtern.

In der CSV-Datei bekommt eine Zelle, die mit `=`, `+`, `-` oder `@` beginnt, ein führendes `'`, damit eine Tabellenkalkulation einen präparierten Benutzernamen nicht als Formel ausführt.

## API {#api}

Dieselben Daten gibt es für API-Tokens mit dem Scope `audit:read`, nur für Admins:

- `GET /api/v1/audit` mit den optionalen Query-Werten `action`, `actor`, `target`, `ip`, `since`, `until` (RFC 3339), `limit` (1 bis 200) und `before` (der Wert `next` der vorigen Seite).
- `GET /api/v1/audit/actions` listet jede Aktion im Log.
- `GET /api/v1/audit/export?format=csv` oder `format=json` mit denselben Filtern.
