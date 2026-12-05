---
tags:
  - Erste Schritte
  - Installation
  - Server-Admin
source_hash: 6cac3d9f4ee8
---

# Installation

**Für:** Server-Admins (braucht root auf dem Server).
{ .hs-for }

Hostashi wird auf einem **frischen** Server installiert und richtet alles, was es braucht, selbst ein: nginx, PHP-FPM, MariaDB, fail2ban, eine Firewall, Disk-Quota und das Panel. Installiere es nicht auf einem Server, auf dem schon Websites laufen.

## Voraussetzungen {#requirements}

| Voraussetzung | Details |
|---|---|
| Betriebssystem | Debian 13 oder Ubuntu 26.04 LTS, frisch installiert |
| Architektur | amd64 oder arm64 |
| Root-Dateisystem | ext4, wenn du Speicherlimits pro Site willst (andere Dateisysteme funktionieren ohne sie) |
| Zugang | SSH als root oder ein Benutzer mit `sudo` |
| Netzwerk | Ports 22, 80, 443 und der Panel-Port (standardmäßig 8443) erreichbar; siehe [Ports und Dateien](Ports-and-files.md) |

Der Installer bricht ab, wenn er einen anderen Webserver (Apache, Caddy, lighttpd) oder MySQL findet. Dann wird nichts geändert.

### Servergröße {#server-size}

Der Arbeitsspeicher wächst mit der Zahl der Sites, der Rest bleibt klein. Jede PHP-Site hält ihren eigenen PHP-FPM-Prozess am Laufen, der etwa 12 MB braucht, auch wenn niemand die Site besucht. Mit [PHP bei Bedarf](PHP-on-demand.md) brauchen ruhende Sites viel weniger (1,1 statt 4,2 GB bei 250 Sites). Hostashi selbst (Panel und Agent) braucht unter 150 MB, auch bei 1000 Sites. Gemessen auf einem Testserver mit ruhenden Sites:

| Sites | RAM der Dienste im Leerlauf | Empfohlener RAM | vCPU |
|---|---|---|---|
| bis 25 | 0,6 GB | 2 bis 4 GB | 2 |
| 50 | 0,9 GB | 4 GB | 2 |
| 100 | 1,5 GB | 4 bis 8 GB | 2 bis 4 |
| 250 | 3,3 GB | 8 GB | 4 |
| 500 | 6,2 GB | 16 GB | 4 bis 8 |
| 1000 | 12,2 GB | 24 bis 32 GB | 8 |

Die Empfehlung lässt Platz für Besucher: Jede laufende PHP-Anfrage braucht einen Worker mit etwa 30 bis 80 MB, bei großen Shops mehr. Gut besuchte Sites brauchen mehr RAM und CPU als in dieser Tabelle, ruhige weniger. Rechne 1,5 GB für den [Virenscan](Virus-scan.md) dazu und weitere 1,5 GB, wenn sein Echtzeit-Modus an ist.

Ein Server kann bis zu 2000 Sites haben. Bei vielen Sites dauert das Anlegen einer Site länger (etwa 8 Sekunden bei 1000 Sites), und Backups sichern mehrere Sites gleichzeitig. Die vollständige Messung steht im Repository unter `docs/performance-baseline.md`.

## Vorher: die Panel-Adresse {#before-you-start-the-panel-address}

Wähle einen Hostnamen für das Panel, etwa `panel.example.com`, und lege einen DNS-`A`-Eintrag (und `AAAA` für IPv6) an, der auf den Server zeigt. Hostashi holt während der Installation ein Let's-Encrypt-Zertifikat für diesen Namen, deshalb muss der Eintrag schon auflösen.

Ohne Hostnamen lauscht das Panel nur auf dem Server selbst (`127.0.0.1:8080`), und du erreichst es über einen SSH-Tunnel.

## 1. Ansehen, was sich ändern würde {#1-see-what-would-change}

Lade das Installationsskript herunter, lies es und führ es zuerst ohne `--yes` aus. Dann zeigt es nur seinen Plan:

```sh
curl -fsSLO https://get.hostashi.com/install.sh
less install.sh
sudo bash install.sh --panel-domain panel.example.com
```

