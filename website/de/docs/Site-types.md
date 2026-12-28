---
tags:
  - Sites
  - PHP
  - Node.js
  - Python
  - WordPress
source_hash: fa7154ad51a8
---

# Site-Typen

**Für:** Panel-Admins und Manager. Benutzer sehen den Typ ihrer Sites und können eine Site zwischen statisch und PHP umschalten.
{ .hs-for }

Jede Site hat genau einen Typ. Er bestimmt, was die Domains der Site ausliefert. Domains, HTTPS, Sicherheits-Header, die Wartungsseite und die Site-Logs funktionieren bei jedem Typ gleich.

| Typ | Liefert aus | Linux-Benutzer und Dateien |
|-----|-------------|----------------------------|
| **Statisch** | die Dateien im Web-Root | ja |
| **PHP** | die Dateien im Web-Root, PHP über den eigenen PHP-Pool der Site | ja |
| **Node.js** | eine Node.js-App, die dauerhaft läuft | ja |
| **Python** | eine Python-App (Django, Flask, FastAPI), die dauerhaft läuft | ja |
| **App** | ein eigenes Programm, zum Beispiel ein Go- oder Rust-Dienst | ja |
| **Reverse Proxy** | einen anderen Webserver, indem jede Anfrage weitergegeben wird | nein |
| **Weiterleitung** | nichts: Jede Adresse geht an eine andere | nein |

Den Typ wählst du beim Anlegen einer Site ([Sites](Sites.md)) und kannst ihn später im Tab **App › Web** der Site ändern.

## Statisch und PHP {#static-and-php}

Die Site liefert die Dateien in `/home/<name>/htdocs` aus oder in einem Ordner darunter, den du unter **Web-Root** einstellst. Für eine Single-Page-App schaltest du **Single-Page-App** ein: Adressen ohne Datei bekommen dann `index.html`.

**Assets im Browser cachen** lässt Browser die aufgeführten Dateitypen, etwa CSS, JavaScript, Schriften und Bilder, für die gewählte Zeit behalten, ohne erneut zu fragen (`Cache-Control: max-age`). HTML-Seiten, Verzeichnisindizes eingeschlossen, bekommen stattdessen `Cache-Control: no-cache`: Browser behalten sie, fragen aber bei jedem Besuch beim Server nach, der mit einem kurzen `304 Not Modified` antwortet, wenn sich nichts geändert hat. So sehen Besucher einen neuen Deploy sofort. Füge `html` nur dann zu den Dateitypen hinzu, wenn du alte Seiten bis zum Ablauf der Zeit in Kauf nimmst. Antworten von PHP behalten ihre eigenen Header.

Eine PHP-Site betreibt ihren eigenen PHP-Pool als Benutzer der Site. Die Version wählst du im Tab **App › PHP**; Versionen installierst du unter **Server → Runtimes › PHP**. Siehe [PHP-Einstellungen](PHP-settings.md).

## Node.js {#nodejs}

![Der Tab Web einer Node.js-Site](images/site-node.png)

Eine Node.js-Site betreibt eine App als Benutzer der Site. nginx gibt jede Anfrage an sie weiter.

- **Node.js-Version.** Hostashi installiert die offiziellen Long-Term-Support-Releases von nodejs.org unter **Server → Runtimes › Node.js**. Installiere dort eine, bevor du die Site anlegst. Updates einer Version kommen mit Hostashi-Updates; die Apps dieser Version starten von selbst neu.
- **Arbeitsverzeichnis.** Der Ordner, in dem die App startet, unterhalb des Home-Verzeichnisses, standardmäßig `htdocs`. Meist der Ordner mit `package.json`.
- **Startbefehl.** Entweder eine **Startdatei** (`node server.js`) oder ein **npm-Skript** (`npm run start`). Solange keiner gesetzt ist, bleibt die App gestoppt.
- **Port.** Das Panel gibt jeder App einen eigenen Port und übergibt ihn in der Variablen `PORT`, dazu `HOST=127.0.0.1` und `NODE_ENV=production`. Deine App muss auf `PORT` lauschen. Nur nginx und der eigene Benutzer der Site erreichen den Port.
- **Umgebungsvariablen.** Unter **Umgebungsvariablen** setzt du eigene, eine `NAME=value` pro Zeile, zum Beispiel `DATABASE_URL`. Das Panel speichert die Werte verschlüsselt und zeigt nur die Namen, bis du sie bearbeitest. `PORT`, `HOST`, `HOME`, `USER`, `LOGNAME` und `PATH` setzt das Panel; `NODE_ENV` darfst du ändern. Eine Änderung startet die App neu.

Lade den Code per SFTP oder mit dem [Dateimanager](File-manager.md) hoch und installiere seine Pakete in der SSH-Shell der Site ([SSH und SFTP](SSH-and-SFTP.md)) mit der Node.js-Version der Site vorn im `PATH`, zum Beispiel:

```sh
cd ~/htdocs
PATH=/opt/hostashi/node/24/bin:$PATH npm ci
```

