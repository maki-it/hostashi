---
tags:
  - Umzug
  - Server-Admin
source_hash: b525cf170ab8
---

# Umzug von CloudPanel

**Für:** Panel-Admins.
{ .hs-for }

Hostashi kann die Sites eines CloudPanel-Servers übernehmen: ihre Domains, Dateien, Datenbanken, PHP-Einstellungen, Cronjobs, SSH-Schlüssel und geprüfte nginx-Direktiven. Der Umzug geht vom alten Server auf einen **neuen** Server mit Hostashi; der alte Server läuft weiter, bis jede Site umgestellt ist, und wird danach abgeschaltet.

Öffne **Verwaltung → Migration**, Tab **CloudPanel**. Die Seite führt durch diese Schritte.

## 1. Alten Server verbinden {#1-connect-the-old-server}

1. Gib unter **Alter Server** seine Adresse und seinen SSH-Port ein. Nimm lieber die IP-Adresse: DNS-Namen ändern sich während des Umzugs. **Imports gleichzeitig** legt fest, wie viele Sites gleichzeitig kopiert werden, 1 bis 4 (standardmäßig 2). Mehr ist schneller, belastet aber beide Server stärker.
2. Das Panel zeigt eine **Zeile für authorized_keys**. Trag sie auf dem alten Server in `~/.ssh/authorized_keys` von root ein. Der Schlüssel ist eingeschränkt: Er kann nur Dateien über SFTP lesen und den Datenbank-Port des alten Servers erreichen, sonst nichts.
3. Führ unter **Host-Key des alten Servers** den **Befehl für den Fingerabdruck** auf dem alten Server aus und vergleiche. Bestätige den passenden Schlüssel. Vorher wird nichts kopiert.

## 2. Datenbankzugriff geben {#2-give-database-access}

Um Datenbanken zu kopieren, braucht Hostashi einen nur lesenden Datenbankbenutzer auf dem alten Server. Unter **Datenbankzugriff** zeigt das Panel das **SQL für den alten Server**; führ es dort als Datenbank-root aus. Dateien werden auch ohne es kopiert.

Ein neues Passwort ersetzt das alte. Erzeugst du ein neues, führ das neue SQL auch auf dem alten Server aus.

## 3. Alten Server scannen {#3-scan-the-old-server}

Wähle unter **Scan-Berichte** **Alten Server scannen**. Hostashi liest die CloudPanel-Konfiguration über den eingeschränkten Schlüssel aus Schritt 1; auf dem alten Server läuft nichts und ändert sich nichts. Mit **Platz jeder Site messen** zählt der Scan auch die Dateien jeder Site zusammen, was länger dauert; das Ergebnis ist eine Schätzung und setzt nur die Standard-Speicherlimits. Ist der Scan fertig, speichert das Panel den Bericht und öffnet seinen Plan.

Kann der neue Server den alten nicht erreichen, erstell den Bericht stattdessen von Hand (**Bericht selbst erstellen und hochladen**):

