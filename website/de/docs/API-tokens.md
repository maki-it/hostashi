---
tags:
  - API
  - Benutzer
  - Sicherheit
source_hash: 027786f0a83a
---

# API-Tokens

**Für:** alle mit einem Panel-Konto.
{ .hs-for }

Mit einem API-Token nutzt ein Skript, ein Monitoring-System, ein Deploy-Job oder die Kommandozeile `hostashi` die API des Panels in deinem Namen. Du kannst mehrere Tokens haben, eines pro Aufgabe, und jedes hat eigenen Namen, eigene Scopes, Sites und Laufzeit. Widerrufst du ein Token, hört nur die Aufgabe auf zu funktionieren, die es benutzt hat.

Ein Token bekommt nie mehr als dein Konto: nur die Scopes, die deine [Rolle](Users-and-roles.md) nutzen darf, und nur die Sites, die du erreichst. Wird dein Konto deaktiviert, funktionieren auch seine Tokens nicht mehr.

Für einen KI-Assistenten leg ein Token mit der Vorgabe **KI-Assistent (nur lesen)** an; siehe [KI-Assistenten (MCP)](AI-assistants.md).

![API-Tokens auf der Kontoseite](images/account-tokens.png)

## Token anlegen {#create-a-token}

1. Öffne **Dein Konto** (dein Name unten im Menü) und geh zu **API-Tokens**.
2. Klick auf **Neues Token** und gib ihm einen Namen, der sagt, was es benutzt, zum Beispiel „Uptime-Monitoring“.
3. Wähle, was das Token darf. **Nur lesen** hakt die lesenden Scopes an, **Alles außer hohem Risiko** alles außer den Scopes mit *hohes Risiko*, **Nichts** leert die Liste. Wähle Scopes mit hohem Risiko wie `files:write` oder `cron:write` nur, wenn die Aufgabe sie braucht.
4. Lass **Alle Sites, die ich erreiche, auch spätere** an, oder nimm den Haken weg und wähle die Sites. Ein auf einige Sites beschränktes Token funktioniert nur auf diesen Sites; es kann nichts, was den ganzen Server betrifft, etwa eine Site anlegen, eine klonen (ein Klon ist eine neue Site) oder Domains parken.
5. Stell ein, wie viele Tage das Token gilt, 1 bis 365. **Läuft nie ab** ist für eine Aufgabe, um die du dich selbst kümmerst; so ein Token funktioniert, bis du es widerrufst.
6. Klick auf **Token anlegen**.

![Ein neues API-Token](images/account-token-new.png)

