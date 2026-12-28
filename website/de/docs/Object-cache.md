---
tags:
  - Leistung
  - PHP
  - WordPress
source_hash: 8843d095c2fb
---

# Objekt-Cache

Ein Objekt-Cache hält die Ergebnisse teurer Arbeit, etwa von Datenbankabfragen, zwischen Anfragen im Arbeitsspeicher. WordPress und viele andere PHP-Apps können über ein Plugin einen nutzen. Hostashi gibt jeder Site, die einen will, ihren eigenen Cache: einen Valkey-Server (einen quelloffenen Fork von Redis, der dasselbe Protokoll spricht), der als eigener Benutzer der Site läuft. Memcached gibt es nicht.

Der Cache ist aus, bis du ihn einschaltest. Er lauscht nur auf einem Socket, den der eigene Benutzer der Site öffnen kann, ohne Netzwerkport und ohne Passwort. Andere Sites und andere Benutzer auf dem Server erreichen ihn nicht. Er enthält nichts, was es wert wäre, behalten zu werden: Ein Neustart oder **Cache leeren** leert ihn, und er wird nicht gesichert.

## Einschalten {#switch-it-on}

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

1. Öffne die Site und geh zum Tab **App › Cache**.
2. Schalte unter **Objekt-Cache** den Cache ein. Er startet mit 64 MiB.
3. Für eine andere App als WordPress kopierst du die dort angezeigten Verbindungsdaten in die App.

![Der Tab Cache einer Site mit Seiten-Cache und Objekt-Cache](images/site-cache.png)

### WordPress {#wordpress}

Auf einer WordPress-Site verbindet das Panel WordPress für dich. Es installiert das Plugin *Redis Object Cache* von wordpress.org und aktiviert es. Es setzt diese Zeilen in `wp-config.php`, mit dem eingesetzten Namen der Site:

```php
define( 'WP_REDIS_SCHEME', 'unix' );
define( 'WP_REDIS_PATH', '/run/hostashi-valkey/<site>/valkey.sock' );
define( 'WP_REDIS_PREFIX', '<site>' );
```

Dann legt das Plugin sein Drop-in `wp-content/object-cache.php` an. Schaltest du den Cache aus, entfernt das Panel das Drop-in und deaktiviert das Plugin. Das Plugin und die Zeilen in `wp-config.php` bleiben, damit das Wiedereinschalten schnell geht. Das Plugin wird wie jedes andere aktualisiert, auch über den [WordPress-Überblick](WordPress.md#wordpress-overview).

Gehört `wp-content/object-cache.php` zu einem anderen Plugin, etwa einem anderen Cache-Plugin, lässt das Panel es in Ruhe und verbindet WordPress nicht. Entferne zuerst den Objekt-Cache dieses Plugins, wenn du den eigenen Cache der Site nutzen willst. Ein Drop-in von *Redis Object Cache*, das woandershin zeigt, wie nach einem Umzug von einem anderen Server, wird auf den Socket der Site umgestellt.

Andere Apps verbinden sich ohne Passwort mit dem Unix-Socket `/run/hostashi-valkey/<site>/valkey.sock`, Datenbank 0.

## Größe {#size}

**Für:** Admins und Manager sowie Agenturen auf ihren Sites.
{ .hs-for }

Die Größe ist 32 bis 1024 MiB und höchstens die Hälfte des Speicherlimits der Site, damit der Cache PHP nicht den nötigen Arbeitsspeicher wegnimmt. Ist der Cache voll, verwirft er die am längsten nicht genutzten Einträge. Ändere die Größe auf derselben Karte; der Cache startet neu und ist danach leer.

Der Arbeitsspeicher des Caches zählt zum Speicherlimit der Site, weil er in der eigenen Ressourcengruppe der Site läuft.

## Standard in einer Limit-Vorlage {#default-in-a-limit-preset}

**Für:** Admins.
{ .hs-for }

Eine Limit-Vorlage kann den Objekt-Cache für ihre Sites einschalten: Bearbeite unter **Limits** die Vorlage und wähle eine Größe unter **Standard für neue Sites**. Eine Site bekommt den Cache, wenn sie angelegt, importiert oder auf die Vorlage umgestellt wird. Änderst du die Größe in der Vorlage später, bekommen Sites, die der Vorlage folgen und den Cache an haben, die neue Größe; die Vorlage schaltet den Cache einer Site danach nie ein oder aus. Die Größe darf höchstens die Hälfte des Speicherlimits der Vorlage sein.

## Leeren und ausschalten {#flush-and-switch-off}

**Cache leeren** leert ihn sofort, zum Beispiel nach einer Änderung, die die App nicht bemerkt. Ausschalten stoppt den Cache und entfernt seine Einstellungen. Solange eine Site deaktiviert ist, ist auch ihr Cache gestoppt und startet wieder, wenn die Site aktiviert wird.

## Was der Cache ablehnt {#what-the-cache-refuses}

Befehle, die den Server selbst ändern (`CONFIG`, `SHUTDOWN`, `DEBUG`, `MODULE` und ähnliche), werden abgelehnt. Lesen, Schreiben, `FLUSHALL` und `INFO` funktionieren.

## Umzug von CloudPanel {#moving-from-cloudpanel}

Der Import bemerkt eine WordPress-Site, die einen Objekt-Cache genutzt hat (eine `wp-content/object-cache.php`), und schaltet den eigenen Cache der Site mit der Standardgröße ein. Auf dem alten Server hat sich das Plugin mit `127.0.0.1:6379` verbunden; diese Adresse gibt es auf Hostashi nicht. Bei *Redis Object Cache* stellt das Panel es auf den Socket der Site um, wenn es das nächste Mal das WordPress der Site liest, zum Beispiel wenn du den Tab **WordPress** öffnest. Bei einem anderen Plugin änderst du seine Einstellungen selbst, sonst kann es sich nicht verbinden, und die Site läuft ohne Cache.

## Zustand und Metriken {#health-and-metrics}

Die Seite **Zustand** prüft, dass jeder eingeschaltete Cache läuft und sein Socket privat ist und dass der serverweite Valkey-Dienst der Distribution aus bleibt. Mit eingeschalteten [Metriken](Metrics.md) bekommt Prometheus pro Site `hostashi_site_object_cache_up`, `hostashi_site_object_cache_memory_bytes` und `hostashi_site_object_cache_max_bytes`.
