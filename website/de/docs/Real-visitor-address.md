---
tags:
  - Domains
  - Sicherheit
source_hash: d0d9a9097e41
---

# Echte IP

**Für:** alle, die die Site ändern dürfen; eigene Proxy-Adressen nur Admins.
{ .hs-for }

Hinter einem CDN wie Cloudflare oder hinter einem Load Balancer scheint jede Anfrage vom Proxy zu kommen. Die Logs der Site, `REMOTE_ADDR` in PHP, `X-Real-IP` bei Apps und Proxy-Sites und die Ausnahmeliste der Wartungsseite sehen dann alle die Adresse des Proxys statt der des Besuchers.

Mit eingeschalteter Einstellung nimmt nginx die Adresse des Besuchers aus einem Header, aber nur bei Verbindungen von den Proxys, denen du vertraust. Eine Anfrage von irgendwo sonst behält ihre eigene Adresse, egal welche Header sie sendet. Die Einstellung gilt pro Site und ist standardmäßig aus.

## Einschalten {#switch-it-on}

1. Öffne die Site und geh zum Tab **Betrieb › Echte IP**.
2. Hak unter **Echte IP** die Option **Diese Site steht hinter einem Proxy oder CDN** an.
3. Wähle die Proxys, denen vertraut wird:
   - **Cloudflare** vertraut den veröffentlichten Edge-Bereichen von Cloudflare. Die Karte zeigt, wie viele es sind und von welchem Tag die Liste stammt.
   - **Eigene Proxys** sind Adressen oder Bereiche deines eigenen Load Balancers oder eines anderen CDN, eine pro Zeile, höchstens 256.
4. Lass den Header auf **X-Forwarded-For**, außer dein Proxy sendet die Adresse woanders.
5. Klick auf **Speichern**. nginx nutzt die Einstellung sofort.

Schalte das nur ein, wenn die Site wirklich hinter diesem Proxy steht. Besucher, die den Server direkt erreichen, am Proxy vorbei, zeigen weiter ihre eigene Adresse. Soll die Site nur über den Proxy erreichbar sein, lass die Ports 80 und 443 nur vom Proxy aus durch, in deiner eigenen Firewall oder der des Servers.

## Header {#headers}

| Header | Wann |
|--------|------|
| `X-Forwarded-For` (empfohlen) | Cloudflare und fast alle anderen Proxys und Load Balancer. nginx nimmt die Adresse ganz rechts, die kein vertrauter Proxy ist, damit Adressen, die ein Besucher selbst in den Header schreibt, nicht zählen. |
| `X-Real-IP` | Proxys, die dort eine Adresse senden, zum Beispiel manche nginx-Setups. |
| `CF-Connecting-IP` | Der eigene Header von Cloudflare. |
| `True-Client-IP` | Akamai und Cloudflare Enterprise. |

Bei einer Kette, zum Beispiel deinem eigenen Load Balancer hinter Cloudflare, muss jedem Glied vertraut werden: Hak Cloudflare an und füg den Load Balancer unter **Eigene Proxys** hinzu.

## Eigene Proxy-Adressen {#own-proxy-addresses}

Nur Admins fügen eigene Proxy-Adressen hinzu, weil sie auch in die Nie-sperren-Liste von fail2ban für den ganzen Server kommen (siehe unten). Andere Benutzer sehen die Adressen nur lesend und können sie entfernen.

Das Panel lehnt Bereiche ab, denen nie vertraut werden darf:

- breiter als `/8` (IPv4) oder `/16` (IPv6),
- Loopback-, Link-Local-, Multicast- und unspezifizierte Adressen,
- jede Adresse dieses Servers selbst, auch private. Jeder Site-Benutzer kann sich von dort mit beliebigen Headern verbinden, so könnte ein Site-Benutzer bestimmen, welche Adresse eine andere Site sieht.

Private Bereiche wie `10.0.0.0/8` oder `fd00::/8` sind für einen Load Balancer in einem privaten Netz in Ordnung.

## Das Zugriffslog {#the-access-log}

Eine Site mit eingeschalteter Einstellung schreibt die eigene Adresse des Proxys ans Ende jeder Zeile im Zugriffslog, als `proxy=…`, damit du weiter siehst, über welche Edge eine Anfrage kam. Die Ansicht [Site-Logs](Site-logs.md) zeigt die Zeilen wie bisher.

## fail2ban {#fail2ban}

fail2ban sperrt nie einen vertrauten Proxy, weil die Sperre einer Cloudflare-Edge jeden Besucher blockieren würde, der über sie kommt. Das heißt auch, dass die Sperren von fail2ban Besucher nicht aufhalten, die über den Proxy kommen: Die Sperre trifft die Adresse des Besuchers, die Verbindung kommt aber vom Proxy. Die Login-Drossel des Panels selbst arbeitet weiter mit der echten Adresse. Blockier unerwünschte Besucher im Proxy selbst, zum Beispiel mit den WAF-Regeln von Cloudflare.

## Die Adresse des Panels {#the-panels-own-address}

Steht auch der Hostname des Panels hinter einem Proxy, stellen Admins dasselbe auf der Seite [**System**](System-settings.md) im Tab **Panel** unter **Echte IP des Panels** ein. Audit-Log, Login-Drossel und Ausnahmeliste des Panels sehen dann die Adresse des Besuchers.

## Wie die Cloudflare-Liste aktuell bleibt {#how-the-cloudflare-list-stays-current}

Die Liste wird mit Hostashi ausgeliefert; Server laden sie nie herunter. Einmal pro Woche vergleicht ein Workflow sie mit den veröffentlichten Listen von Cloudflare und öffnet einen Pull Request, wenn sie sich ändern. Ein Maintainer prüft ihn, und das nächste Release bringt die neue Liste.

## API {#api}

- `GET` und `PUT /api/v1/sites/{name}/real-ip` mit einem Body wie `{"cloudflare": true, "ranges": ["10.0.0.2"], "header": "X-Forwarded-For"}`; `{}` schaltet die Einstellung aus. Tokens brauchen `sites:read` oder `sites:write`.
- `GET` und `PUT /api/v1/settings/panel-real-ip` für das Panel, nur für Admins im Browser.

Ein abgelehnter Bereich antwortet mit `422 real_ip_rejected` und dem Grund. Jede Änderung kommt ins [Audit-Log](Audit-log.md).
