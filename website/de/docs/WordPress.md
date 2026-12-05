---
tags:
  - WordPress
  - PHP
source_hash: 5b16e5a8c476
---

# WordPress

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Hostashi installiert WordPress auf einer PHP-Site in einem Schritt und behält es danach im Tab **App › WordPress** der Site im Blick: Versionen und wartende Updates, Updates von Core, Plugins und Themes mit einem Datenbank-Dump vor jedem Update, WP-Cron als echter Cron-Job und der Umzug auf eine neue Domain. Alles läuft mit WP-CLI als eigener Benutzer der Site.

Andere Seiten behandeln den Rest einer WordPress-Site:

| Was | Wo |
|-----|----|
| Härtungsregeln für `wp-config.php`, Uploads, `xmlrpc.php` und die Anmeldung | [App-Profile](Application-profiles.md) |
| Adressen nach fehlgeschlagenen Anmeldungen sperren | [Anmeldeschutz](#login-protection) unten und [Firewall](Firewall.md#blocked-after-failed-logins) |
| Seiten ausliefern, ohne PHP zu starten | [Seiten-Cache](Page-cache.md) |
| Datenbankergebnisse im Arbeitsspeicher halten | [Objekt-Cache](Object-cache.md#wordpress) |
| Der Befehl `wp` über SSH | [SSH und SFTP](SSH-and-SFTP.md#wp-cli) |
| Eine Kopie zum Testen von Änderungen | [Staging und Kopien](Staging-and-copies.md) |
| Eine WordPress-Site von CloudPanel umziehen | [Umzug von CloudPanel](CloudPanel-import.md) |

## WordPress installieren {#install-wordpress}

Jede aktive PHP-Site kann WordPress in einem Schritt bekommen. Das Panel legt eine Datenbank und ihren Benutzer an, dann lädt WP-CLI WordPress als Benutzer der Site herunter und installiert es. Es läuft mit der PHP-Version der Site.

1. Öffne die Site und geh zum Tab **App › WordPress**. Den Tab gibt es bei aktiven PHP-Sites, deren Web-Root leer ist oder WordPress enthält.
2. Fülle unter **WordPress** den Titel der Site, die Sprache, den Admin-Benutzer und die Admin-E-Mail aus. Nenn den Admin-Benutzer nicht `admin`: Bots probieren diesen Namen zuerst.
3. Lass **Starkes Admin-Passwort erzeugen (einmal angezeigt)** an oder setz ein eigenes mit 12 bis 128 Zeichen.
4. Klick auf **WordPress installieren**.

![Das Formular zur WordPress-Installation](images/site-wordpress.png)

Das **Web-Root muss leer sein**; WordPress installiert sich nur in einen leeren Ordner. Die Datenbank heißt `<site>_wp`, wobei `-` im Site-Namen zu `_` wird; ist der Name vergeben, nimmt das Panel `<site>_wp2` und so weiter. Sie zählt wie jede andere zu den Datenbanken der Site, siehe [Datenbanken](Databases.md).

Ein erzeugtes Passwort wird **einmal** angezeigt, zusammen mit der Anmeldeadresse, dem Benutzer und der Datenbank. Kopiere es, bevor du auf **Ich habe es gespeichert** klickst; das Panel behält es nicht. Ein verlorenes Passwort lässt sich auf der Anmeldeseite von WordPress zurücksetzen.

![Das Admin-Passwort, einmal angezeigt](images/site-wordpress-password.png)

Die Installation dauert etwa eine Minute. Die Karte zeigt ihren Fortschritt und am Ende das Log von WP-CLI. Das Log bleibt danach unter **Betrieb › Logs › WordPress-Installation** lesbar, siehe [Site-Logs](Site-logs.md). Eine Site mit dem Profil *Generic PHP* bekommt das WordPress-Profil. Im installierten WordPress ist das Bearbeiten von Dateien im Dashboard ausgeschaltet (`DISALLOW_FILE_EDIT`).

Nach der Installation gibt dir ein [Shell-Key](SSH-and-SFTP.md#wp-cli) den Befehl `wp` für WP-CLI auf der Site, mit der PHP-Version der Site.

### Wenn die Installation fehlschlägt {#when-the-install-fails}

Die Karte zeigt den Fehler und das Log. Die Datenbank bleibt. Ist das Web-Root leer, ist das Formular wieder da; sonst leere es im [Dateimanager](File-manager.md) oder über [SSH](SSH-and-SFTP.md), oder nimm **WordPress neu installieren**. Lösch die Datenbank im Tab **Datenbanken**, wenn du sie nicht mehr brauchst.

### WordPress neu installieren {#reinstall-wordpress}

Der Tab **App › WordPress** schaut selbst ins Web-Root. Er meldet **WordPress ist installiert.**, wenn er `wp-config.php` oder `wp-includes/version.php` findet, auch bei einem von Hand installierten WordPress. Löschst du WordPress im Dateimanager, kommt das Installationsformular zurück.

![WordPress ist installiert](images/site-wordpress-installed.png)

**WordPress neu installieren** ersetzt alles im Web-Root durch ein neues WordPress:

1. Sichere die Site zuerst, siehe [Backups](Backups.md). Eine Neuinstallation lässt sich nicht rückgängig machen.
2. Klick auf **WordPress neu installieren**, füll das Formular wie bei einer neuen Installation aus und tipp zur Bestätigung den Namen der Site ein.
3. Klick erneut auf **WordPress neu installieren**.

![Das Formular zur Neuinstallation](images/site-wordpress-reinstall.png)

Der Installationslauf leert zuerst das Web-Root, als Benutzer der Site, und installiert dann WordPress in eine neue Datenbank (`<site>_wp2`, wenn `<site>_wp` vergeben ist). Themes, Plugins, Uploads und alle anderen Dateien im Web-Root sind weg. Die alte WordPress-Datenbank, die `wp-config.php` nennt, wird gelöscht, sobald die Installation begonnen hat, aber nur, wenn sie zur Site gehört und den Namen einer Schnellinstallation hat (`<site>_wp` bis `<site>_wp9`). Jede andere Datenbank bleibt; lösch sie im Tab **Datenbanken**, wenn du sie nicht mehr brauchst.

## WordPress-Überblick {#wordpress-overview}

Sobald WordPress installiert ist, ob per Schnellinstallation oder nicht, zeigt der Tab **App › WordPress** auch einen **WordPress-Überblick**:

- die WordPress-Version und die neuere Version, die WordPress anbietet, falls es eine gibt;
- wann das Panel zuletzt geprüft hat und wie viele Updates warten;
- die Plugins und Themes mit Status, Version und angebotenem Update, die mit Update zuerst. Die Spalte **Auto-Updates** zeigt, ob WordPress eines selbst im Hintergrund aktualisiert.

![Der WordPress-Überblick](images/site-wordpress-overview.png)

Das Panel liest den Überblick mit WP-CLI als Benutzer der Site, in einem eigenen Lauf neben der Installation. Es liest ihn von selbst neu, wenn du den Tab öffnest und die letzte Prüfung älter als sechs Stunden ist; **Jetzt prüfen** liest ihn sofort. Pro Site läuft immer nur ein WordPress-Lauf: Läuft gerade ein anderer, sagt **Jetzt prüfen** das.

Der Lauf lädt die Plugins und Themes der Site nicht, damit ein kaputtes Plugin ihn nicht aufhalten kann. Plugins, die sich über eigene Server statt über wordpress.org aktualisieren, etwa manche kostenpflichtigen, zeigen ihre Updates hier deshalb unter Umständen nicht.

Lässt sich WordPress nicht lesen, zum Beispiel weil seine Datenbank nicht erreichbar ist, zeigt die Karte den Fehler von WP-CLI und seine Ausgabe.

## WordPress, Plugins und Themes aktualisieren {#updating-wordpress-plugins-and-themes}

Der Überblick aktualisiert WordPress selbst, Plugins und Themes:

- **WordPress aktualisieren** neben der Version aktualisiert den Core.
- **Alle aktualisieren** oben aktualisiert alles, wofür ein Update wartet.
- Die Kästchen vor den Plugins und Themes wählen einzelne aus. Die Leiste über der Tabelle bietet dann **Update** für die ausgewählten mit Update an, und **Auto-Updates an** oder **aus** für die eigenen Hintergrund-Updates von WordPress.

![Für ein Update ausgewählte Plugins](images/site-wordpress-select.png)

Jedes Update schreibt zuerst einen Dump der Datenbank der Site. Ohne diesen Dump wird nichts aktualisiert. Dann aktualisiert WP-CLI als Benutzer der Site, ohne die Plugins der Site zu laden, und das Panel liest den Überblick neu und leert den Seiten-Cache der Site. Die Karte listet, was sich geändert hat, Eintrag für Eintrag, mit der Meldung von WP-CLI für einen Eintrag, der sich nicht aktualisieren ließ, und die ganze Ausgabe unter **Log anzeigen**.

![Das Ergebnis eines Updates](images/site-wordpress-update-result.png)

### Datenbank-Dumps und Wiederherstellung {#database-dumps-and-restore}

Die Dumps liegen im Home-Verzeichnis der Site unter `.hostashi/wordpress/dumps`, nur für den Benutzer der Site lesbar; Updates behalten die drei neuesten. Site-Backups enthalten sie. Die Karte **Datenbank-Dumps** listet sie.

**Wiederherstellen** spielt einen davon in die Datenbank der Site zurück, nachdem du den Namen der Site eingetippt hast. Das ersetzt die ganze Datenbank: Beiträge, Kommentare, Bestellungen und Einstellungen seit dem Dump gehen verloren. Dateien, Plugins und Themes bleiben, wie sie sind; ein Plugin, das bei einem Update seine Tabellen geändert hat, braucht deshalb unter Umständen auch seine alte Version. Nach der Wiederherstellung leert das Panel den Objekt-Cache von WordPress, liest den Überblick neu und leert den Seiten-Cache.

![Einen Datenbank-Dump wiederherstellen](images/site-wordpress-restore.png)

Ein API-Token braucht den Scope `databases:delete` und `sites:write`, um einen Dump wiederherzustellen.

## Geplante Ereignisse: ein Cron-Job statt WP-Cron {#scheduled-events-a-cron-job-instead-of-wp-cron}

WordPress hat einen eigenen Planer, WP-Cron, für geplante Beiträge, die Suche nach Updates und die Jobs von Plugins. Er läuft nur, wenn jemand die Site besucht, und bremst diesen Besuch. Auf einer ruhigen Site erscheinen geplante Beiträge zu spät; auf einer gut besuchten zahlt jeder Besuch für die Prüfung.

Die Karte **Geplante Ereignisse** im Tab **WordPress** stellt das auf einen Cron-Job des Panels um. Das Panel setzt `DISABLE_WP_CRON` in `wp-config.php`, und ein Cron-Job führt alle 5 Minuten `wp cron event run --due-now` als Benutzer der Site aus, mit oder ohne Besucher. Eine Schnellinstallation schaltet das sofort ein.

![Die Karte Geplante Ereignisse](images/site-wordpress-cron.png)

Der Job erscheint unter [Cron-Jobs](Cron-jobs.md), markiert mit **WordPress**. Dort kannst du ihn von Hand ausführen, seine Ausgabe sehen oder ihn pausieren; um ihn zu ändern oder zu entfernen, schalte ihn im Tab **WordPress** aus. Der Job folgt der Konstante in `wp-config.php`: Löschst du `DISABLE_WP_CRON` dort selbst, entfernt das Panel den Job beim nächsten Lesen des WordPress der Site und fügt ihn wieder hinzu, wenn die Konstante zurückkommt.

![Der WordPress-Job in der Cron-Liste](images/site-cron-wordpress.png)

## Der Seiten-Cache leert sich, wenn sich Inhalte ändern {#the-page-cache-empties-itself-when-content-changes}

Mit den Regeln **WordPress** oder **WooCommerce** des Seiten-Caches (Tab **Cache**) legt das Panel ein kleines Must-use-Plugin in die Site, `wp-content/mu-plugins/hostashi.php`. Wenn du einen Beitrag oder eine Seite veröffentlichst, änderst oder löschst, einen Kommentar freigibst, Menüs, Widgets, Kategorien, das Theme oder die Einstellungen änderst, ein Plugin ein- oder ausschaltest, ein Plugin oder Theme löschst, eine Datei im Plugin- oder Theme-Editor speicherst oder WordPress, ein Plugin oder ein Theme aktualisierst, schreibt das Plugin die Datei `~/.hostashi/purge` im Home-Verzeichnis der Site. Der Server beobachtet diese Datei und leert den Seiten-Cache der Site sofort, sodass Besucher den neuen Inhalt sehen, ohne zu warten, bis die Cache-Zeit abläuft.

Das Plugin hat kein Passwort und kein Token und kann das Panel nicht erreichen: Es schreibt nur diese Datei. Viele Änderungen in kurzer Zeit leeren den Cache zuerst einmal und nach ein paar Sekunden noch einmal. Der Button zum Leeren im Tab **Cache** leert den Cache weiterhin sofort.

Must-use-Plugins laden, ohne eingeschaltet zu werden, und lassen sich in WordPress nicht ausschalten. Mit anderen Regeln des Seiten-Caches oder ausgeschaltetem Seiten-Cache entfernt das Panel das Plugin wieder. Hast du die Datei selbst geändert, ersetzt das Panel sie, solange die WordPress-Regeln an sind, und lässt sie sonst in Ruhe.

## WordPress auf eine neue Domain umziehen {#moving-wordpress-to-a-new-domain}

WordPress speichert seine eigene Adresse und jeden Link darauf in seiner Datenbank. Wenn du die [Hauptdomain](Domains-and-HTTPS.md#change-the-primary-domain) einer Site mit WordPress änderst, bietet das Formular an, die WordPress-Adressen umzustellen, und schaltet das standardmäßig ein. Das Panel schreibt die Datenbank dann um, sobald die neue Domain live ist. Wartet die Änderung auf ihr Zertifikat, schreibt das Panel WordPress erst danach um.

Das Umschreiben läuft als Benutzer der Site, mit ausgeschalteten Plugins und Themes der Site:

1. Ein Dump der Datenbank wird geschrieben, wie vor einem Update (siehe [Datenbank-Dumps und Wiederherstellung](#database-dumps-and-restore)).
2. Jeder Link auf die alte Hauptdomain und ihren `www`-Namen wird zur neuen Domain, geschrieben mit `//` und auch maskiert als `\/\/` (in Block-Attributen). Die Spalte `guid` behält die alten Adressen, wie WordPress es will. Links, die auf der neuen Domain noch das andere Schema verwenden, bekommen das Schema der Site.
3. Objekt-Cache und Seiten-Cache werden geleert.

Weiterleitungs-Domains und Mail-Adressen werden nicht umgeschrieben. Während das Umschreiben läuft, zeigt der Tab **WordPress** es an. Schlägt es fehl, zeigt der Tab den Fehler von WP-CLI und den Dump, der davor geschrieben wurde, mit **Erneut versuchen** und **Ausblenden**. Das Audit-Log hält jedes Umschreiben fest.

![Ein fehlgeschlagenes Umschreiben im Tab WordPress](images/site-wordpress-rewrite-failed.png)

## Anmeldeschutz {#login-protection}

Mit dem [App-Profil](Application-profiles.md) **WordPress** oder **WooCommerce** drosselt nginx `wp-login.php`, und fail2ban beobachtet es: Nach 10 fehlgeschlagenen WordPress-Anmeldungen innerhalb von 10 Minuten wird die Adresse für eine Stunde gesperrt, auf dem ganzen Server. Details, die Liste der gesperrten Adressen und die Nie-sperren-Liste stehen unter [Firewall](Firewall.md#blocked-after-failed-logins).

Um eine Site aus dieser Prüfung herauszunehmen, entferne `wp-login.php` aus ihren gedrosselten Dateien im Tab **Sicherheit › Härtung** der Site. Nenn den Admin-Benutzer nicht `admin`: Bots probieren diesen Namen zuerst.