Das Skript fügt das apt-Repository von Hostashi hinzu (`get.hostashi.com/apt`), vertraut dessen Signaturschlüssel nur für dieses Repository, installiert das Paket `hostashi` und startet den mitgelieferten Installer. Es nimmt jede [Installer-Option](#installer-options) an.

## 2. Installieren {#2-install}

```sh
sudo bash install.sh --yes --panel-domain panel.example.com
```

Am Ende gibt es ein **einmaliges Setup-Token** aus, das 24 Stunden gilt. Heb es für die erste Anmeldung auf.

Erneutes Ausführen ist unbedenklich: Der Installer ändert nur, was noch nicht eingerichtet ist, und meldet `Nothing to do.`, wenn alles passt. Schlägt ein Schritt fehl, beheb die Ursache und führ denselben Befehl noch einmal aus. Spätere Updates kommen mit `sudo apt upgrade`; siehe [Updates über das Paket](#updates-with-the-package).

Der Installer erzeugt außerdem die Locales `en_US.UTF-8` und `de_DE.UTF-8` (die Sprachen des Panels), damit Site-Code wie TYPO3 oder PHPs `setlocale()` sie findet. Er aktiviert sie in `/etc/locale.gen` und lässt andere Locales dort, wie sie sind; um eine weitere hinzuzufügen, entferne in dieser Datei das Kommentarzeichen davor und führ `sudo locale-gen` aus.

### Ohne das apt-Repository {#without-the-apt-repository}

Um ein selbst gebautes Binary zu installieren (siehe [CONTRIBUTING.md](https://github.com/maki-it/hostashi/blob/main/CONTRIBUTING.md)), kopiere es zusammen mit dem Ordner `packaging/` des Repositorys auf den Server und starte den Installer direkt. `plan` zeigt, was sich ändern würde, `apply --yes` führt es aus:

```sh
sudo ./packaging/install.sh plan --binary ./hostashi --panel-domain panel.example.com
sudo ./packaging/install.sh apply --yes --binary ./hostashi --panel-domain panel.example.com
```

### Neustart für Disk-Quota {#reboot-for-disk-quota}

Beim ersten Lauf bereitet der Installer Disk-Quota vor und bittet um **einen Neustart**:

```text
REBOOT REQUIRED: disk quota is prepared and becomes active after one reboot.
```

Er startet nie selbst neu. Starte neu, wenn es dir passt, und führ den Installer danach noch einmal aus, um zu prüfen, dass die Quota aktiv ist.

Ist `/home` ein eigenes Dateisystem (eine zweite Disk oder ein eigenes Volume), überlässt der Installer die Quota dir und sagt das am Ende. Aktiviere dort Projekt-Quota wie bei den [Storage-Pools](Command-line.md#storage-pools) beschrieben (ext4: `tune2fs -O project,quota -Q prjquota` im ausgehängten Zustand, dann `prjquota` in `/etc/fstab`); der Agent setzt die Limits durch, sobald es damit eingehängt ist.

## 3. Erste Anmeldung {#3-first-login}

Am Ende gibt der Installer einen einmaligen Link mit dem Setup-Token aus:

```text
First login: open this link to create the administrator (one-time, valid 24 hours):
  https://panel.example.com:8443/#/setup/3f9c…
```

Öffne ihn, wähle einen Benutzernamen und ein Passwort und lege das erste Admin-Konto an. Das Token steht hinter dem `#`, deshalb schickt der Browser es nie an den Server, und das Panel entfernt es aus der Adresszeile. Hast du das Token verloren, gib es auf dem Server erneut aus und öffne `https://panel.example.com:8443/#/setup/<token>` oder tipp es ein:

```sh
sudo hostashi setup-token
```

## Panel ohne Port {#panel-without-a-port}

Um das Panel als `https://cp.example.com/` statt `https://cp.example.com:8443/` zu öffnen, installiere mit Port 443:

```sh
sudo bash install.sh --yes --panel-domain cp.example.com --panel-port 443
```

Leg vorher einen DNS-Eintrag für den Namen an, der auf den Server zeigt (`A` und `AAAA` für IPv6), damit Let's Encrypt ihn prüfen kann. nginx liefert das Panel dann auf Port 443 neben den Sites aus und unterscheidet sie am Hostnamen. Dieser Name lässt sich danach nicht mehr für eine Site oder eine geparkte Domain verwenden.

Um einen installierten Server zwischen 8443 und 443 umzustellen, führ den Installer erneut mit dem anderen `--panel-port` aus. Der Installer ändert die Einstellungen und die Firewall und startet das Panel neu.

Gut zu wissen:

- Die Panel-Allowlist (Seite Firewall) setzt auf Port 443 nginx durch, nicht die Firewall. Adressen außerhalb erreichen noch den TLS-Handshake und bekommen dann `403`. Auf Port 8443 verwirft die Firewall sie früher.
- Sperrt fail2ban eine Adresse wegen falscher Panel-Anmeldungen, erreicht sie während der Sperre auch die Sites auf diesem Server nicht. Das passiert auch auf 8443.
- Das Datenbank-Tool (Adminer) behält seinen eigenen Port 8444 und bleibt so ein vom Panel getrennter Origin.

## Installer-Optionen {#installer-options}

| Option | Bedeutung |
|--------|-----------|
| `--binary PATH` | Das zu installierende `hostashi`-Binary. Pflicht für `apply`. |
| `--panel-domain NAME` | Der Hostname, unter dem Benutzer das Panel öffnen, etwa `panel.example.com`, ohne `https://` und ohne Port. nginx liefert das Panel dort per HTTPS auf dem Panel-Port mit einem Let's-Encrypt-Zertifikat aus, deshalb braucht der Name einen DNS-Eintrag, der auf den Server zeigt. Nötig für Passkeys. Ohne ihn ist das Panel nur über einen SSH-Tunnel erreichbar. |
| `--panel-port PORT` | HTTPS-Port des Panels, standardmäßig `8443`. TCP und UDP müssen offen sein. `443` liefert das Panel auf dem Port der Sites unter seinem eigenen Hostnamen aus und braucht `--panel-domain`. Siehe [Panel ohne Port](#panel-without-a-port). |
| `--listen ADDR` | Wo der Panel-Prozess selbst lauscht, standardmäßig `127.0.0.1:8080`. |
| `--php-versions LIST` | Weitere PHP-Versionen von sury.org neben denen der Distribution, durch Kommas getrennt, etwa `8.3,7.4`. 7.4, 8.1 und 8.2 sind Legacy-Versionen. |
| `--firewall-allow PORT/PROTO` | Diesen Port zusätzlich zum Internet öffnen, etwa `3000/tcp`. Mehrfach möglich. |
| `--no-firewall` | Keine Hostashi-Firewall. Nur hinter einer Firewall des Anbieters verwenden. |
| `--no-db-tool` | Das Datenbank-Tool im Browser (Adminer auf Port 8444) nicht installieren. Auf einem Server, der es hat, entfernt der Installer es. |
| `--no-quota` | Keine Disk-Quota aktivieren. Sites haben dann kein Speicherlimit. |
| `--auto-update` | Neue Hostashi-Versionen ebenfalls automatisch installieren: unattended-upgrades holt sie zusammen mit den täglichen Sicherheitsupdates von `get.hostashi.com/apt`. Standardmäßig aus; dann installiert `sudo apt upgrade` sie. Jedes Update sichert vorher eine Kopie der Panel-Datenbank. Ein Admin kann es auch im Panel ein- und ausschalten (**System**, **Updates**), deshalb lässt ein späteres `apply` ohne die Option die Einstellung, wie sie ist. |
| `--malware-scan` | ClamAV aus der Distribution für den Virenscan installieren. Standardmäßig aus; ein Admin kann ihn später auch im Panel ein- und ausschalten, deshalb lässt ein späteres `apply` ohne die Option die Einstellung, wie sie ist. Ein Scan braucht während des Laufs etwa 1,5 GB RAM. |
| `--allow-untested` | Eine Betriebssystemversion akzeptieren, die nicht auf der Liste der unterstützten steht. |
| `--no-apt` | Keine Pakete installieren. Ein Schritt, der ein fehlendes Paket braucht, schlägt fehl und nennt es. Gedacht für Läufe aus dem Paket `hostashi`, das seine Abhängigkeiten mitbringt. |

### Gespeicherte Optionen und `upgrade` {#saved-options-and-upgrade}

Nach jedem erfolgreichen `apply` speichert der Installer seine Optionen (alle oben außer `--binary`, `--no-apt`, `--auto-update` und `--malware-scan`) in `/etc/hostashi/install.options`, eine pro Zeile, Eigentümer root, Rechte `0600`. `install.sh upgrade` führt `apply --yes --no-apt` mit diesen Optionen und dem Binary des Pakets `hostashi` erneut aus (`/usr/bin/hostashi` oder `--binary PATH`). Um eine Option zu ändern, führ `apply` mit den neuen Optionen erneut aus; die Datei zieht nach.

Der Installer lehnt eine Optionsdatei ab, die außer root jemand geschrieben haben könnte oder die etwas anderes als die obigen Optionen enthält.

### Updates über das Paket {#updates-with-the-package}

Die Seite Zustand und die Übersicht zeigen, wenn eine neuere Version im Hostashi-Repository liegt (aus apts Paketliste, die apt jeden Tag aktualisiert), und Admins bekommen pro neuer Version eine E-Mail. Auf einem so eingerichteten Server aktualisiert sich Hostashi von selbst, wenn ein neueres Paket `hostashi` installiert wird (`apt upgrade`). Bevor die neuen Dateien landen, stoppt das Paket das Panel und legt eine Kopie der Panel-Datenbank in `/var/lib/hostashi-installer/upgrade/` ab (die drei neuesten). Dann führt es `install.sh upgrade` aus, das Agent und Panel neu startet, und wartet bis zu 60 Sekunden, bis das Panel antwortet. Das Terminal zeigt jeden Schritt, der etwas ändert, bevor er läuft, danach seine Dauer, und am Ende, wie lange das ganze Upgrade gedauert hat; die vollständige Ausgabe geht nach `/var/log/hostashi-upgrade.log`. Während dpkg läuft, startet das Upgrade nie apt (apt würde auf die Sperre warten, die dpkg hält): Ein Schritt, der ein Paket bräuchte, schlägt sofort fehl und nennt es. Der Installer hat 15 Minuten; dauert er länger, wird er gestoppt, und der zuletzt angezeigte Schritt ist der, der hing.

Der Installer fügt außerdem die Suite `runtimes` desselben Repositorys hinzu (`/etc/apt/sources.list.d/hostashi-runtimes.sources`, signiert mit eigenem Schlüssel, `/usr/share/keyrings/hostashi-runtimes-keyring.asc`) und installiert das Paket `hostashi-runtimes`. Es enthält die festgelegten Node.js- und Python-Versionen als Daten, keinen Hostashi-Code; unattended-upgrades aktualisiert es täglich, sodass Patch-Releases der installierten Versionslinien ohne neue Hostashi-Version ankommen. Ein Pin (`/etc/apt/preferences.d/00hostashi-runtimes`) erlaubt dieser Suite nur dieses eine Paket. Ein Upgrade des Pakets `hostashi` installiert es direkt nach apt im Hintergrund (`hostashi-runtimes-install.service`); schlägt das fehl, versucht es `hostashi-runtimes-install.timer` einmal am Tag erneut, und `sudo systemctl start hostashi-runtimes-install.service` erledigt es sofort.

Schlägt das fehl, läuft das Panel so weit wie möglich wieder, und apt meldet einen Fehler; das Paket bleibt unkonfiguriert. Beheb die Ursache (das Log sagt, was fehlgeschlagen ist) und führ dann `sudo dpkg --configure -a` aus.

### Zurück zu einer älteren Version {#going-back-to-an-older-version}

Nutzt die ältere Version dasselbe Datenbankschema, geht apt selbst zurück: `sudo apt install --allow-downgrades hostashi=VERSION`. Unterscheidet sich das Schema, könnte das ältere Panel die Datenbank nicht öffnen. Dann stoppt das Paket den Downgrade, bevor sich etwas ändert, und nennt den Weg zurück:

```sh
sudo hostashi-rollback VERSION
```

Das stellt die Datenbankkopie wieder her, die das Paket beim Upgrade von `VERSION` angelegt hat, und installiert diese Version. Was seitdem im Panel geändert wurde, geht verloren; Sites, ihre Dateien und Datenbanken bleiben unberührt. Die aktuelle Datenbank bleibt als `before-rollback-<version>.db` neben den Kopien liegen. Ohne `VERSION` nimmt es die neueste ältere Version mit Kopie; `--deb FILE` installiert aus einem heruntergeladenen Paket statt aus apt, `--yes` überspringt die Rückfrage.

## Exit-Codes {#exit-codes}

| Code | Bedeutung |
|------|-----------|
| `0` | Fertig oder nichts zu tun. |
| `2` | Von den Prüfungen abgelehnt, bevor sich etwas geändert hat. Der Server ist unverändert. |
| `3` | Ein Schritt ist fehlgeschlagen. Beheb die Ursache und führ den Installer erneut aus. |
| `64` | Falsche Optionen. |

Der Installer schreibt ein Log nach `/var/log/hostashi-install.log`.
