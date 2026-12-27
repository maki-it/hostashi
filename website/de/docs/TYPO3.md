---
tags:
  - TYPO3
  - PHP
source_hash: d60201fb85b2
---

# TYPO3

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Läuft auf einer PHP-Site TYPO3, zeigt Hostashi es im Tab **App › TYPO3** der Site: die installierte Version, wartende Updates und das Ende des kostenlosen Supports. Dort leerst du auch die Caches, lässt den TYPO3-Scheduler von einem Cron-Job ausführen und sperrst das Backend. Der Tab erscheint von selbst, sobald Hostashi TYPO3 im Web-Root der Site oder im Ordner darüber findet, mit Composer oder als klassische Installation.

![Der Tab „TYPO3“](images/site-typo3.png)

Härtungsregeln für TYPO3 kommen aus dem [App-Profil](Application-profiles.md) der Site.

## Version und Updates {#version-and-updates}

Die Karte zeigt die installierte Version, das neueste Release derselben Hauptversion und wie lange diese Version kostenlose Updates bekommt. **Sicherheitsupdate** heißt, dass das installierte Release eine bekannte Sicherheitslücke hat, die ein neueres schließt.

Hostashi zeigt Updates nur an und installiert sie nicht. Installiere sie

- mit Composer, per [SSH](SSH-and-SFTP.md) oder mit einem [Git-Deploy](Git-deploy.md), oder
- bei einer klassischen Installation in TYPO3 selbst, unter **Admin Tools › Upgrade**.

Mach vorher ein [Backup](Backups.md) oder probiere das Update auf einer [Kopie der Site](Staging-and-copies.md) aus.

Sind die kostenlosen Updates einer Version ausgelaufen, schließen nur noch die kostenpflichtigen ELTS-Releases neue Sicherheitslücken. Das Panel zeigt dann eine Warnung. Ob du ELTS gekauft hast, weiß es nicht.

![Eine TYPO3-Version ohne kostenlose Updates](images/site-typo3-old.png)

Bei TYPO3 9 und älter wird die Version nicht angezeigt.

### Woher die Release-Daten kommen {#where-the-release-data-comes-from}

Läuft auf mindestens einer Site TYPO3, fragt das Panel etwa einmal am Tag `get.typo3.org` nach den Releases und Support-Daten der verwendeten Hauptversionen. Dieser Dienst sieht die IP-Adresse deines Servers und welche Hauptversionen du nutzt. Site-Name, Domain und genaue Version werden nicht gesendet. Antwortet er nicht, zeigt der Tab die letzte Antwort und wann sie abgerufen wurde.

## Caches leeren {#flush-the-caches}

**Caches leeren** führt den TYPO3-Befehl `cache:flush` aus und leert danach den [Seiten-Cache](Page-cache.md) der Site, wenn er an ist. Die nächsten Aufrufe sind langsamer, bis die Caches wieder gefüllt sind.

Um mehrere Sites auf einmal zu leeren, wähle sie in der Site-Liste aus und nimm **TYPO3-Caches leeren**, siehe [Massenaktionen](Bulk-actions.md). Sites ohne TYPO3 werden übersprungen.

## Scheduler ausführen {#run-the-scheduler}

Der TYPO3-Scheduler führt Aufgaben wie Indexieren oder Aufräumen aus, aber etwas muss ihn regelmäßig starten. Schalte **Scheduler alle 5 Minuten ausführen** ein, und das Panel legt dafür einen [Cron-Job](Cron-jobs.md) an. Der Job nutzt die PHP-Version der Site und folgt, wenn du sie änderst. Pausieren kannst du ihn unter **App › Cron**; gelöscht wird er, wenn du den Schalter hier ausschaltest.

Der Schalter ist nicht verfügbar,

- solange die TYPO3-Erweiterung `scheduler` nicht installiert ist, oder
- solange einer deiner eigenen Cron-Jobs schon `scheduler:run` ausführt. Lösche oder pausiere diesen Job zuerst, damit Aufgaben nicht doppelt laufen.

## Backend sperren {#lock-the-backend}

**Backend sperren** hält alle vom TYPO3-Backend fern, auch Administratoren, zum Beispiel während eines Upgrades oder Imports. Die Website bleibt online. Schalte es aus, um das Backend wieder zu öffnen. Eine Sperre, die auf der Kommandozeile gesetzt wurde, siehst du hier auch.

## Wenn etwas fehlschlägt {#when-something-fails}

Leeren und Sperren führen das Kommandozeilenwerkzeug von TYPO3 als eigener Benutzer der Site aus, höchstens 5 Minuten lang und pro Site immer nur einen Vorgang gleichzeitig. Meldet TYPO3 einen Fehler, zeigt der Tab ihn mit der Ausgabe von TYPO3 unter **Log anzeigen**. Meist liegt der Fehler in TYPO3 selbst, zum Beispiel an einer nicht erreichbaren Datenbank oder einer kaputten Erweiterung. Die Versionsangaben funktionieren trotzdem, weil dafür nur Dateien gelesen werden.
