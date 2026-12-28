---
tags:
  - Sites
source_hash: a6909260b953
---

# Sites

**Für:** Panel-Admins und Manager. Benutzer sehen und ändern nur die Sites, die ihnen zugewiesen wurden.
{ .hs-for }

Eine Site ist alles, was für eine Gruppe von Domains antwortet: die Webserver-Konfiguration, das Zertifikat und bei den meisten Typen ein eigener Linux-Benutzer mit Home-Verzeichnis, eigene PHP-, Node.js- oder Python-Prozesse, Cron-Jobs, SSH-Zugang und Limits. Sites können die Dateien der anderen nicht lesen.

![Die Seite Sites mit sechs Beispiel-Sites](images/sites.png)

## Site-Typen {#site-types}

| Typ | Für | Linux-Benutzer und Dateien |
|-----|-----|----------------------------|
| **PHP** | WordPress, Laravel, TYPO3 und andere PHP-Software | ja |
| **Statisch** | HTML, CSS und JavaScript, zum Beispiel der Build eines Static-Site-Generators oder eine Single-Page-App | ja |
| **Node.js** | eine App wie Next.js, Nuxt oder Express, die dauerhaft läuft; Anfragen gehen an ihren Port | ja |
| **Python** | eine Django-, Flask- oder FastAPI-App, die dauerhaft aus ihrer eigenen Umgebung läuft; Anfragen gehen an ihren Port | ja |
| **App** | ein eigenes Programm, zum Beispiel ein Go- oder Rust-Dienst, das dauerhaft läuft; Anfragen gehen an seinen Port | ja |
| **Reverse Proxy** | jede Anfrage an einen anderen Webserver weitergeben, zum Beispiel an eine App in deinem Netzwerk | nein |
| **Weiterleitung** | jede Adresse auf eine andere umleiten, zum Beispiel eine alte Domain auf die neue | nein |

Eine Site ohne Linux-Benutzer hat keine Dateien, Cron-Jobs, keinen SSH-Zugang und keine Limits. [Site-Typen](Site-types.md) beschreibt jeden Typ und wie du ihn später änderst.

Um nur die Sites eines Typs zu sehen, wähle ihn im Typ-Filter über der Liste. Bei PHP, Node.js und Python bietet er auch jede genutzte Version an, zum Beispiel **PHP 8.4**. Unter **Server → Runtimes** führt die Zahl der Sites neben einer Version zur Liste mit diesem Filter. Der Filter steht in der Adresse, du kannst ihn also als Lesezeichen speichern.

## Site anlegen {#create-a-site}

