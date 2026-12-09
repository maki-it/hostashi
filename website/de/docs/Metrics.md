---
tags:
  - Server-Admin
  - Monitoring
  - API
source_hash: eacb01c4bb98
---

# Metriken

**Für:** Admins.
{ .hs-for }

Hostashi kann seine Zahlen im Prometheus-Textformat unter `/metrics` bereitstellen, für ein Monitoring-System, das du selbst betreibst ([ADR-0022](https://github.com/maki-it/hostashi/blob/main/docs/adr/0022-metrics-and-tracing.md)). Sie zeigen, wie es dem Panel und seinem Agent geht, wann Zertifikate ablaufen und wie viel CPU, Arbeitsspeicher, Disk und Traffic jede Site nutzt. Die eigenen Diagramme des Panels im [Dashboard](Services-and-dashboard.md) und auf den Seiten zur [Site-Nutzung](Site-usage.md) brauchen sie nicht.

Der Endpunkt ist nach der Installation aus. Solange er aus ist, antwortet `/metrics` mit `404`.

## Einschalten {#switch-it-on}

Öffne **System** im Serverteil des Menüs, öffne den Tab **Panel**, geh zur Karte **Metriken** und schalte **/metrics bereitstellen** ein. Die Karte zeigt dann die Adresse zum Abfragen und was ein Scraper braucht.

![Die Karte „Metriken“ auf der Seite „System“](images/system-metrics.png)

Nur Admins sehen die Karte. Der Schalter wirkt sofort, ohne Neustart, und gilt für beide Abfragewege unten gleich. Skripte können ihn mit `GET` und `PUT /api/v1/settings/metrics` (`{"enabled": true}`) lesen und ändern, aber nur mit einer Browser-Sitzung, nicht mit einem API-Token.

Die Änderung wird als `settings.metrics` ins [Audit-Log](Audit-log.md) geschrieben.

## Über HTTPS mit Token abfragen {#scrape-over-https-with-a-token}

Das ist der Weg für einen Monitoring-Server auf einem anderen Host.

1. Leg als Admin ein [API-Token](API-tokens.md) nur mit dem Scope `metrics:read` an (in der Gruppe **Server**). Gib ihm einen Namen wie `prometheus` und eine passende Laufzeit.
2. Frag `https://PANEL/metrics` ab, wobei `PANEL` die Adresse ist, unter der du das Panel öffnest, mit Port, falls es einen hat. Schick das Token als `Authorization: Bearer TOKEN`.

Was der Endpunkt prüft:

- Nur ein API-Token öffnet ihn. Eine Browser-Sitzung nicht, im Panel angemeldet zu sein reicht also nicht.
- Das Token braucht den Scope `metrics:read`, und sein Besitzer muss Admin sein. Ein Token eines Managers oder Benutzers bekommt `403`.
- Ohne Token lautet die Antwort `401` mit `WWW-Authenticate: Bearer`.
- Die [IP-Allowlist für Tokens](API-tokens.md) und die Allowlist des Panels gelten wie bei jedem anderen API-Aufruf.

Hostashi veröffentlicht `hostashi_metrics_token_expiry_timestamp_seconds`, das früheste Ablaufdatum eines aktiven Tokens mit `metrics:read`, damit du alarmieren kannst, bevor der Scraper den Zugriff verliert. Die Token-Liste im Panel markiert bald ablaufende Tokens ebenfalls.

## Auf dem Server ohne Token abfragen {#scrape-on-the-server-without-a-token}

Ein Scraper auf demselben Server, etwa ein lokales Prometheus oder ein Agent deines Monitoring-Systems, kann einen eigenen Listener nutzen, der kein Token braucht.

1. Füg die Adresse in `/etc/hostashi/hostashi.env` hinzu:

    ```sh
    HOSTASHI_METRICS_LISTEN=127.0.0.1:9471
    ```

2. Starte das Panel neu: `systemctl restart hostashi`.
3. Frag `http://127.0.0.1:9471/metrics` ab.

Die Adresse muss eine Loopback-IP-Adresse mit Port sein, etwa `127.0.0.1:9471` oder `[::1]:9471`. Hostnamen wie `localhost` und andere Adressen werden abgelehnt, und das Panel startet nicht. Der Listener liefert nur `GET /metrics` aus und antwortet ebenfalls mit `404`, solange Metriken ausgeschaltet sind.

<div class="admonition warning" markdown>
<p class="admonition-title">Jeder lokale Benutzer kann ihn lesen</p>

Der Listener hat kein Token, jeder Prozess auf dem Server kann ihn also lesen, auch der PHP-Code der Sites und ihre SSH- und SFTP-Konten. Metriken enthalten keine Passwörter oder Domains, zeigen aber die Systemnamen aller Sites und wie ausgelastet jede ist. Auf einem Server mit Site-Benutzern, denen du nicht vertraust, lass `HOSTASHI_METRICS_LISTEN` leer und frag stattdessen mit Token ab, auch vom Server selbst.
</div>

## Prometheus-Beispiel {#prometheus-example}

Mit Token, von einem anderen Host. Speichere das Token in einer Datei, die nur Prometheus lesen kann:

```yaml
scrape_configs:
  - job_name: hostashi
    scheme: https
    metrics_path: /metrics
    scrape_interval: 60s
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/hostashi.token
    static_configs:
      - targets: ["panel.example.com"]
```

Auf dem Server selbst, mit dem lokalen Listener:

```yaml
scrape_configs:
  - job_name: hostashi
    scrape_interval: 60s
    static_configs:
      - targets: ["127.0.0.1:9471"]
```

Hostashi hält ein Abfrageergebnis 15 Sekunden lang vor und liefert es in dieser Zeit jeder Abfrage erneut aus, ein kürzeres Intervall bringt also keine frischeren Zahlen. Die Zahlen pro Site kommen vom Agent mit einem Zeitlimit von je 5 Sekunden, setz `scrape_timeout` also auf mindestens 10 Sekunden (der Standard von Prometheus ist 10).

Monitoring-Systeme, die einen Prometheus-Endpunkt nicht selbst abfragen können, lesen die Zahlen meist stattdessen aus einem Prometheus-Server. Checkmk zum Beispiel hat eine Integration, die einen Prometheus-Server abfragt; das ist mit Hostashi nicht getestet. Für die Zustände und Alarme von Checkmk ist der [lokale Checkmk-Check](Checkmk.md) einfacher.

## Was drinsteht {#what-is-in-it}

Alle Hostashi-Reihen beginnen mit `hostashi_`. Labels nehmen nur Werte aus festen Listen im Code oder die Systemnamen der Sites an: nie eine Domain, einen Benutzernamen, eine IP-Adresse oder einen Pfad. Jede Site trägt ihren Systemnamen im Label `site`, den Namen, den du in der Adresse der Site im Panel siehst.

### Panel {#panel}

| Reihe | Typ | Labels | Bedeutung |
| --- | --- | --- | --- |
| `hostashi_http_requests_total` | counter | `route`, `code` | Anfragen an das Panel. `route` ist das Muster der API-Route, etwa `GET /api/v1/sites/{name}`, oder `ui` für die Weboberfläche und `unmatched` für einen API-Pfad ohne Route. `code` ist die Statusklasse: `2xx`, `4xx` und so weiter. |
| `hostashi_http_request_duration_seconds` | histogram | `route` | Wie lange das Panel für die Antwort gebraucht hat. |
| `hostashi_auth_failures_total` | counter | `kind` | Fehlgeschlagene Anmeldungen und abgelehnte API-Tokens. `kind` ist `password`, `totp`, `passkey` oder `token`. |
| `hostashi_auth_throttled_total` | counter | `kind` | Anmelde- und Token-Versuche, die die Ratenbegrenzung abgelehnt hat, mit demselben `kind`. |
| `hostashi_metrics_token_expiry_timestamp_seconds` | gauge | | Frühestes Ablaufdatum eines aktiven Tokens mit `metrics:read`, als Unix-Zeit. Fehlt, wenn kein solches Token abläuft. |

### Agent und Webserver {#agent-and-web-server}

| Reihe | Typ | Labels | Bedeutung |
| --- | --- | --- | --- |
| `hostashi_agent_ops_total` | counter | `op`, `result` | Aufrufe des Panels an den Root-Agent. `op` ist die Operation, etwa `web.apply`. `result` ist `ok`, ein Fehlercode (`bad_request`, `invalid_argument`, `unknown_operation`, `not_found`, `conflict`, `failed_precondition`, `internal`), `unavailable`, wenn der Agent nicht erreichbar war, oder `error`. |
| `hostashi_agent_op_duration_seconds` | histogram | `op` | Wie lange Agent-Aufrufe gedauert haben. |
| `hostashi_web_apply_total` | counter | `result` | An den Agent geschickte Webserver-Konfigurationen, `ok` oder `error`. |
| `hostashi_web_generation` | gauge | | Nummer der Webserver-Konfiguration, die der Agent zuletzt angenommen hat; `0` bis zur ersten nach dem Start des Panels. |
| `hostashi_agent_snapshot_up` | gauge | | `1`, wenn der Agent die letzte Anfrage nach dem Status pro Site unten beantwortet hat, sonst `0`. |
| `hostashi_agent_site_usage_up` | gauge | | `1`, wenn der Agent die letzte Anfrage nach der Nutzung der Sites unten beantwortet hat, sonst `0`. |

Antwortet der Agent nicht, fehlen die Reihen, die von ihm kommen, in dieser Abfrage, und die passende `_up`-Reihe ist `0`. Alarmiere auf `_up`, nicht auf fehlende Reihen.

### Zertifikate {#certificates}

| Reihe | Typ | Labels | Bedeutung |
| --- | --- | --- | --- |
| `hostashi_tls_cert_not_after_timestamp_seconds` | gauge | `site`, `cert` | Ablauf eines aktiven Zertifikats, als Unix-Zeit. Bei einer Site sind `site` und `cert` ihr Systemname. Das eigene Zertifikat des Panels hat ein leeres `site` und `cert="_panel"`. |

### Sites: Status {#sites-status}

| Reihe | Typ | Labels | Bedeutung |
| --- | --- | --- | --- |
| `hostashi_site_php_up` | gauge | `site`, `php_version` | `1`, wenn das PHP-FPM der Site läuft. Nur für Sites mit PHP. |
| `hostashi_site_php_memory_bytes` | gauge | `site`, `php_version` | Arbeitsspeicher des PHP-FPM der Site. |
| `hostashi_site_disk_used_bytes` | gauge | `site` | Speicherplatz des Home-Verzeichnisses der Site bei der letzten Messung. Hostashi misst etwa alle 15 Minuten, der Wert hinkt also hinterher. |
| `hostashi_site_disk_measured_timestamp_seconds` | gauge | `site` | Wann der Speicherplatz gemessen wurde, als Unix-Zeit. Fehlt bis zur ersten Messung. |
| `hostashi_site_object_cache_up` | gauge | `site` | `1`, wenn der [Objekt-Cache](Object-cache.md) der Site läuft. Nur für Sites mit Cache. |
| `hostashi_site_object_cache_memory_bytes` | gauge | `site` | Arbeitsspeicher des Objekt-Caches der Site. |
| `hostashi_site_object_cache_max_bytes` | gauge | `site` | Die eingestellte Größe des Objekt-Caches der Site. |

### Sites: Nutzung {#sites-usage}

Das sind dieselben Zahlen wie auf den Seiten zur [Site-Nutzung](Site-usage.md). Die Zähler beginnen wieder bei null, wenn die Control Group einer Site neu angelegt wird oder der Agent neu startet; `rate()` und `increase()` von Prometheus behandeln das als Zähler-Reset.

| Reihe | Typ | Labels | Bedeutung |
| --- | --- | --- | --- |
| `hostashi_site_cpu_seconds_total` | counter | `site` | CPU-Zeit der Prozesse der Site, samt ihren SSH- und SFTP-Sitzungen. |
| `hostashi_site_memory_bytes` | gauge | `site` | Arbeitsspeicher, den die Prozesse der Site nutzen, ohne den Datei-Cache. |
| `hostashi_site_tasks` | gauge | `site` | Prozesse und Threads der Site. |
| `hostashi_site_io_bytes_total` | counter | `site`, `direction` | Bytes, die die Prozesse der Site von der Disk gelesen (`read`) und auf sie geschrieben (`write`) haben. |
| `hostashi_site_http_bytes_total` | counter | `site`, `direction` | Web-Traffic der Site: `in` von Besuchern, `out` von nginx. |
| `hostashi_site_http_requests_total` | counter | `site` | Anfragen, die nginx für die Site beantwortet hat. |

### Go und Prozess {#go-and-process}

Die Standardreihen `go_*` und `process_*` des Prometheus-Go-Clients beschreiben den Panel-Prozess selbst: Arbeitsspeicher, Goroutinen, offene Dateien, CPU-Zeit und Startzeit. Sie decken weder den Agent noch die Sites ab.

## Beispielalarme {#example-alerts}

```yaml
groups:
  - name: hostashi
    rules:
      - alert: HostashiAgentDown
        expr: hostashi_agent_snapshot_up == 0
        for: 5m
      - alert: HostashiCertificateEndsSoon
        expr: hostashi_tls_cert_not_after_timestamp_seconds - time() < 14 * 86400
      - alert: HostashiSitePHPDown
        expr: hostashi_site_php_up == 0
        for: 5m
      - alert: HostashiMetricsTokenEndsSoon
        expr: hostashi_metrics_token_expiry_timestamp_seconds - time() < 14 * 86400
```

Hostashi erneuert Zertifikate etwa 30 Tage vor Ablauf, ein Zertifikat mit weniger als 14 verbleibenden Tagen heißt also, dass die Erneuerung fehlgeschlagen ist.

## Sicherheit {#security}

- Metriken sind aus, bis ein Admin sie einschaltet, und nur Tokens von Admins können sie lesen.
- Ein Token nur mit `metrics:read` kann sonst nichts lesen. Gib dem Monitoring-Token keine anderen Scopes.
- Nimm für jeden Scraper ein eigenes Token, damit du eines widerrufen kannst, ohne die anderen zu treffen.
- Die Zahlen enthalten keine Secrets, Domains, Benutzernamen oder IP-Adressen, aber die Systemnamen aller Sites und ihre Last. Behandle sie als intern.
- Nimm auf Servern mit Site-Benutzern, denen du nicht vertraust, lieber das Token als den lokalen Listener.
