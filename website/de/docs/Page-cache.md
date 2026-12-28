---
tags:
  - Leistung
  - PHP
  - WordPress
source_hash: 8a6885e74a72
---

# Seiten-Cache

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Der Seiten-Cache behält die Seiten, die PHP erzeugt, und liefert sie den nächsten Besuchern direkt aus nginx aus, ohne PHP zu starten. Eine gecachte Seite kostet fast keine CPU und keinen Arbeitsspeicher, so bleibt eine Site auch bei vielen Besuchern schnell, und PHP-Pools können öfter schlafen. Änderungen erscheinen spätestens nach der Cache-Dauer oder sofort, wenn der Cache geleert wird. Das macht nginx selbst, Varnish ist dafür nicht nötig.

Jede PHP-Site kann ihren eigenen Seiten-Cache haben. Er ist aus, bis du ihn einschaltest. Die gecachten Seiten liegen auf der Disk in einem Ordner, den nur der Webserver lesen kann, nicht im Home-Verzeichnis der Site, damit der eigene Code der Site sie nicht ändern kann.

## Einschalten {#switch-it-on}

1. Öffne die Site und geh zum Tab **App › Cache**.
2. Hak unter **Seiten-Cache** **Seiten dieser Site cachen** an.
3. Wähle die **Anwendung**, die **Cache-Dauer** und, falls nötig, **Ausgeschlossene Pfade** (unten).
4. Klick auf **Seiten-Cache speichern**.

![Der Tab Cache einer Site mit Seiten-Cache und Objekt-Cache](images/site-cache.png)

Der Schalter ist eine Checkbox, die beim Speichern wirkt, damit die richtige Anwendung und die ausgeschlossenen Pfade ab der ersten gecachten Seite gelten.

<div class="admonition warning" markdown>
<p class="admonition-title">Prüf, dass keine Seite persönliche Daten ohne Anmeldung zeigt</p>

Der Cache kann nicht erkennen, was eine Seite enthält. Zeigt deine Anwendung einem Besucher ohne Cookie und ohne Header `Cache-Control: private` persönliche Daten, zum Beispiel über ein Token in der Adresse, könnte ein anderer Besucher diese Seite bekommen. Schließ solche Pfade aus oder lass den Cache für diese Anwendung aus.
</div>

## Was nie gecacht wird {#what-is-never-cached}

Egal was du wählst, nginx gibt diese Anfragen immer an PHP weiter:

- jede Methode außer `GET` und `HEAD`, zum Beispiel abgeschickte Formulare;
- Anfragen mit einem Header `Authorization`;
- Antworten, die ein Cookie setzen oder `Cache-Control: private`, `no-store` oder `no-cache` oder `X-Accel-Expires: 0` sagen;
- Fehlerseiten außer 404.

Die **Anwendung** bringt eigene Regeln mit:

| Anwendung | Überspringt Anfragen mit diesen Cookies | Überspringt diese Pfade |
|-----------|----------------------------------------|-------------------------|
| **WordPress** | angemeldete Benutzer, passwortgeschützte Beiträge, Kommentarautoren | `/wp-admin/`, `/wp-login.php`, `/wp-cron.php`, `/xmlrpc.php`, `/wp-json/`, Vorschauen |
| **WooCommerce** | wie WordPress, dazu die Warenkorb- und Session-Cookies | wie WordPress, dazu `/cart/`, `/checkout/`, `/my-account/`, Add-to-Cart- und `wc-ajax`-Anfragen |
| **Andere PHP-Anwendung** | jedes Cookie | keine |

*Andere PHP-Anwendung* ist für jede Anwendung sicher, weil ein Cookie eine Session bedeuten kann. Sites, die jedem Besucher Analyse- oder Consent-Cookies setzen, bekommen dann weniger Seiten aus dem Cache.

## Cache-Dauer und ausgeschlossene Pfade {#cache-time-and-excluded-paths}

Die **Cache-Dauer** ist 1, 5, 10, 30 oder 60 Minuten, standardmäßig 10. So lange wird eine Seite behalten und danach erneut von PHP geholt.

**Ausgeschlossene Pfade** nehmen einen Pfad pro Zeile, bis zu 50: `/path` ist nur diese Seite, `/path*` jede Adresse, die damit beginnt. Nimm sie für Seiten, die immer frisch sein müssen oder sich pro Besucher unterscheiden, zum Beispiel eine übersetzte Warenkorbseite wie `/warenkorb*`.

## Größe {#size}

**Für:** Admins und Manager sowie Agenturen auf ihren Sites.
{ .hs-for }

Die Größe ist 64 MB bis 4 GB, standardmäßig 256 MB. Die gecachten Seiten zählen zum Speicherlimit der Site. Ist der Cache voll, verwirft nginx die am längsten nicht genutzten Seiten. Benutzer sehen die Größe, können sie aber nicht ändern.

Eine [Limit-Vorlage](Limits.md) kann neuen Sites einen Seiten-Cache geben: Wähle in der Vorlage eine Größe unter **Seiten-Cache**. Eine Site, die noch nie einen Seiten-Cache hatte, startet mit den strengen Regeln *Andere PHP-Anwendung*; stell die Site danach auf WordPress oder WooCommerce um, um mehr Seiten aus dem Cache auszuliefern. Wie beim Objekt-Cache schaltet die Vorlage den Cache ein, wenn eine Site angelegt, importiert oder auf die Vorlage umgestellt wird, und schaltet ihn später nie ein oder aus.

## Cache leeren {#empty-the-cache}

**Cache leeren** auf derselben Karte entfernt alle gecachten Seiten auf einmal; die nächsten Besuche füllen ihn wieder. Git-Deploys leeren ihn nach jedem neuen Release, und bei WordPress leert das Panel ihn selbst, wenn sich Inhalte ändern, siehe [WordPress](WordPress.md#the-page-cache-empties-itself-when-content-changes). Er lässt sich alle paar Sekunden einmal leeren.

Eine andere Anwendung kann den Cache beim Speichern mit einem [API-Token](API-tokens.md) leeren, das nur den Scope `pagecache:purge` hat, beschränkt auf diese Site:

```sh
curl -X POST -H "Authorization: Bearer $TOKEN" \
  https://panel.example.com/api/v1/sites/<site>/page-cache/purge
```

## Prüfen, ob es funktioniert {#check-that-it-works}

Jede Antwort einer Site mit Seiten-Cache trägt den Header `X-Cache`:

| Wert | Bedeutung |
|------|-----------|
| `HIT` | aus dem Cache ausgeliefert |
| `MISS` | noch nicht im Cache; diese Antwort füllt ihn |
| `BYPASS` | eine der Regeln oben hat die Anfrage an PHP geschickt |
| `EXPIRED` | die gecachte Seite war zu alt und wurde neu geholt |

```sh
curl -sI https://example.com/ | grep -i x-cache
```

Solange eine Site deaktiviert oder in Wartung ist, wird der Cache nicht genutzt. Danach startet er leer.

## API {#api}

- `GET` und `PUT /api/v1/sites/{name}/page-cache` lesen und ändern Schalter, Anwendung, Cache-Dauer und ausgeschlossene Pfade (Scopes `sites:read`, `sites:write`).
- `PUT /api/v1/sites/{name}/page-cache/size` ändert die Größe (`sites:write`, Admins, Manager und Agenturen).
- `POST /api/v1/sites/{name}/page-cache/purge` leert ihn (`pagecache:purge`).
