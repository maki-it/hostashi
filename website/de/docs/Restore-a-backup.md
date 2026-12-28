---
tags:
  - Backups
  - Datenbanken
source_hash: b16aafe028a1
---

# Backup wiederherstellen

**Für:** alle, die die Site ändern dürfen. Backups gelöschter Sites sind für Panel-Admins.
{ .hs-for }

Du kannst eine Sicherung **als Kopie** wiederherstellen, dann ändert sich an der Live-Site nichts, oder die **Live-Site ersetzen**. Hostashi sichert dann zuerst den aktuellen Stand, damit du es rückgängig machen kannst. Wie Backups entstehen, steht unter [Backups](Backups.md).

## Backup auswählen {#choose-a-backup}

Wähle unter **Backups** die Site. Jede Zeile ist ein Backup: die Dateien der Site und ihre Datenbanken aus demselben Lauf. **Größe** zeigt, wie groß sie beim Backup waren; Backups teilen sich unveränderte Daten, zusammen belegen sie im Repository also weit weniger Platz.

Auf der Seite der Site öffnet **Aktionen → Backup wiederherstellen…** dieselbe Liste für diese Site. Der Eintrag erscheint, sobald die Site ein Backup hat.

![Backup wiederherstellen im Aktionsmenü einer Site](images/site-restore-menu.png)

Wähle in einer Zeile **Wiederherstellen**. Hak unter **Was wiederherstellen** die Teile an, die du brauchst: die Dateien, jede Datenbank oder alles; jeder Teil zeigt seine Größe. Wähle dann **Als Kopie** oder **Live-Site ersetzen**.

## Als Kopie {#as-a-copy}

1. Hostashi schreibt die Dateien in einen neuen Ordner `restore-<Zeit>` im Home-Verzeichnis der Site und die Datenbank-Dumps (`<datenbank>.sql`, bei PostgreSQL `.dump`) daneben in `restore-<Zeit>-db`. Ohne die Dateien kommen die Dumps in `restore-<Zeit>`. In der Live-Site ändert sich nichts.
2. Für jeden Dump bietet das Panel **In eine neue Datenbank importieren** an: Der Dump kommt in eine neue Datenbank, und die alte bleibt, wie sie ist. Prüf die neue Datenbank und richte dann die Konfiguration der Site auf sie aus. Du kannst einen Dump auch selbst in eine bestehende Datenbank importieren, siehe [Datenbanken](Databases.md).
3. Kopier die Dateien, die du brauchst, an ihren Platz, mit [SFTP](SSH-and-SFTP.md) oder dem [Dateimanager](File-manager.md), und lösch die Ordner danach. Sie zählen zum Speicherlimit der Site.

## Live-Site ersetzen {#replace-the-live-site}

Um komplett zu einem Backup zurückzukehren, wähle **Wiederherstellen**, hak die Teile an, wähle **Live-Site ersetzen** und tipp den Namen der Site ein. Der Dialog listet auf, was ersetzt wird.

![Dateien und Datenbank eines Backups über die Live-Site wiederherstellen](images/backups-restore-in-place-user.png)

1. Hostashi sichert zuerst den aktuellen Stand jedes Teils, der ersetzt wird: die Dateien der Site und jede angehakte Datenbank. Diese **Sicherheits-Backups** bilden ein Backup in der Liste. Schlägt eins davon fehl, wird nichts ersetzt.
2. Bei Dateien enthält das Home-Verzeichnis der Site danach genau die Dateien des Backups. Seitdem angelegte Dateien sind weg. `.ssh` und die PHP-Sitzungen bleiben, wie sie sind, und bei [Git-Deploy](Git-deploy.md) bleiben auch der Git-Cache und die Deploy-Ergebnisse. Schlägt ein Verschieben fehl, kommen die alten Dateien zurück.
3. Bei jeder Datenbank wird die Datenbank geleert und der Dump hineingeladen. Änderungen seit dem Backup sind weg.

Während es läuft, zeigt das Panel jeden Schritt und ob er fertig ist.

![Die Schritte einer Wiederherstellung: aktuellen Stand sichern, Dump entpacken, Dateien ersetzen, Datenbank laden](images/backups-restore-steps-user.png)

