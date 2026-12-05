---
tags:
  - Sites
  - Dateien
source_hash: 82c08678c3d7
---

# Site in einen anderen Pool umziehen

**Für:** Panel-Admins.
{ .hs-for }

Das Home-Verzeichnis einer Site liegt auf einem [Storage-Pool](Command-line.md#storage-pools). **Auf anderen Pool umziehen** verschiebt es auf einen anderen Pool, zum Beispiel wenn eine Site für ihr Volume zu groß geworden ist. Die Site behält ihren Namen, ihre Domains und ihre Einstellungen. Ihre Datenbanken bleiben im eigenen Verzeichnis von MariaDB und ziehen nicht mit um.

Du findest es im Menü **Aktionen** im Kopf der Site (**Auf anderen Pool umziehen …**), das die Karte in der Übersicht der Site öffnet. Nur Admins sehen es, weil ein Umzug Platz auf einem anderen Volume belegt und die Site kurz stoppt.

![Die Karte Auf einen anderen Storage-Pool umziehen mit Ziel-Pool und Bestätigung](images/site-move.png)

## So funktioniert es {#how-it-works}

1. Wähle **Aktionen → Auf anderen Pool umziehen …**, wähle den Ziel-Pool und tipp zur Bestätigung den Namen der Site ein. Klick dann auf **Nach <pool> umziehen**.
2. **Kopieren:** Die Dateien werden auf den neuen Pool kopiert, während die Site weiterläuft. Hardlinks, Dateirechte, Eigentümer, ACLs und erweiterte Attribute bleiben erhalten.
3. **Letzter Durchgang:** Die Site wird gestoppt und zeigt ihre Wartungsseite. PHP, die App, Cron-Jobs, SSH- und SFTP-Anmeldungen und der Dateimanager stoppen. Ein zweiter Durchgang kopiert nur, was sich seit dem ersten geändert hat; das dauert meist Sekunden bis Minuten.
4. **Umschalten:** Die neue Kopie wird zum Home-Verzeichnis der Site, und ihr Speicherlimit zieht mit.
5. **Starten:** Die Site startet auf dem neuen Pool wieder, ihre Wartungsseite ist aus.

![Ein laufender Umzug im letzten Durchgang](images/site-move-status.png)

Die Übersicht der Site zeigt die Schritte und wie weit der Umzug ist. Es zieht immer nur eine Site gleichzeitig um. Während ein Umzug läuft, werden Deploys, Virenscans, WordPress-Aktionen, Kopien der Site, Rechte-Resets und der Dateimanager abgelehnt, bis er fertig ist. Ein Umzug startet nicht, solange eine Kopie, ein Deploy oder ein Scan der Site läuft.

**Umzug abbrechen** stoppt den Umzug vor dem Umschalten; die Site bleibt auf ihrem alten Pool, und die neue Kopie wird gelöscht. Nach dem Umschalten lässt sich ein Umzug nicht mehr abbrechen.

Schlägt ein Schritt vor dem Umschalten fehl, bleibt die Site auf ihrem alten Pool. Schlägt er nach dem Umschalten fehl, zieht Hostashi die Site auf ihren alten Pool zurück. In beiden Fällen startet die Site wieder, und das Panel schickt eine [E-Mail-Benachrichtigung](Email-notifications.md) *Speicherplatz*.

## Speicherlimits {#disk-limits}

Ein Pool mit Quota `enforced` behält das Speicherlimit der Site. Ein Pool ohne Quota kann es nicht durchsetzen: Der Umzug fragt dann noch einmal nach, und mit **Trotzdem umziehen** zieht die Site ohne ihr Limit um. Das Limit gilt wieder, wenn die Site auf einen Pool zurückzieht, der es durchsetzt. Siehe [Limits](Limits.md).

## Die alten Dateien {#the-old-files}

Nach dem Umzug bleibt das alte Home-Verzeichnis 7 Tage auf dem alten Pool liegen, unter `.hostashi-moved/<site>-<Zeit des Umzugs>` im Ordner des Pools, falls etwas fehlt. Danach löscht Hostashi es.

**Server → Storage-Pools** listet diese alten Dateien unter **Alte Dateien nach Umzügen**, mit dem Datum, an dem sie gelöscht werden. **Löschen …** löscht sie früher, sobald die Site auf ihrem neuen Pool funktioniert; tipp zur Bestätigung den Namen der Site ein.

![Die alten Dateien nach Umzügen auf der Seite Storage-Pools](images/pools-moved.png)

## Kommandozeile und API {#command-line-and-api}

```bash
hostashi site move -wait shop vol2
```

`-wait` verfolgt den Umzug bis zum Ende, `-allow-no-quota` bestätigt einen Pool ohne Quota. Siehe [Kommandozeile](Command-line.md). Die API hat `POST /api/v1/sites/{name}/move`, `GET /api/v1/sites/{name}/move` und `POST /api/v1/sites/{name}/move/cancel`, dazu `GET /api/v1/pools/moved` und `DELETE /api/v1/pools/{name}/moved/{entry}` für die alten Dateien. Ein API-Token braucht den Scope `system:write`, um eine Site umzuziehen.
