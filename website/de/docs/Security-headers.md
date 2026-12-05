---
tags:
  - Sicherheit
  - HTTPS
source_hash: e1a2c57eecfb
---

# Sicherheits-Header

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Eine Site kann die üblichen Sicherheits-Header mit jeder Antwort senden: bei Fehlerseiten, Dateien und den Antworten von PHP gleichermaßen. Du schaltest sie im Tab **Sicherheit › Sicherheits-Header** der Site ein. HSTS hat einen eigenen Schalter im Tab **Domains & HTTPS › HTTPS**.

## Header ändern {#change-the-headers}

1. Öffne die Site und geh zum Tab **Sicherheit › Sicherheits-Header**.
2. Wähle unter **Sicherheits-Header** für jeden Header einen Wert oder *Aus*.
3. Klick auf **Sicherheits-Header speichern**. nginx sendet die neuen Header sofort.

**Empfohlene verwenden** schaltet die drei Header ein, die neue Sites bekommen, siehe unten.

## Die Header {#the-headers}

| Feld | Header | Auswahl |
|------|--------|---------|
| MIME-Type-Sniffing | `X-Content-Type-Options` | aus, `nosniff` |
| In Frames anzeigen | `X-Frame-Options` | aus, `SAMEORIGIN` (nur auf dieser Site), `DENY` (nie) |
| Referrer | `Referrer-Policy` | aus oder einer der acht Standardwerte |
| Browser-Funktionen | `Permissions-Policy` | aus, *Streng* (Kamera, Mikrofon, Standort, Zahlung und USB für alle aus), eine eigene Richtlinie |
| Content Security Policy | `Content-Security-Policy` | aus, nur melden, durchsetzen; mit eigener Richtlinie |

Neue Sites, die im Panel oder über die API angelegt werden, starten mit `nosniff`, `SAMEORIGIN` und `strict-origin-when-cross-origin`. Sites, die es vorher schon gab, und aus CloudPanel importierte Sites starten ohne, damit sich für sie nichts ändert, bis du einen Header einschaltest.

## Content Security Policy {#content-security-policy}

Eine zu strenge Richtlinie macht eine Site sofort kaputt: Der Browser blockiert Skripte, Styles, Schriften oder Bilder, die die Richtlinie nicht erlaubt. Teste eine neue Richtlinie zuerst mit **Nur melden**. Der Browser meldet Verstöße dann nur in seiner Entwicklerkonsole. Bleibt die Konsole auf den wichtigen Seiten ruhig, stell auf **Durchsetzen** um.

Schreib die Richtlinie als Direktiven, getrennt durch `;`, zum Beispiel `default-src 'self'; img-src 'self' data:`. Das Panel lehnt unbekannte Direktiven ab, eine doppelt angegebene Direktive und Zeichen, die in einem Header nichts zu suchen haben, etwa `"`, `\` oder `$`.

## Wenn die Anwendung denselben Header sendet {#when-the-application-sends-the-same-header}

Ein hier eingeschalteter Header ersetzt den gleichnamigen Header, den die Anwendung selbst sendet, damit der Browser genau einen Wert bekommt. WordPress sendet zum Beispiel `X-Frame-Options: SAMEORIGIN` auf seiner Login-Seite; steht **In Frames anzeigen** auf `DENY`, bekommt die Seite nur `DENY`. Ein Header, der hier *Aus* ist, geht so durch, wie die Anwendung ihn sendet.

## Eigene nginx-Snippets {#custom-nginx-snippets}

Ein eigenes Snippet im Tab **Betrieb › nginx** darf keinen Header setzen, der hier eingeschaltet ist. Das Panel lehnt das Speichern eines solchen Snippets ab, und es lehnt das Einschalten eines Headers ab, den ein Snippet schon setzt. Entferne den Header vorher an einer der beiden Stellen.

Header, die ein Snippet innerhalb von `location /` hinzufügt, lassen die anderen Header der Site, etwa HSTS, nicht mehr wegfallen.
