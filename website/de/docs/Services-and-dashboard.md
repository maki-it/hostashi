---
tags:
  - Monitoring
  - Server-Admin
source_hash: 4af0d1814cdd
---

# Dienste und Dashboard

**Für:** Admins. Manager und Benutzer sehen weder die Dienste noch das Dashboard.
{ .hs-for }

Hostashi zeigt die Systemdienste, von denen das Panel abhängt, startet sie auf Wunsch neu und führt einen Verlauf der Serverlast: CPU, Arbeitsspeicher, Netzwerk, Platten-I/O und Datenträger, und darüber, wie viel CPU und Arbeitsspeicher Hostashi selbst braucht.

## Dashboard {#dashboard}

Die **Übersicht** zeigt die Karte **Serverlast** unter den Karten zu Sites und Zustand.

- Wähle oben rechts den Zeitraum: **1h**, **24h**, **7d** oder **30d**.
- **CPU** zeigt den belegten Anteil aller Kerne und den Anteil, der auf die Disk wartet.
- **Arbeitsspeicher** zeigt den belegten Speicher im Verhältnis zum Gesamtspeicher des Servers.
- **Netzwerk** zeigt eingehenden und ausgehenden Verkehr aller Schnittstellen zusammen, in Bit pro Sekunde.
- **Datenträger-I/O** zeigt, wie viel von den Disks des Root-Dateisystems und der Storage-Pools zusammen gelesen und auf sie geschrieben wird, in Bytes pro Sekunde. Neben dem Titel steht, wie ausgelastet die meistbeschäftigte Disk gerade ist: der Anteil der Zeit, in der Anfragen an sie liefen. Nahe 100 % ist die Disk der Engpass. btrfs- und ZFS-Dateisysteme haben keine Zähler und fehlen. Die Platten-I/O einer einzelnen Site steht in ihrem Tab **Nutzung**.
- **Datenträger** zeigt jedes Dateisystem und den Swap im aktuellen Zustand. Ein Balken wird bei 80 % orange und bei 90 % rot.
- Über jedem Diagramm zeigt jede Linie ihren Durchschnitt (Ø) und ihre Spitze im Zeitraum, mit der Uhrzeit der Spitze.
- In den Zeiträumen 24 Stunden, 7 Tage und 30 Tage ist jeder Punkt ein Durchschnitt. Ein helles Band über der Linie reicht bis zum höchsten 15-Sekunden-Wert innerhalb dieses Punkts, so bleibt eine kurze Spitze sichtbar.
- Zeig auf ein Diagramm, oder tipp es auf dem Handy an, um die Werte zu diesem Zeitpunkt zu sehen. In der Nähe einer Spitze springt der Zeiger auf sie. **Als Tabelle zeigen** listet jeden Wert.

Das Panel nimmt alle 15 Sekunden einen Messwert. Die letzte Stunde wird im Speicher gehalten; 5-Minuten-Durchschnitte bleiben 48 Stunden und Stundendurchschnitte 30 Tage, jeweils mit dem höchsten 15-Sekunden-Wert darin. Nach einem Neustart des Panels beginnt die letzte Stunde wieder leer.

## Verbrauch von Hostashi {#hostashis-own-use}

**System → Panel** zeigt die Karte **Verbrauch von Hostashi**: wie viel CPU und Arbeitsspeicher die Prozesse von Hostashi selbst brauchen, ohne die Sites.

![Verbrauch von Hostashi unter System → Panel](images/system-hostashi-usage.png)

- Die Tabelle listet jeden Teil im aktuellen Zustand: **Panel (Web und API)**, **Agent**, **Datenbank-Tool (Adminer)**, solange es läuft, und **Hintergrundjobs** wie Backups, Virenscans, Importe und Installationen, mit der Zahl der laufenden. **Gesamt** zählt sie zusammen.
- CPU steht in Prozent des ganzen Servers, wie im Dashboard, und in Kernen: 0,25 Kerne ist ein Viertel eines Kerns. Arbeitsspeicher ist, was die Prozesse belegen, ohne den Datei-Cache, den der Kernel freigeben kann.
- Die beiden Diagramme zeigen CPU und Arbeitsspeicher zusammen über den gewählten Zeitraum, mit Durchschnitt, Spitze und dem hellen Band der höchsten 15-Sekunden-Werte, wie im Dashboard.
- Nicht mitgezählt: PHP-FPM, Objekt-Caches, Apps, Cronjobs, Git-Deploys und der Dateimanager einer Site. Sie gehören zur Site und stehen in ihrem Tab **Nutzung**.
- Ein Hintergrundjob, der zwischen zwei Messwerten startet und endet, also innerhalb von 15 Sekunden, wird nicht gezählt.