Das Panel zeigt das Token dann einmal. Kopier es in deinen Passwortmanager oder den Secret-Speicher deines CI-Systems und klick auf **Ich habe es gespeichert**. Hostashi speichert nur einen Hash und kann es nicht noch einmal zeigen; geht es verloren, [rotiere das Token](#rotate-a-token), um ein neues Secret zu bekommen.

![Das Token wird einmal gezeigt](images/account-token-created.png)

Tokens anlegen, auflisten, rotieren und widerrufen geht nur mit einer Anmeldung im Browser. Ein Token kann keine anderen Tokens anlegen.

## Token benutzen {#use-a-token}

Schick es im Header `Authorization`:

```sh
curl -H "Authorization: Bearer $HOSTASHI_TOKEN" https://panel.example.com/api/v1/sites
```

Für die Kommandozeile gib es über stdin weiter oder setz `HOSTASHI_URL` und `HOSTASHI_TOKEN` (siehe [Kommandozeile](Command-line.md)):

```sh
pass show hostashi/ci | hostashi login -token https://panel.example.com
```

`hostashi login` ohne `-token` legt über den Browser ein Token für dich an, mit derselben Auswahl an Scopes, Sites und Laufzeit. Diese Tokens erscheinen hier ebenfalls, benannt nach dem Computer.

## Token rotieren {#rotate-a-token}

Beim Rotieren bekommt ein Token ein neues Secret und behält alles andere. So ersetzt du ein Token, das geleakt ist, das ein ausgeschiedener Kollege gesehen hat oder das abgelaufen ist, ohne es neu einzurichten.

1. Klick auf den Rotieren-Button am Ende der Zeile. Es gibt ihn für gültige und abgelaufene Tokens; hak **Widerrufene und abgelaufene Tokens zeigen** an, um die abgelaufenen zu sehen. Ein widerrufenes Token lässt sich nicht rotieren; leg ein neues an.
2. Das Formular ist mit den Scopes, Sites und der Laufzeit des Tokens vorbelegt. Ändere sie, wenn die Aufgabe mehr oder weniger braucht. Du kannst nur wählen, was deine Rolle jetzt darf; ein Scope, den deine Rolle nicht mehr hat, wird genannt und fällt weg. Der Name bleibt.
3. Klick auf **Token rotieren** und speichere das neue Token, das wie ein neues einmal gezeigt wird.

![Ein Token rotieren](images/account-token-rotate.png)

Das alte Secret funktioniert sofort nicht mehr: Was es noch benutzt, bekommt ab diesem Moment `401`, trag das neue Token also gleich danach ein. Die Laufzeit zählt ab dem Tag des Rotierens neu. **Zuletzt benutzt** ist danach leer, so siehst du, wann die Aufgabe das neue Secret zum ersten Mal benutzt.

![Das neue Secret wird einmal gezeigt](images/account-token-rotated.png)

Über die API macht `POST /api/v1/tokens/{id}/rotate` dasselbe; Felder, die du weglässt, behalten den Wert des Tokens (siehe [API-Referenz](https://hostashi.com/docs/api/)).

## Token widerrufen {#revoke-a-token}

Klick auf den Widerrufen-Button am Ende der Zeile und bestätige. Alles, was das Token benutzt, bekommt sofort `401`. Widerrufene und abgelaufene Tokens bleiben zur Nachverfolgung in der Liste; hak **Widerrufene und abgelaufene Tokens zeigen** an, um sie zu sehen.

Die Liste zeigt, wann und von welcher Adresse jedes Token zuletzt benutzt wurde, so fällt ein Token, das niemand mehr benutzt, leicht auf. Ein Token, das innerhalb von 30 Tagen abläuft, ist mit **Läuft bald ab** markiert.

Jedes neue Token, jedes Rotieren und jeder Widerruf wird ins [Audit-Log](Audit-log.md) geschrieben, und du bekommst bei einem neuen oder rotierten Token eine E-Mail, wenn du [eine Adresse gesetzt hast](Email-notifications.md).

Pro Konto gibt es bis zu 100 gültige Tokens.

Mehrere Tokens lassen sich in der Liste auf einmal widerrufen: siehe [Massenaktionen](Bulk-actions.md).

## Einschränken, woher Tokens angenommen werden {#limit-where-tokens-are-accepted-from}

Admins können Tokens nur von bekannten Adressen erlauben, zum Beispiel vom Büro, dem VPN und den CI-Runnern. Öffne **Firewall**, geh zur Karte **API-Tokens** und gib eine IP-Adresse oder einen CIDR-Bereich pro Zeile ein. Eine leere Liste nimmt Tokens von überall an.

![Woher API-Tokens angenommen werden](images/firewall-api-tokens.png)

Die Liste gilt sofort für die Tokens jedes Kontos. Sie ist keine Firewall-Regel, funktioniert also ohne die Hostashi-Firewall und hat kein Rollback; Anmeldungen im Browser sind nicht betroffen, eine falsche Liste kann dich also nicht aus dem Panel aussperren. Ein Token, das von einer anderen Adresse benutzt wird, bekommt `403 ip_not_allowed`, und der Versuch wird ins Audit-Log geschrieben.

Der Server selbst, `127.0.0.1` und `::1`, ist immer erlaubt, damit der Befehl `hostashi` auf ihm weiter funktioniert, egal was in der Liste steht. Auch von dort braucht es ein Token, ein lokaler Benutzer des Servers (zum Beispiel das SSH-Konto einer Site) bekommt also nicht mehr als von jeder anderen Adresse.
