---
tags:
  - Backups
  - Datenbanken
source_hash: da18c4196f0c
---

# Backups

**Für:** Panel-Admins.
{ .hs-for }

Hostashi sichert die Dateien jeder Site und jede Datenbank einmal am Tag mit restic, verschlüsselt, auf einen SFTP-Server oder in S3-kompatiblen Objektspeicher. Wie du Daten zurückholst, steht unter [Backup wiederherstellen](Restore-a-backup.md).

## Ziel einrichten {#set-up-the-target}

Jeder SSH-Server, der SFTP anbietet und Schlüssel-Login annimmt, funktioniert: eine Hetzner Storage Box, ein NAS oder ein anderer Linux-Server. Das Konto braucht nur Schreibzugriff auf das Backup-Verzeichnis, keine Shell. Für Objektspeicher siehe [S3-Objektspeicher](#s3-object-storage). Ein Server hat immer ein Ziel, entweder SFTP oder S3.

1. Leg auf dem SFTP-Server ein Konto für die Backups an. Schalte bei einer Hetzner Storage Box in ihren Einstellungen den SSH-Zugang ein (ein Unterkonto, das auf ein Verzeichnis beschränkt ist, eignet sich gut).
2. Öffne **Server → Backups**; bis zur ersten Einrichtung zeigt die Seite nur den Status und die Einrichtung. Sind Backups eingerichtet, hat sie zwei Tabs: **Status und Backups** und **Konfiguration** mit Ziel, Zeitplan und Host-Key. Lass unter **Ziel und Zeitplan** **SFTP-Server** gewählt und gib Benutzer, Host (DNS-Name oder IP-Adresse), Port und ein Verzeichnis ein. Der Port ist meist 22; eine Storage Box nutzt 23. Das Verzeichnis ist relativ zum Login-Verzeichnis oder absolut, wenn es mit `/` beginnt. Es wird beim ersten Lauf angelegt.
3. Das Panel zeigt einen **öffentlichen Schlüssel**. Trag ihn in `~/.ssh/authorized_keys` dieses Kontos ein (bei einer Storage Box geht das auch in der Hetzner-Konsole).
4. Hol unter **Host-Key** den SSH-Host-Key des Servers und vergleiche den Fingerabdruck mit dem des Servers selbst, zum Beispiel mit `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` auf diesem Server oder mit den Fingerabdrücken, die dein Anbieter veröffentlicht. Backups starten erst, wenn du ihn bestätigst.
   ![Das Zielformular für einen SFTP-Server](images/backups-target.png)
5. Wähle unter **Backups ausführen**, wie oft: einmal am Tag oder alle 1, 2, 3, 4, 6, 8 oder 12 Stunden. Einmal am Tag startet zu einer zufälligen Zeit im Fenster zwischen den beiden Stunden. Kürzere Abstände starten zu einer festen zufälligen Minute nach jeder dieser Stunden, gezählt ab Mitternacht. Alle Zeiten sind Serverzeit. Ein Backup, das noch läuft, wenn das nächste fällig ist, lässt dieses aus, damit sich zwei Backups nie überschneiden.
6. Wähle, wie viele stündliche, tägliche, wöchentliche, monatliche und jährliche Snapshots behalten werden. Für jede Stunde, jeden Tag, jede Woche, jeden Monat und jedes Jahr wird der neueste Snapshot behalten, bis zu diesen Anzahlen. Stündlich zählt nur, wenn Backups mehr als einmal am Tag laufen; stündlich und jährlich sind standardmäßig 0.
   ![Stündliche Backups, die 48 stündliche und 3 jährliche Snapshots behalten](images/backups-hourly.png)

**Jetzt sichern** startet sofort ein Backup; es läuft im Hintergrund.

**Verbindung testen** prüft das Ziel ohne Backup: Es öffnet das Repository mit dem Passwort des Servers und sagt, ob es bereit ist, noch leer (das erste Backup legt es an) oder was fehlgeschlagen ist, zum Beispiel ein abgelehnter Login oder ein Host, der nicht antwortet. Bei SFTP funktioniert es, sobald der Host-Key bestätigt ist.

## Schlüssel außerhalb des Servers aufbewahren {#keep-the-keys-outside-the-server}

Die Backups sind mit einem Repository-Passwort verschlüsselt. Eine Wiederherstellung auf einem neuen Server braucht außerdem den Panel-Schlüssel. Gib beide einmal aus und bewahre sie in einem Passwortmanager auf:

```sh
sudo hostashi backup key show
```

Ohne sie sind die Backups nutzlos, wenn der Server verloren geht. Sie werden nie im Panel oder in der API gezeigt.

![Die Seite „Backups“ mit Status und Backups](images/backups.png)

## Was gesichert wird {#what-is-saved}

Jedes Backup enthält die Dateien einer Site und ihre Datenbanken.

Bei einer Site mit [Git-Deploy](Git-deploy.md) sichert das Backup das Live-Release, das Release `0-initial`, die geteilten Dateien und die Datenbanken. Ältere Releases und der Git-Cache bleiben draußen: Ein Deploy bringt sie zurück. Siehe [Backups](Git-deploy.md#backups) auf der Seite zu Git-Deploy.

Die PHP-Sitzungen (der Ordner `.sessions` im Home-Verzeichnis einer Site) werden nicht gesichert: Sie gelten nur Minuten, enthalten die Logins von Besuchern, und eine Wiederherstellung könnte alte Logins wieder gültig machen.

Ein Lauf sichert eine Site nach der anderen. Ab 51 Sites sichert er zwei gleichzeitig, ab 200 Sites vier, damit ein Lauf auf einem Server mit vielen kleinen Sites kurz bleibt. Dafür musst du nichts einstellen.

## Eine Site jetzt sichern {#back-up-one-site-now}

Wähle unter **Backups** eine Site und daneben **Jetzt sichern**. Hostashi sichert nur die Dateien und Datenbanken dieser Site, zusätzlich zu den geplanten Backups; das neue Backup erscheint in der Liste, wenn es fertig ist. Es läuft nie gleichzeitig mit einem geplanten Backup, und auf dem Server wird so immer nur eine Site auf einmal gesichert. Sites mit deaktivierten Backups bieten es nicht an.

Benutzer, Agenturen und Manager können ihre eigenen Sites so sichern, höchstens alle 30 Minuten pro Site; Admins haben keine solche Wartezeit. Schlägt das Backup fehl, sehen sie nur, dass es fehlgeschlagen ist: Der Grund kann das Backupziel nennen, deshalb steht er auf der Backup-Seite des Admins. Admins bekommen dafür die übliche Mail **Backup fehlgeschlagen**.

![Jetzt sichern für eine Site](images/backups-site-run-user.png)

Auf der Seite der Site macht **Aktionen → Backup erstellen** dasselbe, ohne die Site zu verlassen: Es startet sofort und zeigt in der Übersicht, wenn es fertig ist. Der Eintrag fehlt, solange Backups nicht eingerichtet oder für die Site deaktiviert sind.

![Backup erstellen im Aktionsmenü einer Site](images/site-backup-now.png)

Auf der Kommandozeile: `hostashi backup site-run ID` ist das, was die systemd-Unit `hostashi-backup-site@ID.service` ausführt; starte ein Site-Backup über das Panel oder die API (`POST /api/v1/sites/{name}/backups/run`).

## Backup wiederherstellen {#restore-a-backup}

Siehe [Backup wiederherstellen](Restore-a-backup.md): als Kopie neben der Live-Site oder an ihrer Stelle, mit einem Weg zurück. Dort stehen auch die Backups gelöschter Sites.

## S3-Objektspeicher {#s3-object-storage}

Jeder Dienst mit einer S3-API über HTTPS funktioniert, zum Beispiel Amazon S3, Hetzner Object Storage, Backblaze B2, Wasabi, Cloudflare R2 oder ein selbst betriebenes MinIO oder Garage.

1. Leg beim Anbieter einen Bucket an und einen Zugriffsschlüssel, der darin Objekte lesen, schreiben, auflisten und löschen darf.
2. Öffne **Server → Backups**, wähle unter **Wohin die Backups gehen** **S3-kompatibler Objektspeicher** und den Anbieter. Er füllt Endpunkt, Region und Bucket-Adressierung aus, wo er kann; prüf den Endpunkt gegen den Standort des Buckets.
3. Gib den Bucket ein, optional ein Verzeichnis im Bucket (mehrere Server können sich einen Bucket teilen, jeder in seinem eigenen Verzeichnis), die Access-Key-ID und den Secret Access Key.
4. Wähle **Verbindung testen**. Es testet das Ziel, bevor du es speicherst. **Verbunden. Das Ziel ist leer** ist das erwartete Ergebnis für einen neuen Bucket.
5. Speichere. Für S3 gibt es keinen Host-Key und keinen öffentlichen Schlüssel.

![Ein S3-Ziel bei Hetzner Object Storage nach erfolgreichem Verbindungstest](images/backups-s3.png)

Der Secret Access Key wird auf dem Server gespeichert, nur für root lesbar, neben dem Repository-Passwort. Er wird nie wieder gezeigt, weder im Panel noch in der API noch bei `hostashi backup key show`. Um ihn zu behalten, wenn du andere Einstellungen änderst, lass das Feld leer. Das Audit-Log vermerkt, dass er sich geändert hat, nie seinen Wert.

Verbindungen nutzen immer HTTPS und prüfen das Zertifikat. Für einen selbst betriebenen Server mit einem Zertifikat deiner eigenen Zertifizierungsstelle hak **Der Server nutzt ein Zertifikat einer eigenen CA** an und füg das CA-Zertifikat (PEM) ein. Die meisten selbst betriebenen Server brauchen außerdem **Bucket-Adressierung: Pfad**.

### Hinweise zu Anbietern {#provider-notes}

| Anbieter | Endpunkt | Hinweise |
|----------|----------|----------|
| Amazon S3 | `s3.<region>.amazonaws.com` | Region wie im Endpunkt. |
| Hetzner Object Storage | `fsn1`, `nbg1` oder `hel1.your-objectstorage.com` | Nach Standort des Buckets; Region `fsn1`, `nbg1` oder `hel1`. Zugriffsschlüssel gelten für alle Buckets des Hetzner-Projekts. |
| Backblaze B2 | `s3.<region>.backblazeb2.com` | Steht auf der Seite des Buckets. Nimm einen Application Key, der auf den Bucket beschränkt ist. |
| Wasabi | `s3.<region>.wasabisys.com` | Wasabi berechnet jedes Objekt für mindestens 90 Tage. |
| Cloudflare R2 | `<account-id>.r2.cloudflarestorage.com` | Region `auto`. Nimm ein API-Token mit Objekt-Lesen und -Schreiben für den Bucket. |
| MinIO, Garage | dein Server, zum Beispiel `s3.example.com:9000` | Pfad-Adressierung; bei Bedarf eigene CA. Die Standardregion von Garage ist `garage`. |

Bei Amazon S3 eine Richtlinie für den Benutzer des Schlüssels, die für Backups reicht, mit ersetztem `BUCKET`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketLocation"], "Resource": "arn:aws:s3:::BUCKET" },
    { "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"], "Resource": "arn:aws:s3:::BUCKET/*" }
  ]
}
```

### Kosten und Schutz {#costs-and-protection}

- Die wöchentliche Aufräumung (prune) löscht und schreibt Objekte neu. Anbieter mit Mindestspeicherdauer berechnen gelöschte Daten, bis diese Zeit um ist.
- Stündliche Backups verursachen mehr Anfragen als tägliche; bei üblichen Anfragepreisen sind das ein paar Cent im Monat.
- Hostashi schreibt immer die Standard-Speicherklasse. Kalte Klassen wie Glacier würden die monatliche Datenprüfung und Wiederherstellungen kaputt machen.
- Der Schlüssel darf Objekte löschen, weil die Aufräumung das braucht. Wer root auf dem Server hat, kann die Backups also löschen, wie bei SFTP. Bucket-Versionierung oder Object Lock beim Anbieter hält gelöschte Objekte eine Weile vor; füg eine Lifecycle-Regel hinzu, die alte Versionen entfernt, sonst kosten sie weiter.

## Ziel ändern {#change-the-target}

Wählst du eine andere Art, einen anderen Host, Bucket oder ein anderes Verzeichnis, zeigen die Backups auf ein neues, leeres Repository. Die Snapshots am alten Ziel bleiben dort unberührt, werden aber nicht mehr gelistet, auch die gelöschter Sites. Um die Änderung zu speichern, tipp den neuen Bucket oder Host wie angezeigt ab; das Panel kopiert ihn auf Wunsch. Das Repository-Passwort bleibt gleich, das alte Repository lässt sich also weiter mit `restic` und dem Passwort aus `hostashi backup key show` öffnen.

![Umzug von einem SFTP-Server zu S3, mit dem einzutippenden Bucket](images/backups-s3-move.png)

## Datenprüfung {#data-check}

Einmal im Monat liest Hostashi einen Teil der gespeicherten Daten zurück und prüft ihn, jeden Monat einen anderen Teil. **Teile der Datenprüfung** im Tab **Konfiguration** legt fest, wie viel: Jeden Monat wird 1 von so vielen Teilen gelesen; `0` schaltet sie aus. **Status** zeigt das letzte Backup und die letzte Datenprüfung.

## Backups einer Site deaktivieren {#disable-backups-of-a-site}

Manche Sites brauchen kein Backup, zum Beispiel eine Test-Site oder eine Site, deren Daten woanders gesichert werden. Admins können ihre Backups ausschalten:

1. Öffne **Backups** und wähle die Site unter **Backups**.
2. Wähle unter ihren Backups **Backups deaktivieren…** und bestätige.

![Bestätigen, dass die Backups einer Site deaktiviert werden](images/backups-exclude.png)

Ab dem nächsten Lauf sichert Hostashi weder die Dateien noch die Datenbanken der Site. Vorhandene Snapshots bleiben und lassen sich wie bisher wiederherstellen; die Aufbewahrungsregeln behalten die neuesten. Die Site zeigt **Deaktiviert** als Backupstand auf ihrer Seite, in der Site-Liste und im Backup-Status, und sie zählt nie als fehlgeschlagenes oder fehlendes Backup, auch nicht in **Zustand** oder im Checkmk-Check. **Backups aktivieren** unter den Backups nimmt die Site ab dem nächsten Lauf wieder auf.

![Eine Site mit deaktivierten Backups auf der Seite „Backups“](images/backups-excluded.png)

Wird eine ausgeschlossene Site gelöscht, fällt der Ausschluss weg, eine neue Site mit demselben Namen wird also gesichert. Auf der Kommandozeile: `hostashi backup exclude SITE` und `hostashi backup include SITE`.