## Dienste {#services}

Öffne **Dienste** im Serverteil des Menüs.

![Die Seite „Dienste“ mit den Diensten des Virenscans](images/services.png)

Die Tabelle listet jeden Dienst mit seinem Status, wie lange er schon läuft, seinem Arbeitsspeicher und wie oft systemd ihn in den letzten 24 Stunden nach einem Absturz neu gestartet hat.

| Dienst | Was du tun kannst |
|--------|-------------------|
| Webserver (nginx) | Starten, neu starten, neu laden. Neu laden und neu starten prüfen zuerst die Konfiguration. |
| MariaDB | Starten, stoppen, neu starten. Zum Stoppen musst du `stop mariadb` eintippen, weil jede Site mit lokaler Datenbank dann nicht mehr funktioniert. |
| SSH-Server | Nur neu laden, nach Prüfung seiner Konfiguration. |
| Schutz vor Brute-Force (fail2ban) | Starten, stoppen, neu starten, neu laden. |
| Firewall | Nur neu laden. |
| Datenbank-Tool (Adminer) | Starten, stoppen, neu starten. |
| Virensignaturen (freshclam) | Starten, neu starten. Gelistet, solange der [Virenscan](Virus-scan.md) an ist. |
| Virenscanner (clamd), Echtzeit-Virenscan (clamonacc) | Starten, neu starten. Gelistet, solange der Echtzeitmodus an ist. Schalte den Scan oder den Echtzeitmodus auf der Seite **Virenscan** aus. |
| Panel, Agent | Nichts: Hostashi verwaltet sie selbst. |
| PHP-FPM einer Site | Starten, neu starten, neu laden. |
| Objekt-Cache (Valkey) einer Site | Starten, neu starten. |
| Node.js-App, Python-App oder App einer Site | Starten, stoppen, neu starten, auch während sie gestoppt ist. Eine auf ihrer Site-Seite gestoppte App bleibt gestoppt: Starte sie dort. |

Das Stoppen eines Dienstes fragt immer erst nach. Die eigenen PHP-, Valkey- und App-Dienste einer Site haben außerdem einen eigenen Tab auf der Site-Seite: **Betrieb → Dienste** (für Admins). **Aktionen → PHP neu starten** (oder **Dienste**) öffnet ihn.

![Der Tab „Dienste“ einer Site](images/site-services.png)

**Letzte Ereignisse** unter der Tabelle listet die letzten 30 Tage: automatische Neustarts nach einem Absturz, Ausfälle, ein ausgefallener Dienst, der wieder läuft, und jede Aktion, die jemand ausgeführt hat, mit dem Namen des Kontos. Jede Aktion wird auch ins [Audit-Log](Audit-log.md) geschrieben.

Ist E-Mail eingerichtet, schickt Hostashi außerdem eine E-Mail, wenn ein Dienst ausgefallen ist oder immer wieder abstürzt, und noch eine, wenn er wieder läuft; siehe [E-Mail-Benachrichtigungen](Email-notifications.md).

nginx und MariaDB werden 5 Sekunden nach einem Absturz von systemd neu gestartet. Der Installer richtet das ein.

## API {#api}

API-Tokens nutzen die Scopes `services:read` und `services:write`, nur für Admins:

- `GET /api/v1/dashboard?range=1h` (oder `24h`, `7d`, `30d`) liefert die Punkte und den Abstand zwischen ihnen in Sekunden.
- `GET /api/v1/dashboard/hostashi?range=1h` liefert den Verbrauch von Hostashi pro Punkt: für jeden Teil die CPU in Prozent eines Kerns (`cpu`, `cpuMax`), den Arbeitsspeicher in Bytes (`mem`, `memMax`) und wie viele Units liefen (`units`), dazu die Zahl der CPUs des Servers (`cpus`).
- `GET /api/v1/services` und `GET /api/v1/sites/NAME/services` listen die Dienste.
- `GET /api/v1/services/events` mit den optionalen Query-Werten `service`, `site` und `limit`.
- `POST /api/v1/services/ID/ACTION` und `POST /api/v1/sites/NAME/services/ID/ACTION` führen eine Aktion aus. Das Stoppen von MariaDB braucht den Body `{"confirm": "stop mariadb"}`.

## Kommandozeile {#command-line}

Siehe [Kommandozeile](Command-line.md#services).