1. Lade das `hostashi`-Archiv für die Architektur des alten Servers (`linux_amd64` oder `linux_arm64`) aus den [Releases](https://github.com/maki-it/hostashi/releases) herunter, prüf es gegen `SHA256SUMS` und pack es auf dem alten Server aus.
2. Führ den auf der Seite gezeigten **Scan-Befehl** als root aus:

   ```sh
   ./hostashi cloudpanel scan -json -full > hostashi-scan.json
   ```

   Er liest nur die CloudPanel-Konfiguration und ändert nichts. Der Bericht kann Passwörter aus nginx-Snippets und Cron-Befehlen enthalten: Halte ihn privat und lösch ihn danach vom alten Server.
3. Lade `hostashi-scan.json` unter **Scan-Berichte** hoch.

Der Bericht listet jede Site und was sich übernehmen lässt. **Plan zeigen** zeigt, was Hostashi für eine Site anlegen würde und welche Einträge es auslässt.

## 4. Jede Site umziehen {#4-move-each-site}

Mach das Site für Site. Du kannst die Imports mehrerer Sites nacheinander starten: So viele, wie unter **Imports gleichzeitig** eingestellt, kopieren gleichzeitig, die anderen zeigen **In der Warteschlange** mit der Zahl der Imports vor ihnen und starten in der Reihenfolge, in der du sie gestartet hast. Eine Site hat immer nur einen Import.

1. **Site anlegen.** Die Site bekommt die alten Domains, ihre PHP-Version und -Einstellungen, Cronjobs und SSH-Schlüssel (nur als SFTP; stell einen Schlüssel bei Bedarf danach auf Shell um). Sie hat noch kein Zertifikat; HTTPS folgt nach der DNS-Umstellung. Hat die alte Site `www.example.com` auf `example.com` weitergeleitet (oder umgekehrt), bekommt die neue Site dieselbe [www-Weiterleitung](Domains-and-HTTPS.md#redirect-to-or-from-www); andere Weiterleitungs-Hosts werden zu [Weiterleitungsdomains](Domains-and-HTTPS.md#change-the-domains-of-a-site) der Site. Eine Site, in der der Scan WordPress gefunden hat, bekommt das WordPress-[Anwendungsprofil](Application-profiles.md): `xmlrpc.php` ist gesperrt, PHP läuft nie in `wp-content/uploads`, und `wp-login.php` hat ein Ratenlimit. Braucht die Site `xmlrpc.php`, etwa für Jetpack, erlaube es im Tab **Sicherheit › Härtung** der Site.
2. **Dateien und Datenbanken.** Starte den Import. Die alten Dateien landen in `cloudpanel-import` im Home-Verzeichnis der Site, und das Web-Root bleibt, wie es ist. Wähle darunter die Datenbanken, die kopiert werden, eine Zeile pro Datenbank: links der Name auf dem alten Server, rechts die Datenbank der Site hier. Die Zeilen beginnen mit den Datenbanken, die der Scan aus der Konfiguration der alten Site gelesen hat (`wp-config.php`, bei TYPO3 `settings.php` oder `LocalConfiguration.php` mit `additional.php`, oder `DATABASE_URL`/`DB_DATABASE` in `.env`), unter ihrem Namen auf dem alten Server, jede in die Datenbank der Site mit demselben oder dem abgeleiteten Namen. Gelesen werden nur Namen, nie Passwörter, und es zählen nur Datenbanken im eigenen MariaDB des alten Servers. Wurde keine gefunden, beginnen die Zeilen mit den Datenbanken der Site unter demselben Namen; ändere den alten Namen, wo er abweicht (alte Namen dürfen Großbuchstaben und `-` enthalten). Eine Site ohne Datenbanken, etwa eine statische, beginnt ohne Zeile, und eine leere Zeile wird ausgelassen. Für eine Datenbank, die die Site noch nicht hat, wähle **Neu anlegen**: Sie wird nach der alten benannt (`shop-live` wird zu `shop_live`) und beim Start des Imports mit einem gleichnamigen Benutzer angelegt. Das Panel zeigt das Passwort dieses Benutzers einmal; trag es in die Konfiguration der Site ein (bei WordPress erledigt das Schritt 5). Die Dumps werden kurz danach in die Datenbanken geladen.
3. **Eigenes nginx.** Direktiven der alten Site werden einmal zur Prüfung gezeigt. Prüf jede Zeile und speichere sie dann; sie wirken sofort.
4. **Letzter Abgleich.** Führ den Import kurz vor der DNS-Umstellung noch einmal aus. Wähle dann **Importierte Dateien als Web-Root verwenden**.
5. **WordPress-Datenbank.** Bei einer Site, in der der Scan WordPress gefunden hat, zeigt die Karte **WordPress-Datenbank** `DB_NAME`, `DB_USER` und `DB_HOST` aus der importierten `wp-config.php` und schlägt die Datenbank vor, in die der Import kopiert hat, samt ihrem Benutzer. **In wp-config.php schreiben** gibt diesem Benutzer ein neues Passwort und schreibt Datenbank, Benutzer, `localhost` und Passwort als Site-Benutzer in die Datei. Das Passwort wird nirgends gezeigt; alles andere, was sich als dieser Benutzer anmeldet, braucht ebenfalls ein neues. Die vorherige Datei bleibt als `~/.hostashi/import/wp-config-<Zeit>.php` erhalten, außerhalb des Web-Roots.
6. **DNS-Umstellung.** Das Panel zeigt die Einträge, die für jede Domain zu setzen sind: Richte sie auf diesen Server und entferne alle anderen `A`- und `AAAA`-Einträge. Es fragt alle Nameserver der Zone jeder Domain direkt, damit der Cache eines Resolvers die Prüfung nicht verzögert, und sobald alle die Domains hierher zeigen, holt es das Zertifikat und schaltet HTTPS ein. Setz lange DNS-TTLs einen Tag vorher auf 300 Sekunden herunter, damit die Umstellung schnell geht.
7. **Site aufräumen.** Läuft die Site von diesem Server, listet die Karte **Aufräumen** am Ende, was der Import im Home-Verzeichnis der Site hinterlassen hat: die Datenbank-Dumps in `cloudpanel-import-db`, das Web-Root von vor dem Import (`htdocs-before-import-<Zeit>`) sowie importierte Dateien, die nie zum Web-Root gemacht wurden, und die Kopien von `wp-config.php` aus Schritt 5. Gelistet werden nur diese Namen; das Web-Root und die anderen Dateien der Site nie. Nicht genutzte importierte Dateien sind zu Beginn nicht angehakt, weil sie vielleicht noch auf Schritt 4 warten. Tipp den Namen der Site ein, um die angehakten Einträge endgültig zu löschen. Die Dumps enthalten eine vollständige Kopie der alten Datenbanken, behalte sie also nicht länger als nötig.

## Node.js-, Python- und Reverse-Proxy-Sites {#nodejs-python-and-reverse-proxy-sites}

- Eine **Node.js**-Site wird zu einer Node.js-Site. Sie bekommt die neueste auf diesem Server installierte Node.js-Linie (installier vorher eine auf der Node.js-Seite) oder eine andere Linie deiner Wahl. Ihre App bekommt einen neuen Port in `PORT` und bleibt gestoppt, bis du nach dem letzten Abgleich den Startbefehl im Tab **App › Web** der Site setzt. Der alte Prozessmanager, zum Beispiel pm2, wird nicht übernommen.
- Eine **Python**-Site wird zu einer Python-Site. Sie bekommt die neueste auf diesem Server installierte Python-Linie (installier vorher eine unter **Python-Versionen**) oder eine andere Linie deiner Wahl; die alte Version wird nicht gescannt. Hostashi legt `~/.venv` an. Die App bekommt einen neuen Port in `PORT` und bleibt gestoppt. Installier nach dem letzten Abgleich die Pakete per SSH in `~/.venv` (der Plan nennt `requirements.txt` oder `pyproject.toml`, wenn der Scan eine gefunden hat) und setz dann den Startbefehl im Tab **App › Web** der Site. Der alte Prozessmanager wird nicht übernommen.
- Eine **Reverse-Proxy**-Site wird zu einer Reverse-Proxy-Site mit demselben Ziel. Sie hat hier kein Linux-Konto, es gibt also keine Dateien, Datenbanken, Cronjobs oder SSH-Schlüssel umzuziehen: Überspring Schritt 2. Ein Ziel auf dem alten Server selbst, etwa `127.0.0.1`, lässt sich nicht übernehmen. Das Zertifikat eines `https`-Ziels wird geprüft; schalte die Prüfung in den Einstellungen der Site aus, wenn das Ziel ein selbst signiertes Zertifikat nutzt.

## 5. Aufräumen {#5-clean-up}

Wenn jede Site umgestellt und aufgeräumt ist (Schritt 7 oben):

- **Alten Server vergessen** im Panel, und auf dem alten Server die Zeile in `authorized_keys` und den nur lesenden Datenbankbenutzer entfernen.
- Den alten Server abschalten.

Die eigenen Panel-Benutzer von CloudPanel und seine Backups werden nicht übernommen: Lade die Leute neu ein ([Benutzer und Rollen](Users-and-roles.md)) und richte auf dem neuen Server [Backups](Backups.md) ein.
