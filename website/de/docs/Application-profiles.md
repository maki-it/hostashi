---
tags:
  - Sicherheit
  - WordPress
  - PHP
source_hash: 3ee32978933c
---

# Anwendungsprofile und Härtung

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Ein Anwendungsprofil sagt dem Panel, was auf einer statischen oder PHP-Site läuft, zum Beispiel WordPress oder Laravel. Das Profil bringt Härtungsregeln mit: nginx beantwortet Anfragen nach Dateien, die nie öffentlich sein sollen, mit 404, bevor die Dateien der Site oder PHP sie sehen. Du wählst das Profil beim Anlegen einer Site und kannst es später im Tab **Sicherheit › Härtung** der Site ändern.

![Der Tab „Härtung“ einer WordPress-Site](images/site-hardening.png)

## Die Profile {#the-profiles}

| Profil | Braucht PHP | Liefert aus | Regeln außer gesperrten Dumps und Backups |
|--------|-------------|-------------|-------------------------------------------|
| Static site | – | `htdocs` | keine |
| Generic PHP | beliebig | `htdocs` | keine |
| WordPress | 7.4 | `htdocs` | kein PHP in `wp-content/uploads`, `xmlrpc.php` und `readme.html` gesperrt, `wp-login.php` mit Ratenlimit und von fail2ban überwacht ([Firewall](Firewall.md#blocked-after-failed-logins)) |
| WooCommerce | 7.4 | `htdocs` | wie WordPress |
| Laravel | 8.2 | `htdocs/public` | keine |
| Symfony | 8.2 | `htdocs/public` | keine |
| Shopware 6 | 8.2 | `htdocs/public` | keine |
| TYPO3 | 8.2 | `htdocs/public` | kein PHP in `fileadmin` und `typo3temp` |
| Drupal | 8.3 | `htdocs/web` | kein PHP in `sites/default/files` |

TYPO3 hat absichtlich keine PHP-Datei mit Ratenlimit: Backend- und Frontend-Login laufen über `index.php`, und TYPO3 begrenzt fehlgeschlagene Logins pro Adresse schon selbst (standardmäßig 5 in 15 Minuten im Backend, 10 im Frontend). Ein Limit auf `index.php` würde jeden Besucher ausbremsen.

Der Ordner, den ein Profil ausliefert, gilt nur für neue Sites. Ein Profilwechsel bei einer bestehenden Site ändert nie ihre Dateien oder ihr Web-Root.

## Profil für eine neue Site wählen {#choose-a-profile-for-a-new-site}

Wähle unter **Hosting → Sites → Neue Site** bei einer PHP-Site unter der PHP-Version die **Anwendung**. Das Panel lehnt eine PHP-Version ab, die älter ist, als das Profil braucht. Ohne Auswahl bekommt eine PHP-Site *Generic PHP*, und eine statische Site startet immer mit *Static site*.

![Die Anwendung einer neuen Site wählen](images/site-new-profile.png)

## Profil oder Regeln ändern {#change-the-profile-or-its-rules}

1. Öffne die Site und geh zum Tab **Sicherheit › Härtung**.
2. Wähle ein **Profil**. Seine Regeln füllen das Formular, und seine Hinweise erscheinen darunter.
3. Ändere die Regeln, wenn die Site das braucht, zum Beispiel `xmlrpc.php` aus **Gesperrte Dateien** entfernen, wenn die WordPress-App oder Jetpack es brauchen.
4. Klick auf **Profil und Regeln speichern**. nginx nutzt die neuen Regeln sofort.

Das Panel speichert nur, was vom Profil abweicht. Ändert eine spätere Hostashi-Version ein Profil, behält eine Site ihre eigenen Änderungen und bekommt den Rest. Das Abzeichen *Weicht vom Profil ab* zeigt, dass die Site Änderungen hat; **Regeln des Profils nutzen** verwirft sie.

### Server-Block ansehen {#see-the-server-block}

**Server-Block zeigen** unter den Regeln zeigt die nginx-Konfiguration, die die Site mit dem gewählten Profil und den Regeln im Formular bekommt, noch bevor du speicherst. Sie ändert sich, während du das Formular bearbeitest. Das Panel erzeugt sie mit denselben Vorlagen wie der Server, sie ist aber nur lesbar und speichert nichts. Pfade unter `/placeholder`, etwa das Web-Root, der PHP-Socket und das Zertifikat, stehen für die echten Pfade des Servers. Der Passwortschutz zeigt seine Regeln, aber nie die Benutzer oder ihre Passwort-Hashes. Eigene Snippets, die ins Home-Verzeichnis der Site zeigen, fehlen mit einem Hinweis. Eine Site im Wartungsmodus oder ausgeschaltet wird so gezeigt, wie sie ausgeliefert wird, wenn sie wieder online ist. Alle, die die Site sehen dürfen, können ihn öffnen; die API-Route ist `POST /api/v1/sites/{name}/profile/preview`.

![Der Server-Block einer WordPress-Site](images/site-hardening-preview.png)

## Die Regeln {#the-rules}

| Regel | Was nginx macht |
|-------|-----------------|
| **Dumps, Backups, Logs, Datenbanken, Schlüssel und Editor-Kopien sperren** | 404 für Dateien mit der Endung `.sql`, `.sql.gz`, `.sql.bz2`, `.sql.xz`, `.sql.zst`, `.dump`, `.bak`, `.backup`, `.old`, `.orig`, `.save`, `.swp`, `.swo`, `~`, `.log`, `.env`, `.ini`, SQLite-Datenbanken (`.sqlite`, `.sqlite3`, `.db`) oder private Schlüssel (`.pem`, `.key`, `.p12`, `.pfx`), überall unter dem Web-Root |
| **Gesperrte Dateiendungen** | 404 für Dateien mit diesen Endungen, überall unter dem Web-Root, zum Beispiel `.sh`, `.exe` oder `.tar.gz`; in allen mitgelieferten Profilen leer |
| **Gesperrte Ordner** | 404 für alles in diesen Ordnern |
| **Gesperrte Dateien** | 404 für diese Dateien |
| **Ordner ohne PHP** (PHP-Sites) | eine `.php`-Datei in diesen Ordnern läuft nie, sie bekommt 404; andere Dateien werden wie bisher ausgeliefert |
| **PHP-Dateien mit Ratenlimit** (PHP-Sites) | höchstens 12 Anfragen pro Minute und Adresse, 10 weitere auf einmal, danach 429 |

Pfade sind relativ zum Web-Root, einer pro Zeile, höchstens 20 pro Liste, zum Beispiel `wp-content/uploads`. Sie dürfen Buchstaben, Ziffern, `.`, `_` und `-` enthalten, getrennt durch `/`.

Gesperrte Dateiendungen beginnen mit einem Punkt und enthalten Kleinbuchstaben, Ziffern und Punkte, höchstens 16 Zeichen und 20 Endungen; Groß- und Kleinschreibung in der Adresse spielt keine Rolle. Sie sind standardmäßig nicht gesperrt, weil viele Sites solche Dateien als Download anbieten; füg eine Endung nur hinzu, wenn die Site das nie tut. Übrig gebliebene Backup-Archive wie `.zip` oder `.tar.gz` im Web-Root sind ein häufiges Datenleck. PHP-Endungen (`.php`, `.phtml`, `.phar`) lassen sich so nicht sperren, weil sonst die ganze Site mit 404 antworten würde: Nimm dafür **Ordner ohne PHP**.

Versteckte Dateien und Ordner wie `.git`, `.env` oder `.htaccess` sind immer mit 404 gesperrt, egal welches Profil. nginx liest keine `.htaccess`-Dateien, Regeln darin wirken also nicht. `/.well-known` bleibt offen, damit Let's Encrypt und andere Prüfungen weiter funktionieren.

## KI-Crawler {#ai-crawlers}

KI-Crawler können eine Site mit sehr vielen Anfragen belasten, etwa wenn sie jede Kombination eines Suchformulars oder einer Filterliste durchprobieren. Jede dieser Seiten läuft durch PHP, und der [Seiten-Cache](Page-cache.md) hilft nicht, weil jede Kombination eine neue Adresse ist. **KI-Crawler** in der Härtungskarte legt fest, was nginx mit ihnen macht:

| Auswahl | Was nginx macht |
|---------|-----------------|
| **Wie alle anderen behandeln** (Standard) | keine eigene Regel |
| **Bremsen** | alle KI-Crawler zusammen höchstens 60 Anfragen pro Minute an die Site, 10 weitere auf einmal, danach 429; Antworten in KI-Suchen bleiben möglich |
| **Sperren** | 403 für KI-Crawler; die Site taucht dann auch nicht mehr in den KI-Suchen dieser Anbieter auf |

Hostashi erkennt sie am Namen in ihrem User-Agent: `GPTBot`, `OAI-SearchBot`, `ChatGPT-User`, `ClaudeBot`, `Claude-User`, `Claude-SearchBot`, `anthropic-ai`, `PerplexityBot`, `Perplexity-User`, `CCBot`, `Bytespider`, `Amazonbot`, `meta-externalagent`, `meta-externalfetcher`, `cohere-ai`, `Diffbot`, `DuckAssistBot`, `MistralAI-User` und `YouBot`. Die Liste kommt mit Hostashi und wird mit den Releases aktualisiert. Normale Besucher und Suchmaschinen wie Googlebot oder Bingbot sind nie betroffen.

- `robots.txt` und Let's-Encrypt-Prüfungen bleiben immer erreichbar, damit Crawler die Regeln der Site weiter lesen können.
- Crawler, die sich als Browser ausgeben, erkennt die Regel nicht. Dagegen hilft ein CDN oder die [Firewall](Firewall.md).
- Die Auswahl gehört zu den Regeln des Profils: Eigene Profile können sie setzen (`aiCrawlers: limit` oder `block` im YAML), und der User der Site darf sie für die eigene Site ändern.
- Sie gilt für statische und PHP-Sites. Reverse-Proxy- und App-Sites haben keine Härtungsregeln.

Hat die Site eine eigene `robots.txt`, ist ein `Disallow` für Such- und Filteradressen zusätzlich der höfliche Weg. Crawler lesen sie aber erst nach einiger Zeit neu, und nicht jeder hält sich daran.

## Eigene Profile {#own-profiles}

Admins können eigene Profile erstellen, zum Beispiel ein WordPress-Profil, das zusätzlich `readme.html` sperrt, oder ein statisches Profil, das `htdocs/dist` ausliefert. Ein eigenes Profil hat dieselben Werte wie ein mitgeliefertes und keinen nginx-Text.

**Für:** Admins. Alle, die eine Site anlegen oder ändern dürfen, können ein eigenes Profil wählen.
{ .hs-for }

![Die Liste der Anwendungsprofile](images/profiles.png)

### Profil kopieren {#copy-a-profile}

1. Geh zu **Hosting → App-Profile**.
2. Klick auf **Kopieren** neben dem Profil, von dem du ausgehen willst.
3. Gib der Kopie einen **Namen** (bis zu 40 Kleinbuchstaben, Ziffern und Bindestriche, beginnend mit einem Buchstaben; die Namen mitgelieferter Profile sind vergeben) und einen **Titel**.
4. Ändere die Werte: den Site-Typ, die niedrigste PHP-Version, den Web-Root-Ordner, die Seiten-Cache-Vorgabe, die Härtungsregeln, vorgeschlagene Cronjobs und die Checkliste.
5. Klick auf **Profil hinzufügen**.

![Das WordPress-Profil kopieren](images/profile-copy.png)

Eigene Profile erscheinen nach den mitgelieferten unter **Neue Site** und im Tab **Sicherheit › Härtung** der Site. Statische Profile werden für statische Sites angeboten.

### Eigenes Profil ändern oder löschen {#change-or-delete-an-own-profile}

**Ändern** speichert neue Werte. Sites, die das Profil nutzen, bekommen seine neuen Härtungsregeln sofort und behalten ihre eigenen Änderungen. Der Web-Root-Ordner gilt nur für danach angelegte Sites. Der Name lässt sich nicht ändern, und der Site-Typ nicht, solange Sites das Profil nutzen.

**Löschen** geht nur, solange keine Site das Profil nutzt; das Panel nennt die Sites, die es noch tun. Gib ihnen vorher im Tab „Härtung“ ein anderes Profil. Mitgelieferte Profile lassen sich weder ändern noch löschen.

Jede Änderung eines eigenen Profils steht im [Audit-Log](Audit-log.md) als `profile.create`, `profile.import`, `profile.update` oder `profile.delete`.

### Als YAML exportieren und importieren {#export-and-import-as-yaml}

**Als YAML exportieren** lädt ein Profil, mitgeliefert oder eigen, als `hostashi-profile-<name>.yaml` herunter:

```yaml
version: 1
name: agency-wp
title: Agency WordPress
type: php
minPhp: "8.2"
hardening:
  configFiles: true
  noPhpDirs:
    - wp-content/uploads
  denyFiles:
    - xmlrpc.php
    - readme.html
  limitFiles:
    - wp-login.php
  denyExtensions:
    - .sh
pageCache: wordpress
checklist:
  - Install the agency's plugin set.
```

Zum Importieren klick auf **YAML importieren**, wähl die Datei oder füg sie ein und klick auf **Profil importieren**. Das Panel lehnt eine Datei ohne `version: 1` ab, ebenso eine mit Feldern, die es nicht kennt (etwa nginx-Text), mit mehr als einem Dokument oder größer als 64 KiB, und jeden Wert, den es auch im Formular ablehnen würde. Der Name darf nicht vergeben sein: Ändere ihn im Textfeld, um ein Profil ein zweites Mal zu importieren.

![Ein Profil importieren](images/profile-import.png)

Auf der Kommandozeile geht dasselbe über `hostashi api`; ein Token braucht den Scope `settings:write`, um Profile zu ändern:

```sh
hostashi api sites export-profile agency-wp > agency-wp.yaml
jq -Rs '{yaml: .}' agency-wp.yaml | hostashi api sites import-profile -d -
```

Eigene Profile enthalten keine nginx-Snippets. Für zusätzliche nginx-Regeln fügt ein Admin im Tab **Betrieb › nginx** der Site ein eigenes Snippet hinzu.

## WordPress {#wordpress}

Installieren, Aktualisieren und Umziehen von WordPress steht auf einer eigenen Seite: [WordPress](WordPress.md).
