---
tags:
  - Sites
  - WordPress
  - Datenbanken
source_hash: 4c084c3dc7f2
---

# Staging und Kopien

**Für:** Panel-Admins und Manager.
{ .hs-for }

**Site kopieren** legt aus einer bestehenden Site eine neue an. Du bekommst eine Kopie ihrer Dateien, ihrer Datenbanken auf diesem Server und ihrer Einstellungen. Eine **Staging-Kopie** ist zum Ausprobieren von Änderungen gedacht, etwa eines WordPress- oder Plugin-Updates, eines neuen Themes oder einer anderen PHP-Version. Du testest auf einer eigenen Domain mit echten Inhalten, und die Live-Site bleibt, wie sie ist.

Du findest es im Menü **Aktionen** im Kopf der Site (**Site kopieren …**), das die Karte in der Übersicht der Site öffnet. Nur Admins und Manager sehen es.

![Die Karte Diese Site kopieren mit Name und Domain einer Staging-Kopie](images/site-clone.png)

## So funktioniert es {#how-it-works}

1. Lass zuerst die Domain der Kopie auf den Server zeigen, zum Beispiel `staging.shop.example.com`. Dann bekommt die Kopie ihr Zertifikat sofort.
2. Öffne die Live-Site und wähle **Aktionen → Site kopieren …**. Name und Domain sind als `staging-<site>` und `staging.<erste Domain>` vorausgefüllt. Ändere sie, wenn du willst, und wähle einen anderen Storage-Pool, falls es einen gibt.
3. Lass **Staging-Kopie** angehakt. Hak **<site> während des Kopierens in Wartung setzen** an, wenn sich die Live-Site mitten im Kopieren nicht ändern darf, zum Beispiel ein Shop, der Bestellungen annimmt. Klick dann auf **Staging-Kopie anlegen**.
4. Speichere die Zugangsdaten, die jetzt angezeigt werden. Eine Staging-Kopie fragt jeden Besucher danach. Hostashi zeigt das Passwort nur einmal; ein neues kannst du später unter **Sicherheit › Zugriff** setzen.
5. Die Kopie zeigt ihren Fortschritt in ihrem eigenen Tab Übersicht: erst die Dateien, dann die Datenbanken, dann die Konfiguration. Ist sie fertig, steht die Kopie unter ihrer Domain bereit.
6. Teste auf der Kopie. Bist du mit dem Ergebnis zufrieden, nimm dieselbe Änderung auf der Live-Site vor, zum Beispiel indem du dort dasselbe Update ausführst.

![Die Zugangsdaten der neuen Staging-Kopie, einmal angezeigt](images/site-clone-password.png)

Ein „Kopieren nach live“ gibt es nicht. Die Datenbank zurückzukopieren, würde alles überschreiben, was die Live-Site inzwischen gesammelt hat, etwa Bestellungen, Kommentare und Kundenkonten.

## Was kopiert wird {#what-is-copied}

| Kopiert | Nicht kopiert |
|---------|---------------|
| alle Dateien des Home-Verzeichnisses außer `.ssh` und dem Git-Deploy-Cache | Domains und Zertifikate: Die Kopie hat ihre eigenen |
| jede Datenbank auf diesem Server, als neue Datenbank mit eigenem Benutzer und Passwort | Datenbanken auf [externen Datenbankservern](Databases.md): Eine Anwendung, die eine nutzt, wird nicht umkonfiguriert, und ihre Kopie bricht mit einer Meldung ab |
| Site-Typ, PHP-Version, PHP-Einstellungen, Web-Optionen und nginx-Snippets | der Seiten-Cache: Er startet leer |
| Limits, Sicherheits-Header, echte IP, Zugriffsregeln (ohne die Passwort-Benutzer) | der Inhalt des Objekt-Caches: Die Kopie bekommt einen neuen, leeren |
| das App-Profil und seine Härtungsregeln | Git-Deploy und sein Webhook |
| Cron-Jobs: in einer Staging-Kopie pausiert | SSH-Schlüssel |
| die Umgebungsvariablen der App | |
| welche Konten mit der Rolle user die Site verwalten dürfen | |

Bevor es losgeht, prüft Hostashi, dass der Storage-Pool Platz für die Dateien plus 10 % hat und der Server Platz für die Datenbanken plus 10 %.

### Die Konfiguration der Anwendung {#the-applications-configuration}

Die Kopie muss ihre eigene Datenbank und ihre eigene Domain verwenden, sonst würde sie in die Datenbank der Live-Site schreiben:

