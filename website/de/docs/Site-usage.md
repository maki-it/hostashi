---
tags:
  - Monitoring
  - Leistung
source_hash: 508cd6401a1e
---

# Site-Nutzung

**Für:** die Nutzung einer Site alle, die die Site sehen dürfen. Die Rangliste aller Sites nur Admins.
{ .hs-for }

Hostashi zeigt, wie viel CPU, Arbeitsspeicher, Platten-I/O und Web-Traffic jede Site nutzt, damit du siehst, welche Site den Server am meisten belastet.

## Nutzung einer Site {#usage-of-a-site}

Öffne die Site und den Tab **Betrieb › Nutzung**. Wähle oben rechts den Zeitraum: **1h**, **24h**, **7d** oder **30d**.

- **CPU**: 100 % sind die Kerne, die die Site nutzen darf. Mit einem CPU-Limit (siehe [Limits](Limits.md)) ist das das Limit, ohne alle Kerne des Servers. Die Überschrift sagt, welches gilt.
- **Arbeitsspeicher**: Speicher, den die Prozesse der Site nutzen, ohne den Datei-Cache. Mit einem Speicherlimit geht das Diagramm bis dorthin.
- **Web-Traffic**: Bytes pro Sekunde, die Besucher an die Site geschickt und nginx zurückgeschickt hat.
- **Platten-I/O**: Bytes pro Sekunde, von der Disk gelesen und auf sie geschrieben.
- Über jedem Diagramm: der Durchschnitt (Ø) und die Spitze jeder Linie im Zeitraum. In den längeren Zeiträumen zeigt ein helles Band über der Linie den höchsten 15-Sekunden-Wert innerhalb jedes Punkts, wie im [Server-Dashboard](Services-and-dashboard.md).
- Die Zeile unter den Diagrammen zeigt die gerade genutzten Kerne, Anfragen pro Sekunde, Prozesse und den Datei-Cache.

Gezählt werden die PHP-, Node.js- oder Python-Prozesse der Site, ihre Cronjobs, Git-Deploys und die SSH- und SFTP-Sitzungen ihres Benutzers. Nicht gezählt werden Abfragen im gemeinsamen Datenbankserver und die eigene Arbeit von nginx.

## Woraus der Arbeitsspeicher besteht {#what-the-memory-is-made-of}

Unter den Diagrammen teilt die Karte **Speicheraufteilung** den Arbeitsspeicher der Site in diesem Moment auf. Sie liest ihn alle 5 Sekunden neu, solange der Tab offen ist, und speichert keinen Verlauf.

![Die Karte „Speicheraufteilung“ einer Site](images/site-memory.png)

- **Belegt** ist dieselbe Zahl wie im Speicherdiagramm. Der Balken teilt sie in fünf Teile:
  - **Prozesse**: Speicher, den PHP, Node.js, Python oder ein anderes Programm der Site selbst belegt hat. Ein PHP-Skript, das viele Daten lädt, zeigt sich hier.
  - **OPcache**: der Cache von PHP für kompilierten Code, mit seinem Maximum daneben (`opcache.memory_consumption`, standardmäßig 128 MiB). Jede PHP-Site hat ihren eigenen; die Worker füllen ihn, und der PHP-Master hält ihn, solange der Pool läuft. Er wächst mit dem Code der Plugins und Themes der Site, eine WordPress-Site mit Page-Buildern und vielen Erweiterungen belegt also mehr als eine kleine. Ein Wert nahe am Maximum heißt, dass der Cache fast voll ist.
  - **Geteilt**: anderer geteilter Speicher und Dateien im Speicher, meist das private `/tmp` der Site (unter Debian 13 liegt `/tmp` im Arbeitsspeicher).
  - **Datei-Cache**: Dateien der Site, die der Kernel kürzlich gelesen hat und im Speicher hält. Er wird freigegeben, wenn Speicher knapp wird.
  - **Kernel**: was der Kernel für die Prozesse und Dateien der Site braucht.
- Älterer Datei-Cache wird gar nicht gezählt; die Zeile unter der Legende sagt, wie viel es ist.
- **Nach Dienst** zeigt dieselben Teile für jede Unit der Site und bei PHP-FPM den belegten OPcache und sein Maximum: PHP-FPM, Objekt-Cache, App, Cronjobs, den Dateimanager, Git-Deploys und die SSH- und SFTP-Sitzungen. **Von beendeten Prozessen** ist Datei-Cache und geteilter Speicher, den beendete Prozesse hinterlassen haben (Cronjobs, Deploys, ein Import, ein vom Bedarfsmodus gestoppter PHP-Pool); der Kernel gibt ihn zuerst frei. Damit ergeben die Dienste zusammen die Zahl im Diagramm.
- **Nach Prozess** listet jeden Prozess mit:
  - **Privat**: Speicher, den nur dieser Prozess hat. Das kostet der Prozess für sich allein, und das wird frei, wenn er endet. Die Liste ist danach sortiert, der teuerste PHP-Worker steht also oben.
  - **Anteil (PSS)**: sein fairer Anteil an allem, was er einbindet; geteilte Seiten werden auf die Prozesse aufgeteilt, die sie nutzen.
  - **Gemappt (RSS)**: alles, was er einbindet, geteilte Seiten voll gezählt. Wer RSS addiert, zählt den OPcache einmal pro Worker.
  - **Swap** und wann der Prozess gestartet ist.

