---
tags:
  - Domains
  - HTTPS
  - DNS
source_hash: 0d155154dfed
---

# DNS-Konten

**Für:** Admins. Manager und Benutzer sehen, welche Prüfung eine Site nutzt, können sie aber nicht auf DNS umstellen, weil DNS Zertifikate für Namen holen kann, die nicht auf diesen Server zeigen.
{ .hs-for }

Standardmäßig prüft Let's Encrypt eine Domain über HTTP: Es holt eine Datei von Port 80 des Servers, auf den die Domain zeigt. Mit einem DNS-Konto kann Hostashi die Domain stattdessen über DNS nachweisen (DNS-01): Es schreibt über die API deines DNS-Anbieters einen kurzlebigen TXT-Eintrag. Das hilft, wenn

- Port 80 geschlossen ist oder die Site hinter einem Proxy steht, der die Prüfung nicht durchlässt,
- du das Zertifikat haben willst, bevor die Domain auf diesen Server zeigt, zum Beispiel beim Umzug einer Site,
- und später für Wildcard-Namen wie `*.example.com`, die Let's Encrypt nur über DNS ausstellt.

Hostashi betreibt selbst kein DNS. Es legt nur `_acme-challenge`-TXT-Einträge bei deinem Anbieter an und löscht sie wieder.

![Die Seite DNS-Konten](images/dns-accounts.png)

## Anbieter {#providers}

| Anbieter | Was Hostashi braucht |
|----------|----------------------|
| Cloudflare | Ein API-Token mit **Zone: Read** und **DNS: Edit**, nur auf den nötigen Zonen. Nie den globalen API-Key. |
| Hetzner | Ein API-Token mit Lese- und Schreibrechten für ein Hetzner-Cloud-Projekt. Nimm ein eigenes Projekt, das nur DNS-Zonen enthält: Ein Token eines Projekts mit Servern kann diese löschen. Tokens der alten DNS Console funktionieren nicht. |
| INWX | Benutzername und Passwort, dazu das Shared Secret, wenn das Konto Zwei-Faktor-Anmeldung nutzt. Nimm einen Unterbenutzer nur mit DNS-Rechten, wenn dein Konto das anbietet. |

## Konto hinzufügen {#add-an-account}

1. Geh zu **Verwaltung › DNS-Konten** und klick auf **DNS-Konto hinzufügen**.
2. Wähle den Anbieter, gib dem Konto einen Namen und liste seine Zonen auf, eine pro Zeile, zum Beispiel `example.com`.
3. Gib die Zugangsdaten ein und klick auf **DNS-Konto hinzufügen**.

![Ein INWX-Konto hinzufügen](images/dns-account-new.png)

Hostashi prüft dann den Zugang: Es legt in jeder Zone einen Testeintrag `_acme-challenge.<zone>` an und löscht ihn wieder. Die Liste zeigt **Darf schreiben** oder **Fehlgeschlagen** mit der Antwort des Anbieters. Eine fehlgeschlagene Prüfung hält dich nicht vom Speichern ab; korrigiere das Token oder die Zonen und klick auf **Prüfen**.

Die Zugangsdaten werden verschlüsselt gespeichert und nie wieder angezeigt, auch Admins nicht. Um sie zu ändern, bearbeite das Konto und hak **Zugangsdaten ersetzen** an; sonst bleiben sie, wie sie sind.

Jede Zone gehört zu einem Konto. Eine Zone darf eine Subdomain sein, zum Beispiel `acme.example.net`.

## Welches Konto eine Domain nutzt {#which-account-a-domain-uses}

Für jede Domain schaut Hostashi auf den Namen, den der TXT-Eintrag haben muss: `_acme-challenge.<domain>` oder das Ziel eines CNAME dort. Das Konto, dessen Zone diesen Namen abdeckt, bei mehreren das mit der längsten Zone, schreibt den Eintrag. Eine Domain, die kein Konto abdeckt, kann DNS nicht nutzen: Das Panel sagt, welcher Challenge-Name fehlt.

## Empfohlen: eine eigene Zone für die Challenges {#recommended-a-separate-zone-for-the-challenges}

Ein Token, das deine echten Zonen bearbeiten darf, kann auch deine MX- oder A-Einträge ändern. Das vermeidest du, indem du nur die Challenge-Einträge an eine Zone delegierst, die für nichts anderes da ist:

1. Leg eine Zone an, zum Beispiel `acme.example.net`, bei einem Anbieter, den Hostashi unterstützt, und füge ein DNS-Konto nur für diese Zone hinzu.
2. Füge einmal pro Domain einen CNAME im eigenen DNS der Domain hinzu, wo auch immer es liegt:

   ```text
   _acme-challenge.example.com.  CNAME  example.com.acme.example.net.
   ```

3. Hostashi folgt dem CNAME und schreibt den TXT-Eintrag in `acme.example.net`.

Das eigene DNS der Domain kann dann bei jedem Anbieter bleiben, auch bei einem, den Hostashi nicht unterstützt, und das Token hat keine Rechte auf deinen echten Zonen.

## Site auf DNS umstellen {#switch-a-site-to-dns}

Wähle im Tab **Domains & HTTPS › HTTPS** der Site unter **Prüfung durch Let's Encrypt** **DNS: ein TXT-Eintrag über ein DNS-Konto**. Hostashi lehnt die Umstellung ab, wenn eine Domain der Site kein Konto hat. Das aktuelle Zertifikat bleibt; seine Erneuerungen, **Jetzt erneuern** und ein neues Zertifikat nach einem Domain-Wechsel laufen von da an über DNS.

![DNS im Tab HTTPS wählen](images/site-https-dns.png)

Für die eigene Adresse des Panels gibt es dieselbe Wahl auf der Seite [**System**](System-settings.md) im Tab **Panel** unter **Panel-Zertifikat**.

Ein Zertifikat über DNS dauert länger als eines über HTTP, meist eine bis drei Minuten: Hostashi wartet, bis die Nameserver der Zone den Eintrag zeigen, bevor Let's Encrypt ihn prüft.

## Konto entfernen {#remove-an-account}

**Entfernen** fragt vorher nach. Hostashi lehnt es ab, ein Konto zu entfernen oder ihm eine Zone wegzunehmen, solange eine Site oder das Panel ihr Zertifikat darüber per DNS holt. Stell diese zuerst auf HTTP um oder gib ihre Zonen einem anderen Konto.

## API {#api}

- `GET /api/v1/dns-providers` listet die Anbieter und ihre Felder.
- `GET` und `POST /api/v1/dns-accounts`, `GET`, `PUT` und `DELETE /api/v1/dns-accounts/{id}`, `POST /api/v1/dns-accounts/{id}/check`. Tokens brauchen `dns_accounts:read` oder `dns_accounts:write`; solche Tokens können nur Admins anlegen.
- `PUT /api/v1/sites/{name}/tls/challenge` und `PUT /api/v1/panel/tls/challenge` mit `{"challenge": "dns"}` oder `{"challenge": "http"}`.

Eine Domain ohne Konto antwortet mit `422 no_dns_account`; das Entfernen eines genutzten Kontos mit `409 dns_account_in_use`. Jede Änderung landet im [Audit-Log](Audit-log.md), die Zugangsdaten nie.

Auf der [Kommandozeile](Command-line.md) zum Beispiel:

```sh
hostashi api dns-accounts add label="INWX main" provider=inwx zones=example.com,acme.example.net 'credentials:={"username":"dns-user","password":"…"}'
hostashi api sites set-tls-challenge shop challenge=dns
```
