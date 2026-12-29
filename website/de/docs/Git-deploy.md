---
tags:
  - Dateien
  - Git
  - Automatisierung
source_hash: 53f42bb0b6ca
---

# Git-Deploy

**Für:** Admins, Manager und Agenturen einer Site richten das Repository ein; alle, die die Site öffnen können, auch Benutzer, können deployen und zurückrollen.
{ .hs-for }

Eine Site kann ihre Dateien aus einem Git-Repository holen. Jeder Deploy holt den Branch, baut ihn in einem neuen Release-Ordner und schaltet die Site in einem Schritt darauf um. So sehen Besucher nie eine halb aktualisierte Site, und ein fehlgeschlagener Build geht nie live. Ältere Releases bleiben für ein Rollback.

Den Tab **Dateien › Git-Deploy** gibt es bei statischen, PHP-, Node.js-, App- und Python-Sites. Proxy- und Weiterleitungs-Sites haben keine eigenen Dateien und deshalb keinen Git-Tab.

![Der Tab Git einer Site](images/site-git.png)

## Repository einrichten {#set-up-a-repository}

Öffne den Tab **Dateien › Git-Deploy** der Site und füll das Formular aus.

![Ein Repository einrichten](images/site-git-setup.png)

| Feld | Bedeutung |
|------|-----------|
| **Adresse des Repositorys** | `https://…` für ein öffentliches Repository oder eines mit Token, `git@host:owner/repo.git` oder `ssh://…` für einen Deploy-Key. `http://`, `git://` und lokale Pfade werden abgelehnt. |
| **Zugriff** | ein öffentliches Repository, ein privates mit Zugriffstoken (HTTPS) oder ein privates mit Deploy-Key (SSH) |
| **Branch** | der zu deployende Branch, standardmäßig `main` |
| **Deploy-Verzeichnis** | der Ordner unterhalb des Home-Verzeichnisses, der das Live-Release ausliefert, meist `htdocs` |
| **Build-Befehle** | ein Befehl pro Zeile, im neuen Release als Benutzer der Site ausgeführt, in dieser Reihenfolge (höchstens 20). Ein fehlschlagender Befehl stoppt den Deploy. |
| **Geteilte Pfade** | Dateien und Ordner, die über Releases hinweg gleich bleiben, zum Beispiel `.env` oder `wp-content/uploads` (höchstens 32) |
| **Zu behaltende Releases** | wie viele frühere erfolgreiche Releases für Rollbacks bleiben, 2 bis 20 |
| **Zeitlimit für den Build in Minuten** | der Build wird gestoppt, wenn er länger läuft, 1 bis 60 |

**Vorlagen** füllen Build-Befehle und geteilte Pfade für Composer, Laravel, WordPress, Node.js (npm), eine mit npm gebaute statische Site und Python (pip) aus. Prüf und ändere sie, bevor du speicherst.

Der Build läuft als Linux-Benutzer der Site, innerhalb der Limits der Site, mit Node.js und Python der Site vorn im `PATH`. Er kann, was der Benutzer der Site über SSH kann, nicht mehr.

<div class="admonition note" markdown>
<p class="admonition-title">Geteilte Pfade sind wichtig</p>

Jeder Deploy startet mit den Dateien im Repository. Alles, was die Site im laufenden Betrieb in ihren eigenen Ordner schreibt, etwa Uploads oder Plugins, die WordPress installiert, ist nach dem nächsten Deploy weg, es sei denn, sein Pfad ist geteilt. Beim ersten Deploy wird eine geteilte Datei aus dem Repository (etwa eine Standard-`.env`) zum Ausgangspunkt; spätere Deploys behalten die geteilte Kopie.

</div>

### Zugriffstoken {#access-token}

Für ein privates Repository über HTTPS legst du beim Git-Host ein Token nur mit Lesezugriff an (GitHub: ein Fine-grained Token mit Lesezugriff auf die Inhalte des Repositorys; GitLab: ein Deploy-Token oder ein Project Access Token mit `read_repository`). GitLab braucht auch den Benutzernamen des Tokens, zum Beispiel `oauth2`. Das Token wird verschlüsselt gespeichert und nie wieder angezeigt. Es ist nur da, während das Repository geholt wird; die Build-Befehle laufen danach in einem eigenen Schritt ohne es. Nimm trotzdem ein Token mit Zugriff nur auf dieses eine Repository, nie ein persönliches Token mit mehr Rechten.

### Deploy-Key {#deploy-key}

