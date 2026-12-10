---
tags:
  - Server-Admin
  - Monitoring
source_hash: 4aff23278a43
---

# Checkmk

**Für:** Admins mit Shell-Zugang.
{ .hs-for }

Hostashi kann seine Zustandsprüfungen als *Local Check* an [Checkmk](https://checkmk.com/) melden: ein kleines Skript, das der Checkmk-Agent auf dem Server ausführt und dessen Zeilen zu Services des Hosts werden ([ADR-0083](https://github.com/maki-it/hostashi/blob/main/docs/adr/0083-checkmk-local-check.md)). Auf dem Checkmk-Server brauchst du nichts, kein Plugin und keine Regel.

Die Services sind dieselben Prüfungen wie auf der Seite **Zustand** und in `hostashi doctor`: freier Speicherplatz, Storage-Pools, Quota, nginx, MariaDB, fail2ban, Firewall, Updates, Backups, fehlgeschlagene systemd-Units und pro Site ihr Speicherplatz, Limits, Zertifikat, PHP-Version und Cache.

Einige Prüfungen brauchen das Netzwerk oder die Datenbank des Panels, etwa Reverse-DNS für den E-Mail-Versand, externe Datenbankserver und der Virenscan. Das Panel führt sie alle 5 Minuten aus und legt die Ergebnisse für `hostashi doctor` ab, also werden auch sie zu Services.

## Einrichten {#set-it-up}

Der Checkmk-Agent muss auf dem Server schon laufen. Dann, als root:

```sh
install -d /usr/lib/check_mk_agent/local/300
ln -s /usr/share/hostashi/checkmk/hostashi /usr/lib/check_mk_agent/local/300/hostashi
```

Das Verzeichnis `300` lässt den Agent die Prüfungen im Hintergrund ausführen und das Ergebnis 300 Sekunden (5 Minuten) lang wiederverwenden. Die Prüfungen lesen den ganzen Server, führ sie also nicht bei jedem Agent-Aufruf aus. Eine größere Zahl wie `600` geht auch.

Führ dann in Checkmk eine Service-Erkennung für den Host aus und übernimm die neuen Services. Sie beginnen alle mit `Hostashi`. Führ die Erkennung nach dem Hinzufügen einer Site erneut aus, damit ihre Services erscheinen.

Der Link zeigt auf das Skript im Hostashi-Paket, Updates von Hostashi aktualisieren es also. Zum Aufhören entferne den Link.

## Was du siehst {#what-you-see}

Jede Prüfung wird zu einem Service:

| Service | Beispiel |
| --- | --- |
| `Hostashi <check>` | `Hostashi system.disk`, `Hostashi system.backup`, `Hostashi service.nginx` |
| `Hostashi <check> <site>` | `Hostashi site.tls shop`, `Hostashi site.disk shop` |

`<site>` ist der Systemname der Site. Zusammengehörige Prüfungen, etwa der freie Platz mehrerer Dateisysteme, sind ein Service mit dem schlechtesten Zustand von ihnen. OK, Warnung und Fehler auf der Seite „Zustand“ sind in Checkmk OK, WARN und CRIT. Der Hinweis von der Seite „Zustand“, was zu tun ist, steht in den Details des Service.

Zwei Services tragen eine Metrik, damit Checkmk sie als Graph zeigen kann:

| Service | Metrik | Bedeutung |
| --- | --- | --- |
| `Hostashi site.tls <site>` | `cert_days_left` | Tage bis zum Ablauf des Zertifikats der Site |
| `Hostashi system.backup` | `backup_age_hours` | Stunden seit dem Ende des letzten Backups |

Die Schwellen sind die von Hostashi, dieselben wie auf der Seite „Zustand“ und in den [E-Mail-Benachrichtigungen](Email-notifications.md). Ein Zertifikat warnt zum Beispiel 21 Tage und schlägt 7 Tage vor Ablauf fehl, und ein Backup schlägt fehl, wenn für das Intervall plus zwei Stunden kein Lauf fertig geworden ist.

Antwortet der Agent von Hostashi nicht, siehst du einen kritischen Service `Hostashi agent`.
Hat das Panel seine Prüfungen 20 Minuten lang nicht geschrieben, warnt `Hostashi panel.checks`; prüf das Panel mit `systemctl status hostashi`.

Du kannst dir die Ausgabe selbst ansehen:

```sh
hostashi doctor -checkmk
```

```text
0 "Hostashi system.os" - Debian GNU/Linux 13 (trixie) is supported
1 "Hostashi system.units" - failed systemd units: freshclam-once.service\nSee why with systemctl status UNIT and journalctl -u UNIT. ...
0 "Hostashi system.backup" backup_age_hours=3 the last backup finished at 2026-11-30 02:14 UTC (3 hours ago)
0 "Hostashi site.tls shop" cert_days_left=74 certificate valid until 2027-02-12 (74 days)
```

## Fehlgeschlagene systemd-Units {#failed-systemd-units}

`Hostashi system.units` warnt bei jeder Unit, die systemd als fehlgeschlagen zeigt, auch außerhalb von Hostashi. Die eigene Prüfung von Checkmk für systemd-Services meldet sie ebenfalls, eine fehlgeschlagene Unit kann also doppelt erscheinen. Hast du die Ursache behoben, setz den Zustand mit `systemctl reset-failed UNIT` zurück; bis dahin bleibt die Warnung.

## Metriken {#metrics}

Für Graphen zu CPU, Arbeitsspeicher und Traffic pro Site stellt Hostashi außerdem [Metriken](Metrics.md) im Prometheus-Format bereit. Checkmk kann sie über einen Prometheus-Server lesen; das ist mit Hostashi nicht getestet.