- **WordPress**: Hostashi setzt `DB_NAME`, `DB_USER` und `DB_PASSWORD` in `wp-config.php`. Bei einer Staging-Kopie setzt es außerdem `WP_ENVIRONMENT_TYPE` auf `staging`. Dann ersetzt es in der Datenbank jeden Link auf die Live-Domains (mit und ohne `www`, `http` und `https`) durch die Domain der Kopie (`wp search-replace`) und leert den Cache. Plugins und Themes werden dabei nicht geladen.
- **Laravel**: Hostashi setzt `APP_URL` und entweder `DB_URL` oder `DB_DATABASE`, `DB_USERNAME` und `DB_PASSWORD` in `.env`. Außerdem entfernt es die zwischengespeicherte Konfiguration `bootstrap/cache/config.php`.
- **Symfony**: Hostashi ändert Benutzer, Passwort und Datenbank in `DATABASE_URL`, und zwar in `.env.local`, wenn diese Datei sie setzt, sonst in `.env`. Eine kompilierte `.env.local.php` bricht die Kopie ab: Lösch sie in der Quelle oder führ nach dem Kopieren `composer dump-env` erneut aus.
- **Andere Anwendungen**: Die Karte der Kopie listet, was du von Hand ändern musst: die Datenbanknamen, die eigene Adresse der Site und Live-Dienste wie Mail oder Zahlungen.

Welcher dieser Fälle gilt, entscheidet das App-Profil (siehe [App-Profile](Application-profiles.md)). Nennt die Konfiguration eine Datenbank, die nicht kopiert wurde, schlägt der Schritt fehl, statt die Kopie mit den Live-Daten arbeiten zu lassen.

## Eine Staging-Kopie {#a-staging-copy}

Eine Staging-Kopie ist im Seitenkopf mit **Staging** markiert. Sie unterscheidet sich in vier Punkten von einer einfachen Kopie:

- **Passwort**: Die ganze Site fragt nach den erzeugten Zugangsdaten ([Zugriffsschutz](Access-protection.md)).
- **Suchmaschinen**: Jede Antwort trägt `X-Robots-Tag: noindex, nofollow`. Der Schalter liegt im Tab **App › Web**, Karte **Suchmaschinen**.
- **Cron-Jobs**: pausiert, damit nächtliche Jobs keine Mails verschicken oder Bestellungen doppelt importieren. Einzelne Jobs schaltest du unter [Cron-Jobs](Cron-jobs.md) wieder ein.
- **Aktualisieren**: Sie lässt sich aus ihrer Quelle aktualisieren.

![Die Karte Suchmaschinen einer Staging-Kopie](images/site-search-engines.png)

**Bevor du testest:** Die eigenen Mail-Einstellungen der Anwendung werden mitkopiert. Ein Shop auf der Kopie kann deshalb echte Bestellmails an echte Kunden schicken, und Umgebungsvariablen können Live-API-Schlüssel enthalten, zum Beispiel eines Zahlungsanbieters. Stell diese zuerst auf Test-Einstellungen um.

## Aus der Quelle aktualisieren {#refresh-from-the-source}

Auf der Staging-Kopie kopiert **Von <Quelle> aktualisieren** die Dateien und Datenbanken der Live-Site erneut in die Kopie. Domain, Zugangsdaten, Datenbanken und Benutzer der Kopie bleiben; alles, was auf der Kopie geändert wurde, wird ersetzt. Tipp zur Bestätigung den Namen der Kopie ein. Auch hier kannst du die Live-Site während des Kopierens in Wartung setzen.

![Aus der Quelle aktualisieren, mit dem einzutippenden Namen der Kopie](images/site-staging.png)

Solange eine Kopie oder Aktualisierung läuft, lässt sich keine der beiden Sites erneut kopieren oder aktualisieren.

## Wartung während des Kopierens {#maintenance-during-the-copy}

Dateien und Datenbanken werden nacheinander kopiert. Was die Live-Site in der Zwischenzeit schreibt, etwa eine neue Bestellung, kann deshalb in der kopierten Datenbank landen, ohne die hochgeladenen Dateien, oder umgekehrt. Mit **<site> während des Kopierens in Wartung setzen** zeigt die Live-Site ihre Wartungsseite (siehe [Sites](Sites.md#your-own-maintenance-and-parking-pages)), bis Dateien und Datenbanken kopiert sind, und Hostashi schaltet die Wartung danach von selbst wieder aus, auch wenn die Kopie fehlschlägt. Eine Site, die schon in Wartung war, bleibt es.

## Wenn etwas fehlschlägt {#when-something-fails}

Die Karte der Kopie zeigt den Grund. Eine erste Kopie, die fehlschlägt, wird zusammen mit ihren neuen Datenbanken wieder gelöscht, und der Grund bleibt im [Audit-Log](Audit-log.md) unter `site.clone.failed`. Eine fehlgeschlagene Aktualisierung behält die Kopie, als fehlgeschlagen markiert, und du kannst sie erneut ausführen.

## Wer es nutzen kann {#who-can-use-it}

Admins und Manager. API-Tokens brauchen die Scopes `sites:write` und `databases:write`. Jede Kopie und jede Aktualisierung landet im Audit-Log.

Über die Kommandozeile:

```sh
hostashi api sites clone shop name=staging-shop domain=staging.shop.example.com staging=true
hostashi api sites get-clone staging-shop
hostashi api sites refresh-clone staging-shop
```