1. Öffne **Hosting → Sites** und wähle **Neue Site**.
2. **Domains:** eine pro Zeile. Die erste ist die Hauptdomain.
3. **Name:** wird aus der ersten Domain vorausgefüllt (`www.shop.example.com` wird zu `shop-example`), bis du einen eigenen eintippst. 2 bis 32 Zeichen, Kleinbuchstaben, Ziffern, `_` und `-`. Bei Sites mit Dateien ist der Name auch der Linux-Benutzer und das Home-Verzeichnis, `/home/<name>`, und lässt sich später nicht ändern.
4. **Anzeigename (optional):** freier Text bis 64 Zeichen, den das Panel statt des Namens zeigt. Er wird mit der ersten Domain ohne `www.` vorausgefüllt und lässt sich später ändern, siehe [Site umbenennen](#rename-a-site).
5. **Typ:** siehe Tabelle oben. Bei PHP wählst du die Version; aufgeführt sind nur installierte Versionen (weitere unter **Server → Runtimes › PHP**).
   Bei PHP wählst du außerdem die **Anwendung**, etwa WordPress oder Laravel. Sie bringt die Härtungsregeln mit, siehe [App-Profile](Application-profiles.md).
6. **HTTPS mit einem Zertifikat von Let's Encrypt:** lass es an. Die Domains müssen schon auf diesen Server zeigen, siehe [Domains und HTTPS](Domains-and-HTTPS.md).
7. Hat der Server mehr als einen Storage-Pool, wähle, wo das Home-Verzeichnis der Site liegt. Ein Admin kann die Site später [in einen anderen Pool umziehen](Moving-a-site.md).

Wähle **Site anlegen**. Das Panel öffnet die neue Site; sie ist sofort live. Bis das Zertifikat da ist, antwortet sie über HTTP.

Lade deine Dateien per SFTP ([SSH und SFTP](SSH-and-SFTP.md)) oder mit dem [Dateimanager](File-manager.md) hoch. Bei PHP- und statischen Sites ist das Web-Root `/home/<name>/htdocs`; einen anderen Ordner stellst du im Tab **App › Web** der Site ein.

![Das Formular für eine neue Site](images/site-new.png)

## Die Tabs einer Site {#the-tabs-of-a-site}

Die Tabs sind in der Leiste oben auf der Site gruppiert.

| Gruppe › Tab | Was du dort machst |
|--------------|--------------------|
| **Übersicht** | Zustand, Anzeigename, [Notizen](#notes), letztes [Backup](Backups.md), [Kopie und Staging](Staging-and-copies.md), [Umzug in einen anderen Pool](Moving-a-site.md), Erreichbarkeit (aktivieren, deaktivieren), löschen |
| **Domains & HTTPS** › Domains, HTTPS | [Domains, Zertifikat und HSTS](Domains-and-HTTPS.md) |
| **App** › Web | Web-Root-Ordner, Fallback für Single-Page-Apps, Caching von Assets; die Einstellungen für App, Proxy oder Weiterleitung; Suchmaschinen (noindex); [Typ ändern](Site-types.md#change-the-type) |
| **App** › PHP | PHP-Version, [Einstellungen](PHP-settings.md) und [PHP bei Bedarf](PHP-on-demand.md) |
| **App** › WordPress | [WordPress installieren, aktualisieren und umziehen](WordPress.md) |
| **App** › Cache | der [Seiten-Cache](Page-cache.md) und der [Objekt-Cache](Object-cache.md) |
| **App** › Cron | [geplante Jobs](Cron-jobs.md) |
| **Dateien** › Dateimanager, Git-Deploy | der [Dateimanager](File-manager.md); [Deploys aus einem Git-Repository](Git-deploy.md), Rollbacks und der Webhook |
| **Sicherheit** › Zugriff, Härtung, Sicherheits-Header, Virenscan, SSH & SFTP | [IP-Regeln und Passwortschutz](Access-protection.md), [Härtungsregeln](Application-profiles.md), [Sicherheits-Header](Security-headers.md), [Virenscan](Virus-scan.md), [Schlüssel für die Anmeldung als Benutzer der Site](SSH-and-SFTP.md) |
| **Betrieb** › Nutzung, Dienste, Limits, Logs, Echte IP, nginx | [CPU, Arbeitsspeicher, Speicherplatz und Traffic](Site-usage.md), die Dienste der Site (Admins), [Limits](Limits.md), [Logs](Site-logs.md), die [echte Adresse der Besucher](Real-visitor-address.md), eigene nginx-Direktiven (Admins) |

Tabs, die für den Typ einer Site nicht gelten, werden nicht angezeigt: PHP, WordPress und Cache nur bei Sites mit PHP, WordPress nur, wenn das Web-Root leer ist oder WordPress enthält.

Um mehrere Sites auf einmal zu bearbeiten, etwa eine ganze Auswahl zu sichern oder ihren Seiten-Cache zu leeren, siehe [Massenaktionen](Bulk-actions.md).

## Site umbenennen {#rename-a-site}

Öffne die Site, wähle in ihrem Kopf **Aktionen → Umbenennen …**, trag den **Anzeigenamen** ein und wähle **Anzeigename speichern**. Das Panel zeigt ihn dann in der Site-Liste und als Seitentitel; **Anzeigename entfernen** kehrt zum Namen zurück.

Der Name, den du beim Anlegen gewählt hast, bleibt der Systemname der Site: der Linux-Benutzer, das Home-Verzeichnis `/home/<name>`, die SSH- und SFTP-Anmeldung und der Name in [API und Kommandozeile](Command-line.md). Die Seite der Site zeigt ihn immer neben dem Anzeigenamen. Den Anzeigenamen zu ändern, ändert nichts auf dem Server und braucht keinen Neustart.

Der Anzeigename ist reiner Text: bis zu 64 Zeichen, keine Zeilenumbrüche und keine Steuerzeichen.

![Die Karte Umbenennen einer Site mit Anzeigename](images/site-rename.png)

## Notizen {#notes}

Die **Übersicht** einer Site enthält Notizen für Ansprechpartner und Besonderheiten, etwa wen man vor einem großen Update fragt. Es gibt zwei:

- **Interne Notiz:** Admins und Manager lesen und schreiben sie. Agenturen und Benutzer sehen sie nicht.
- **Agentur-Notiz:** Admins, Manager und die [Agentur](Users-and-roles.md#what-an-agency-may-do) der Site lesen und schreiben sie. Benutzer sehen sie nicht.

Wähle **Notiz hinzufügen** oder **Notiz bearbeiten**, schreibe und wähle **Notiz speichern**; eine leere Notiz wird entfernt. Eine Notiz ist Klartext mit bis zu 10.000 Zeichen. Webadressen (`https://…`) und E-Mail-Adressen werden zu Links, sonst wird nichts formatiert. Unter der Notiz steht, wer sie zuletzt geändert hat und wann. Das [Audit-Log](Audit-log.md) vermerkt jede Änderung mit der Länge der Notiz, nicht mit ihrem Text.

Schreib keine Passwörter in Notizen: Sie liegen unverschlüsselt in der Datenbank des Panels und ziehen beim [Umzug auf einen neuen Server](Moving-to-a-new-server.md) mit. Wird eine Site gelöscht, sind ihre Notizen weg; eine Kopie oder Staging-Site beginnt ohne sie.

In der Site-Liste zeigt ein Notiz-Symbol neben dem Namen, dass eine Site Notizen hat, die du lesen darfst. Fährst du mit der Maus darüber, siehst du die erste Zeile jeder Notiz.

![Die interne Notiz und die Agentur-Notiz einer Site](images/site-notes.png)

## Site deaktivieren {#disable-a-site}

Unter **Übersicht → Erreichbarkeit** zeigt **Deaktivieren** jedem Besucher eine Wartungsseite und stoppt das PHP der Site. Dateien, Datenbanken und Einstellungen bleiben. **Aktivieren** holt sie zurück.

### Eigene Wartungs- und Parkseiten {#your-own-maintenance-and-parking-pages}

Unter **Wartungsseiten** kannst du eine eigene Seite hochladen: eine `.html`-Datei oder eine `.zip`-Datei mit `index.html` auf oberster Ebene und den dazugehörigen CSS-, JavaScript-, Bild- und Schriftdateien. Schreib `%%DOMAIN%%` in das HTML, wo der Besucher die aufgerufene Domain sehen soll, zum Beispiel `<p>%%DOMAIN%%</p>`. Der Webserver setzt die besuchte Domain in Kleinbuchstaben ein, etwa `www.example.com`; internationalisierte Domains erscheinen in ihrer ASCII-Form (`xn--…`). Die Vorschau zeigt `example.com`. Der Platzhalter wird nur in HTML-Dateien ersetzt, nicht in CSS oder JavaScript.

## Site löschen {#delete-a-site}

Unter **Übersicht → Site löschen**. Das löscht die Site **mit ihren Dateien und Datenbanken** und lässt sich nicht rückgängig machen. Backups bleiben, bis du sie löschst oder sie ablaufen, siehe [Backups gelöschter Sites](Restore-a-backup.md#backups-of-deleted-sites).

Admins können die Backups im selben Schritt löschen: Hak **Backups der Site auch löschen** an. Das ist standardmäßig aus und erscheint nur, wenn die Site Snapshots hat. Der nächste Backup-Lauf entfernt jeden Snapshot der Site; bis dahin nimmt **Backups behalten** auf der Seite Backups das zurück. Einmal entfernt, lassen sich die Snapshots nicht wiederherstellen.

![Eine Site zusammen mit ihren Backups löschen](images/site-delete-backups.png)

Damit die Domains weiter antworten, kannst du sie im selben Schritt parken: Wähle die zu parkenden Domains und eine Parkseite. Domains, die du weglässt, sind danach frei. Siehe [Geparkte Domains](Parked-domains.md).