PHP startet seine Worker, wenn Anfragen kommen, und stoppt sie nach 10 Sekunden ohne Anfrage. Die Worker einer langsamen Seite erscheinen, während sie lädt. Gelistet werden die 100 größten Prozesse.

## Speicher pro Request {#memory-per-request}

Bei PHP-Sites zeigt die Karte **Speicher pro Request** darunter, welche Requests in der letzten Stunde oder den letzten 24 Stunden den meisten Speicher gebraucht haben. So findest du eine Seite, einen Export oder eine Admin-Ansicht, die nah an das PHP-Speicherlimit kommt.

![Die Karte „Speicher pro Request“ einer Site](images/site-php-requests.png)

- Die Zeile oben zählt die PHP-Requests im Zeitraum und nennt Median und höchsten Spitzenspeicher, daneben das `memory_limit` der Site aus den [PHP-Einstellungen](PHP-settings.md).
- Die Tabelle listet die 50 Requests mit dem höchsten Spitzenspeicher: Methode und Pfad, Status, Spitzenspeicher mit Balken im Verhältnis zu `memory_limit`, Dauer, CPU und wann er endete. Requests ab 80 % des Limits sind als **nahe am Limit** markiert.
- **Spitzenspeicher** ist, was PHP für den Request selbst angefordert hat, also der Wert, den `memory_limit` zählt. OPcache und geteilter Speicher stecken nicht darin; sie stehen in der **Speicheraufteilung**.
- Ein Request erscheint, sobald er fertig ist. Ein Request, der noch läuft, steht oben unter **Nach Prozess**; einer, den das Speicherlimit des Servers beendet hat, steht im PHP-Fehlerlog unter [Logs](Site-logs.md).
- Requests, die der Seiten-Cache beantwortet, erreichen PHP nicht und werden nicht gezählt. Requests, die nicht über den Webserver der Site kommen, zeigen **nicht über den Webserver** statt eines Pfads.

Die Pfade haben keinen Query-String, Tokens und Suchbegriffe bleiben also draußen. PHP-FPM schreibt pro Request eine Zeile nach `/var/log/hostashi/php/SITE/requests.log` (Zeit, Methode, Status, Dauer, Spitzenspeicher, CPU, Pfad; keine Adresse). Die Datei rotiert mit dem PHP-Fehlerlog und wird so lange aufbewahrt wie die anderen Logs. Die Karte liest höchstens die letzten 64 MiB davon, etwa 500.000 Requests; hatte eine stark besuchte Site in 24 Stunden mehr, sagt sie, dass die ältesten fehlen.

## Sites nach Auslastung {#sites-by-usage}

Die **Übersicht** zeigt Admins unter der Serverlast die Karte **Sites nach Auslastung**. Jede Zeile ist eine Site im gewählten Zeitraum: durchschnittliche und höchste CPU, durchschnittlicher und höchster Arbeitsspeicher, Web-Traffic mit der Zahl der Anfragen und Platten-I/O.

Die CPU jeder Zeile wird an den Kernen gemessen, die diese Site nutzen darf, eine Site nahe an ihrem eigenen Limit steht also oben, wenn du nach CPU sortierst. Klick auf eine Spalte, um danach zu sortieren, und auf den Namen einer Site, um ihre Nutzung zu öffnen.

## Wie gemessen wird {#how-it-is-measured}

Der Agent liest die cgroup jeder Site alle 15 Sekunden. Der Web-Traffic kommt aus einem kleinen zusätzlichen nginx-Log pro Site, `traffic.log`, nur mit Zeit, Status und Größen: ohne Adressen und ohne Pfade. Es rotiert mit den Logs der Site.

Die letzte Stunde wird im Speicher gehalten; 5-Minuten-Durchschnitte bleiben 48 Stunden, Stundendurchschnitte 30 Tage, jeweils mit ihrem höchsten 15-Sekunden-Wert, wie beim [Server-Dashboard](Services-and-dashboard.md). Die Messwerte einer gelöschten Site werden mit ihr gelöscht.

## API und Metriken {#api-and-metrics}

- `GET /api/v1/sites/NAME/usage?range=1h` (oder `24h`, `7d`, `30d`), Scope `sites:read`. `cpu` ist in Prozent eines Kerns; `cpus` sind die Kerne des Servers und `cores` die Kerne, die die Site nutzen darf.
- `GET /api/v1/sites/NAME/memory`, Scope `sites:read`: die Aufteilung der **Speicheraufteilung**, alle Größen in Bytes. `processes`, `opcache`, `shared`, `cache` und `kernel` ergeben zusammen `inUse`; jede PHP-Unit in `units` hat `opcacheMax`; `processList` enthält die Prozesse.
- `GET /api/v1/sites/NAME/php-requests?window=1h` (oder `24h`), Scope `sites:read`: **Speicher pro Request**. `count`, `medianBytes` und `maxBytes` für den Zeitraum, `top` mit den 50 schwersten Requests (`memoryBytes`, `durationMicros`, `cpuPercent`, `path`, `status`) und `memoryLimit`. Das MCP-Tool `get_site_php_requests` liefert dasselbe.
- `GET /api/v1/usage/sites?range=24h&sort=cpu` (oder `memory`, `traffic`, `io`), Admins, Scope `services:read`.
- [`/metrics`](Metrics.md) hat `hostashi_site_cpu_seconds_total`, `hostashi_site_memory_bytes`, `hostashi_site_tasks`, `hostashi_site_io_bytes_total`, `hostashi_site_http_bytes_total` und `hostashi_site_http_requests_total`, jeweils mit dem Label `site`.