Wähle dann **Neu starten**. **Stoppen** hält die App gestoppt, auch nach einem Neustart des Servers, bis du sie wieder startest. Nach einem Absturz startet sie von selbst neu. Ihre Ausgabe steht im Log **app** im Tab **Betrieb › Logs** ([Site-Logs](Site-logs.md)). Die [Limits](Limits.md) der Site gelten für die App.

## Python {#python}

![Der Tab Web einer Python-Site](images/site-python.png)

Eine Python-Site betreibt eine App als Benutzer der Site aus ihrer eigenen Umgebung `~/.venv`. nginx gibt jede Anfrage an sie weiter. Sie funktioniert wie eine Node.js-Site, mit diesen Unterschieden:

- **Python-Version.** Hostashi installiert die unterstützten Python-Versionslinien aus den CPython-Builds von [python-build-standalone](https://github.com/astral-sh/python-build-standalone) unter **Server → Runtimes › Python**, jeden Download gegen eine festgelegte Prüfsumme geprüft. Installiere dort eine, bevor du die Site anlegst. Ein neueres Release oder ein neuerer Build einer Linie kommt mit einem Hostashi-Update; die Umgebungen bleiben, und die Apps starten von selbst neu. Eine Linie lässt sich entfernen, sobald keine Site sie mehr nutzt.
- **Startbefehl.** **WSGI mit gunicorn** (`mysite.wsgi:application`, Django, Flask), **ASGI mit uvicorn** (`main:app`, FastAPI) oder eine **Python-Datei** (`app.py`). Solange keiner gesetzt ist, bleibt die App gestoppt. Unter **Weitere Argumente**, eines pro Zeile, fügst du Optionen wie `--workers` und `3` hinzu. Die Adresse bestimmt Hostashi: Für gunicorn und uvicorn werden `--bind`, `--host` und `--port` abgelehnt. Eine Python-Datei lauscht selbst auf `HOST` und `PORT`.
- **Umgebung.** Hostashi legt `~/.venv` mit der gewählten Version an, wenn die Site angelegt wird. Pakete installiert es nicht. Installiere sie in der SSH-Shell der Site, gunicorn oder uvicorn eingeschlossen, zum Beispiel:

  ```sh
  cd ~/htdocs
  ~/.venv/bin/pip install -r requirements.txt gunicorn
  ```

  Bis gunicorn oder uvicorn dort installiert ist, bleibt die App gestoppt, und die Karte **App** sagt, dass sie auf ihre Pakete wartet.
- **Port und Umgebungsvariablen** wie bei Node.js: Die App bekommt `PORT` und `HOST=127.0.0.1`, dazu `PYTHONUNBUFFERED=1`.

![Die Python-Version einer Site ändern](images/site-python-version.png)

**Die Python-Version einer Site zu ändern**, baut `~/.venv` neu, weil eine Umgebung zu genau einer Version gehört. Alle Pakete darin sind dann weg, und die App bleibt gestoppt, bis du sie wieder installierst. Das Panel bittet dich vorher, den Namen der Site einzutippen. Deine Dateien bleiben. **Python-Umgebung → Umgebung neu anlegen** macht dasselbe mit derselben Version, zum Beispiel wenn `.venv` kaputt ist oder gelöscht wurde.

## App {#app}

Eine App-Site betreibt statt Node.js ein eigenes Programm, zum Beispiel einen Go-, Rust- oder Java-Dienst. Sie funktioniert wie eine Node.js-Site:

- **Programm:** die ausführbare Datei unterhalb des Home-Verzeichnisses der Site, zum Beispiel `bin/server`. Lade sie zuerst hoch; die App startet, sobald sie da ist.
- **Argumente:** eines pro Zeile. Jede Zeile kommt genau so beim Programm an, wie sie dasteht; keine Shell liest sie.
- **Arbeitsverzeichnis**, **Port**, **Umgebungsvariablen**, Starten, Stoppen, Neustarten und das App-Log wie bei Node.js.

## Reverse Proxy {#reverse-proxy}

![Der Tab Web einer Reverse-Proxy-Site](images/site-proxy.png)

Eine Reverse-Proxy-Site gibt jede Anfrage an einen anderen Webserver weiter, zum Beispiel an eine App auf einem anderen Rechner in deinem Netzwerk oder in einem Docker-Container. Sie hat keinen Linux-Benutzer, keine Dateien, Datenbanken, Cron-Jobs und keinen SSH-Zugang.

- **Anfragen weitergeben an:** `http://` oder `https://`, ein Host oder eine IP-Adresse, optional Port und Pfad, zum Beispiel `http://10.0.0.5:8080`. Private Netze (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`) sind in Ordnung, aber nur Admins und Manager dürfen ein solches Ziel setzen; ein Konto mit der Rolle user bekommt „private_target“. Die eigenen Adressen dieses Servers, Loopback (`127.0.0.1`) und Link-Local-Adressen werden abgelehnt, damit eine Site weder das Panel noch andere lokale Dienste erreicht.
- **Host-Namen des Ziels senden:** standardmäßig aus, damit der andere Server die Domain des Besuchers sieht, wie es die meisten Apps erwarten.
- **Zertifikat des Ziels nicht prüfen:** nur für ein `https`-Ziel mit selbst signiertem Zertifikat in einem Netzwerk, dem du vertraust.

Der andere Server bekommt die Adresse des Besuchers in `X-Forwarded-For` und `X-Real-IP`. WebSockets funktionieren.

### Eigene nginx-Direktiven {#own-nginx-directives}

![Der Tab nginx einer Reverse-Proxy-Site](images/site-proxy-nginx.png)

Admins können unter **Betrieb → nginx** nginx-Direktiven hinzufügen, zum Beispiel einen längeren Timeout oder einen zusätzlichen Header. Eine Reverse-Proxy-Site hat keine Dateien, deshalb werden `root`, `alias`, `try_files` und ähnliche Direktiven abgelehnt. Hostashi setzt `proxy_pass`, die HTTP-Version und die weitergegebenen Header in seinem eigenen `location /`; das Feld **In location /** kann sie nicht erneut setzen. Der Tab zeigt die gespeicherten Snippets; **Snippets bearbeiten** öffnet sie zum Ändern, und **Formatieren** unter jedem Feld setzt eine Direktive pro Zeile und rückt Blöcke ein, ohne Wörter, Anführungszeichen oder Kommentare zu ändern.

Für einen Pfad mit eigenen Einstellungen schreibst du ein `location` mit einem `proxy_pass` auf das eigene Ziel der Site, genau wie im Tab angezeigt (Schema, Host und Port, optional ein Pfad). Hostashi schickt es dann an dieselben geprüften Adressen, mit denselben Headern und derselben Zertifikatsprüfung wie den Rest der Site. Ein WebSocket-Pfad, der eine Stunde offen bleibt:

```nginx
location /ws/ {
    proxy_pass http://10.0.0.5:8080;
    proxy_read_timeout 1h;
}
```

Dasselbe funktioniert auf Node.js-, Python- und App-Sites mit `proxy_pass http://127.0.0.1:<port>`. Solange die Site deaktiviert oder in Wartung ist, werden die Direktiven nicht verwendet.

Reverse-Proxy- und Weiterleitungs-Sites können neben ihrer Hauptdomain eine Wildcard-Domain wie `*.example.com` haben, siehe [Wildcard-Domains](Domains-and-HTTPS.md#wildcard-domains). Der andere Server sieht die Subdomain des Besuchers als `Host`.

## Weiterleitung {#redirect}

Eine Weiterleitungs-Site schickt jede Adresse an eine andere, zum Beispiel eine alte Domain an die neue. Sie hat keinen Linux-Benutzer und keine Dateien.

- **Weiterleiten nach:** die vollständige Adresse, zum Beispiel `https://www.example.com`.
- **Statuscode:** 301 für einen dauerhaften Umzug. Browser merken sich 301 und 308; nimm 302 oder 307, solange du testest.
- **Pfad beibehalten:** an, geht `/shop/cart?id=1` auf denselben Pfad am Ziel; aus, geht jede Adresse unverändert an das Ziel.

Eine Weiterleitung auf eine der eigenen Domains der Site wird abgelehnt, weil sie eine Schleife wäre. Mit einer Wildcard-Domain wird ein Ziel darunter abgelehnt, es sei denn, eine andere Site liefert diesen Namen aus.

## Typ ändern {#change-the-type}

![Eine statische Site auf PHP umstellen](images/site-type-change.png)

Admins und Manager können den Typ jederzeit ändern: **Web → Typ ändern**. Das Panel zeigt die Felder des neuen Typs und was startet, stoppt und bleibt. Domains und HTTPS bleiben immer.

- Zwischen statisch, PHP, Node.js, Python und App bleibt der Linux-Benutzer mit seinen Dateien, Datenbanken, Cron-Jobs, SSH-Anmeldungen, Backups und Limits. Nur was die Site ausliefert, ändert sich. Zwischen Node.js, Python und App bleibt auch der Port. Ein Wechsel zu Python legt `~/.venv` an; ein Wechsel weg davon lässt die Umgebung im Home-Verzeichnis liegen.
- Von Reverse Proxy oder Weiterleitung zu einem Typ mit Dateien bekommt die Site einen Linux-Benutzer und ein Home-Verzeichnis, wie eine neue Site.
- Zu Reverse Proxy oder Weiterleitung **bleiben** der Linux-Benutzer und seine Dateien und funktionieren weiter (SSH, Cron-Jobs, Backups); nginx liefert nur den Proxy oder die Weiterleitung aus. Die **Übersicht** der Site zeigt dann **Diese Site hat noch ein Linux-Konto und Dateien**. **Konto und Dateien entfernen** löscht den Benutzer, sein Home-Verzeichnis, Datenbanken, Cron-Jobs und SSH-Schlüssel, nachdem du den Namen der Site eingetippt hast. Backups bleiben, bis sie ablaufen.

Schlägt ein Wechsel fehl, zum Beispiel weil die Node.js- oder Python-Version der neuen App nicht installiert ist, behält die Site ihren alten Typ.

## Von CloudPanel {#from-cloudpanel}

Der [CloudPanel-Import](CloudPanel-import.md) übernimmt Node.js-, Python- und Reverse-Proxy-Sites als diese Typen.