Mit einem Deploy-Key erzeugt Hostashi einen Schlüssel für die Site. Kopiere ihn mit **Deploy-Key kopieren** und trag ihn im Repository als Deploy-Key nur mit Lesezugriff ein:

- GitHub, Gitea und Forgejo: **Settings → Deploy keys** des Repositorys,
- GitLab: **Settings → Repository → Deploy keys**.

**Deploy-Key ersetzen** erzeugt nach einer Bestätigung einen neuen; der alte Schlüssel funktioniert sofort nicht mehr, trag den neuen also gleich danach beim Git-Host ein.

### Host-Key bestätigen {#confirm-the-host-key}

Vor dem ersten Deploy über SSH muss das Panel den Host-Key des Git-Servers kennen, damit sich niemand dazwischen als dieser ausgeben kann. Klick auf **Host-Key auslesen**: Das Panel verbindet sich mit dem Server und zeigt den Fingerprint des Keys.

Die eigenen Adressen dieses Servers, Loopback und Link-Local-Adressen lehnt das Panel ab. Bei einem Git-Server in einem privaten Netz (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`) können nur Admins und Manager den Host-Key auslesen; eine Agentur bekommt „private_target“.

![Den Host-Key bestätigen](images/site-git-hostkey.png)

Vergleiche ihn mit dem Fingerprint, den der Git-Host veröffentlicht. Für GitHub, GitLab und Codeberg verlinkt das Panel deren Seite; für deinen eigenen Git-Server frag dessen Admin oder führ dort `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` aus. Klick nur dann auf **Passt: diesem Key vertrauen**, wenn er genau übereinstimmt.

Der Key bleibt, wenn du nur den Pfad des Repositorys änderst. Ein neuer Hostname braucht eine neue Bestätigung. Ändert sich der Key des Servers später, schlagen Deploys fehl, bis du den neuen bestätigst.

## Deployen {#deploy}

Klick auf **Jetzt deployen**. Der Lauf erscheint oben in der Liste, und die Liste aktualisiert sich während des Laufs von selbst. Pro Site läuft immer nur ein Deploy.

Jeder Lauf zeigt den Commit, seinen Autor und seine Nachricht, wer ihn gestartet hat (das Panel, ein API-Token oder der Webhook), wann, wie lange er gedauert hat und wie er geendet hat. **Live** markiert das Release, das die Site gerade ausliefert. **Log anzeigen** zeigt die Ausgabe des Holens und jedes Build-Befehls.

![Das Log eines Deploys](images/site-git-log.png)

Hat die Site ein Speicherlimit, startet ein Deploy nur, wenn darunter mindestens so viel Platz frei ist, wie das Live-Release belegt, weil das neue Release etwa gleich viel braucht; sonst schlägt er sofort fehl, mit einer Meldung, wie viel frei ist. Alte Releases zählen auch zum Limit, weniger **Zu behaltende Releases** lassen also mehr Platz.

Nach einem erfolgreichen Build schaltet die Site auf das neue Release um. Eine laufende Node.js-, App- oder Python-Site wird dann neu gestartet, und ein eingeschalteter Seiten-Cache wird geleert. Ein fehlgeschlagener Build oder ein Release, das nicht live gehen kann, lässt die Site auf ihrem bisherigen Release. Sein Release-Ordner wird sofort gelöscht und belegt keinen Speicherplatz; sein Log bleibt im Verlauf.

Der erste Deploy einer Site, die schon Dateien hat, verschiebt sie in das Release `0-initial`, damit nichts verloren geht.

## Zurückrollen {#roll-back}

**Auf dieses Release zurückrollen** bei einem früheren erfolgreichen Deploy schaltet die Site auf dessen Release zurück, ohne neu zu bauen. Das Rollback ist ein eigener Lauf in der Liste. Ziel können nur Releases sein, die noch behalten werden.

## Backups {#backups}

Das tägliche Backup sichert, was ein Deploy nicht zurückbringen kann: die geteilten Dateien (`.deploy/shared`, zum Beispiel `.env` und Uploads), das Live-Release, das Release `0-initial` mit den Dateien von vor dem ersten Deploy, den Rest des Home-Verzeichnisses und die Datenbanken der Site. Ältere Releases und der Git-Cache (`.deploy/repo`) bleiben außen vor. Der Snapshot enthält trotzdem den Link auf das Live-Release und das Ergebnis jedes Releases mit seinem Commit.

Um eine Site zurückzuholen, stell wie gewohnt ihre Dateien und Datenbanken wieder her und deploye dann den Commit, den du brauchst, erneut. Ein wiederhergestellter Ordner enthält das Live-Release, seine Dateien sind also für sich vollständig.

Das Backup erfährt den Deploy-Ordner vom letzten Deploy oder Rollback. Bis zum ersten Deploy einer Site nach dem Update auf diese Version sichert ihr Backup noch alle Releases.

## Bei jedem Push deployen (Webhook) {#deploy-on-every-push-webhook}

Mit eingeschaltetem Webhook deployt ein Push auf den Branch die Site. Klick auf **Webhook einschalten**: Das Panel zeigt einmal die Payload-URL und ein Secret.

![Das Webhook-Secret, einmal angezeigt](images/site-git-webhook.png)

Trag sie sofort beim Git-Host ein:

| Git-Host | Wo | Was du einträgst |
|----------|----|------------------|
| GitHub | **Settings → Webhooks → Add webhook** des Repositorys | Payload-URL, Content-Type `application/json`, das Secret, Event „Just the push event“ |
| Gitea, Forgejo | **Settings → Webhooks → Add webhook → Gitea/Forgejo** des Repositorys | Target-URL, Content-Type `application/json`, das Secret, Trigger „Push events“ |
| GitLab | **Settings → Webhooks** des Projekts | URL, das Secret als **Secret token**, Trigger „Push events“ |
| Ein Skript | — | `curl -X POST -H "Authorization: Bearer <secret>" <payload URL>` |

Ein Push auf einen anderen Branch, ein Tag oder ein anderes Event wird ignoriert. Ein Push während eines laufenden Deploys geht nicht verloren: Wenn er endet, startet noch ein Deploy. Jeder Webhook nimmt höchstens 10 Aufrufe pro Minute an. Aufrufe mit falschem Secret werden abgelehnt und zählen für [fail2ban](Firewall.md).

**Neues Secret** behält die Adresse und macht das alte Secret ungültig; trag das neue beim Git-Host ein. **Webhook ausschalten** entfernt ihn; Aufrufe schlagen dann fehl.

Die Payload-URL liegt auf der Adresse des Panels, der Git-Host muss das Panel also über HTTPS erreichen können.

## Server nur mit IPv6 {#ipv6-only-servers}

GitHub hat keine IPv6-Adressen, ein Server ohne IPv4 kann deshalb nicht selbst von `github.com` holen. Hostashi sagt das, wenn du den Host-Key bestätigst oder ein Deploy fehlschlägt („only IPv4 addresses ... NAT64“). Es gibt zwei Auswege:

- NAT64 nutzen: DNS64-Resolver antworten für Hosts nur mit IPv4 mit IPv6-Adressen, und ein NAT64-Gateway leitet die Verbindung weiter. Manche Anbieter betreiben eines für ihre Netze; es gibt auch öffentliche NAT64-Dienste. Trag ihre Resolver in die Netzwerkkonfiguration des Servers ein (zum Beispiel `/etc/systemd/resolved.conf`).
- Einen Git-Host mit IPv6 nutzen, etwa GitLab oder dein eigenes Gitea oder Forgejo.

Alles andere in Hostashi funktioniert ohne IPv4: das apt-Repository, die Downloads von PHP, Node.js und Python und WP-CLI kommen alle von Hosts mit IPv6.

## E-Mails {#emails}

Jeder Benutzer, der die Site sehen kann, kann eine E-Mail bekommen, wenn ein Deploy fehlschlägt: Schalte **Git-Deploys** unter **Dein Konto → Benachrichtigungen** ein. Standardmäßig ist das aus, auch für Admins. Siehe [E-Mail-Benachrichtigungen](Email-notifications.md).

## Repository entfernen {#remove-the-repository}

**Git-Einstellung entfernen** auf der Karte des Repositorys löscht die Einstellung, das Token, den Deploy-Key und den Webhook. Die Live-Dateien bleiben, wo sie sind. Der Git-Cache und die älteren Releases werden gelöscht, weil ohne die Einstellung kein Rollback sie erreichen kann; der Deploy-Verlauf und seine Logs bleiben.

## API und Kommandozeile {#api-and-command-line}

Alles aus dem Tab gibt es auch in der API (`/api/v1/sites/{name}/git` und `/api/v1/sites/{name}/deploys`, siehe [API-Tokens](API-tokens.md)) und auf der [Kommandozeile](Command-line.md), zum Beispiel:

```sh
hostashi api git start-site-deploy blog
hostashi api git list-site-deploys blog
```

Ein API-Token braucht den Scope `git:deploy` zum Deployen und `git:write`, um die Einstellung zu ändern.