Eine Datenbank auf einem [externen Server](Databases.md#external-database-servers) lässt sich nur als Kopie wiederherstellen; bei **Live-Site ersetzen** ist sie nicht anhakbar. Die Dateien einer ersetzten Site brauchen eventuell **Dateirechte zurücksetzen** im Tab **Dateien** der Site, zum Beispiel nach der Wiederherstellung eines alten Backups.

### Wiederherstellung rückgängig machen {#undo-a-restore}

Ist es fertig, stellt **Wiederherstellung rückgängig machen** die Sicherheits-Backups auf demselben Weg wieder her, nachdem du den Namen der Site noch einmal eingetippt hast. Damit ist jeder Teil wieder so wie kurz davor.

![Die Live-Site ist ersetzt; Wiederherstellung rückgängig machen und das Sicherheits-Backup in der Liste](images/backups-restore-in-place-done-user.png)

Schlägt ein Teil fehl, nachdem andere schon ersetzt sind, bleiben die anderen ersetzt. Die Meldung nennt den fehlgeschlagenen Teil und bietet ebenfalls **Wiederherstellung rückgängig machen** an.

Benutzer, Agenturen und Manager können ihre eigenen Sites ebenfalls ersetzen. Jede Wiederherstellung, mit den wiederhergestellten Teilen, und jede ersetzte Datenbank steht im [Audit-Log](Audit-log.md).

Auf der Kommandozeile stellt `hostashi backup restore SITE SNAPSHOT` einen Teil als Kopie wieder her. Mehrere Teile zusammen gehen über das Panel oder die API: `include` bei `POST /api/v1/sites/{name}/backups/{snapshot}/restore` nennt die anderen Snapshots desselben Backups.

## Backups gelöschter Sites {#backups-of-deleted-sites}

Das Löschen einer Site löscht ihre Snapshots nicht, außer ein Admin hakt beim Löschen **Backups der Site auch löschen** an ([Site löschen](Sites.md#delete-a-site)). Admins finden sie unter **Backups** in der Site-Liste, in der Gruppe **Gelöschte Sites**.

![Backups einer gelöschten Site mit der Wahl der Site, in die wiederhergestellt wird](images/backups-deleted.png)

1. Wähle die gelöschte Site.
2. Wähle unter **Wiederherstellen in** eine bestehende Site, zum Beispiel eine neue Site, die du dafür angelegt hast.
3. Stell ein Backup wieder her, mit den Teilen, die du anhakst. Dateien kommen in einen neuen Ordner `restore-<Zeit>` im Home-Verzeichnis dieser Site und die Dumps daneben; jeder Dump lässt sich dann in eine neue Datenbank dieser Site importieren, wie unter [Als Kopie](#as-a-copy) beschrieben. Backups einer gelöschten Site werden nur als Kopie wiederhergestellt.

Legst du eine neue Site mit dem Namen einer gelöschten an, zeigt die neue Site nur die Snapshots seit ihrem Anlegen. Die älteren stehen als **(frühere Site)** unter **Gelöschte Sites** und lassen sich in die gleichnamige Site wiederherstellen.

### Backups einer gelöschten Site löschen {#delete-the-backups-of-a-deleted-site}

Die Snapshots einer gelöschten Site bleiben, bis du sie löschst. Tipp unter den Backups einer gelöschten Site ihren Namen ein und wähle **Backups von … löschen**. Der nächste Backup-Lauf entfernt sie; **Jetzt sichern** entfernt sie sofort. Bis zu diesem Lauf nimmt **Backups behalten** das zurück. Der Platz wird bei der nächsten wöchentlichen Aufräumung des Repositorys frei. Bei einer früheren Site werden nur die Snapshots von vor dem Anlegen der aktuellen Site gelöscht.

![Die Backups einer gelöschten Site löschen, mit dem einzutippenden Namen](images/backups-deleted-remove.png)

Um sie automatisch zu entfernen, setz **Gelöschte Sites (Tage)** unter **Snapshots behalten**. Ein Backup-Lauf entfernt dann die Snapshots einer gelöschten Site, sobald ihr neuester Snapshot älter als so viele Tage ist. 0, der Standard, behält sie, bis du sie löschst. Frühere Sites eines wiederverwendeten Namens werden nie automatisch entfernt. Der Status zeigt, was der letzte Lauf entfernt hat.

Auf der Kommandozeile: `hostashi backup deleted` listet gelöschte Sites mit Snapshots, `hostashi backup deleted SITE` deren Snapshots, und `hostashi backup restore-deleted SITE SNAPSHOT TARGET` stellt einen in die Site `TARGET` wieder her. `hostashi backup delete-deleted SITE` markiert die Backups einer gelöschten Site zum Entfernen beim nächsten Lauf, und `hostashi backup keep-deleted SITE` nimmt das zurück.
