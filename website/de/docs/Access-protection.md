---
tags:
  - Sicherheit
  - Sites
source_hash: b36cbdb0bf93
---

# Zugriffsschutz

**Für:** alle, die die Site ändern dürfen.
{ .hs-for }

Eine Site kann nur bestimmte Adressen hereinlassen, bestimmte Adressen sperren oder nach Benutzername und Passwort fragen: für die ganze Site oder nur für einzelne Pfade, etwa den Admin-Bereich eines CMS. nginx prüft das, bevor die Site eine Anfrage sieht, für jede Datei und Seite. Du stellst das im Tab **Sicherheit › Zugriff** der Site ein.

![Der Tab „Zugriff“ einer Site](images/site-access.png)

## IP-Regel {#ip-rule}

1. Öffne die Site und geh zum Tab **Sicherheit › Zugriff**.
2. Wähle unter **IP-Regel**:
   - **Alle dürfen zugreifen**: keine Regel.
   - **Nur diese Adressen dürfen zugreifen**: Jede andere Adresse bekommt *403 Forbidden*.
   - **Diese Adressen sperren**: Diese Adressen bekommen *403 Forbidden*.
3. Gib die Adressen oder Bereiche ein, etwa `203.0.113.7` oder `203.0.113.0/24`, eine pro Zeile, höchstens 256.
4. Klick auf **Speichern**.

Der Tab zeigt deine eigene Adresse, so wie das Panel sie sieht. Steht deine Adresse nicht auf einer Liste **Nur diese Adressen**, warnt dich der Tab vor dem Speichern.

## Passwortschutz {#password-protection}

1. Füg unter **Benutzer** zuerst mindestens einen Benutzer hinzu (siehe unten).
2. Hak unter **Passwort** die Option **Benutzername und Passwort abfragen** an.
3. Wähle **Für die ganze Site** oder **Nur für diese Pfade**. Pfade beginnen mit `/`, einer pro Zeile, höchstens 20. Ein Pfad deckt alles darunter ab, in beliebiger Groß- und Kleinschreibung: `/wp-admin` deckt `/wp-admin/` und `/WP-Admin/users.php` ab, aber nicht `/wp-administrator`.
4. Optional: Trag unter **Kein Passwort von diesen Adressen** Adressen ein, die nie ein Passwort brauchen, zum Beispiel dein Büro oder einen Uptime-Monitor. Die Adressen des Servers selbst werden abgelehnt, weil sich jede Site auf dem Server von ihnen aus verbinden könnte.
5. Klick auf **Speichern**.

Der Browser zeigt seinen eigenen Dialog für Benutzername und Passwort. Nach 10 falschen Passwörtern in 10 Minuten sperrt fail2ban die Adresse für eine Stunde, wie nach fehlgeschlagenen SSH-Logins.

Die Anwendung der Site bekommt bei Anfragen, die das Passwort brauchen, den `Authorization`-Header des Browsers nicht mehr, damit das Passwort nicht an die Anwendung gelangt. Wo kein Passwort abgefragt wird, geht der Header wie bisher durch.

Jede geschützte Anfrage kostet nginx ein paar Millisekunden für die Passwortprüfung. Schütze auf einer viel besuchten Site nur die Admin-Pfade.

## Benutzer {#users}

![Ein neuer Benutzer mit erzeugtem Passwort](images/site-access-password.png)

- **Benutzer hinzufügen:** Gib einen Benutzernamen ein (Buchstaben, Ziffern und `. _ @ -`, höchstens 64 Zeichen). Wähle **Starkes Passwort erzeugen** oder **Passwort selbst wählen** (12 bis 72 Zeichen). Ein erzeugtes Passwort wird einmal angezeigt: Kopier es, bevor du die Seite verlässt.
- **Neues Passwort** (Schlüssel-Icon): setzt ein neues Passwort für den Benutzer, erzeugt oder selbst gewählt.
- **Entfernen** (Mülleimer-Icon): fragt noch einmal nach und entfernt dann den Benutzer. Der letzte Benutzer bleibt, solange das Passwort an ist; schalte das Passwort vorher aus.

Eine Site hat höchstens 50 Benutzer. Das Panel speichert von jedem Passwort nur einen Hash; niemand kann ein Passwort zurücklesen.

Mehrere Benutzer lassen sich auf einmal entfernen: siehe [Massenaktionen](Bulk-actions.md).

## Was immer offen bleibt {#what-always-stays-open}

Let's Encrypt erreicht `/.well-known/acme-challenge/` weiterhin, damit Zertifikate sich weiter erneuern. Die Zustandsprüfung des Panels für die Site bleibt ebenfalls offen.

## Hinter einem CDN {#behind-a-cdn}

Hinter einem CDN wie Cloudflare kommt jede Anfrage von den Adressen des CDN. Schalte zuerst [Echte IP](Real-visitor-address.md) ein, sonst sehen die IP-Regel und die Adressen ohne Passwort das CDN statt des Besuchers.

## Site-Typen {#site-types}

Statische, PHP-, Node.js-, Python-, App- und Reverse-Proxy-Sites können den Zugriffsschutz nutzen. Eine Weiterleitungs-Site hat keinen Tab **Sicherheit › Zugriff**: nginx beantwortet die Weiterleitung, bevor es den Zugriff prüfen würde. Eine Site, die zur Weiterleitung wird, behält ihre Einstellung, aber sie wirkt erst, wenn die Site wieder einen anderen Typ bekommt.

## Eigene nginx-Snippets {#custom-nginx-snippets}

Ein eigenes Snippet im Tab **Betrieb › nginx** darf kein `allow`, `deny` oder `satisfy` nutzen, solange eine IP-Regel an ist, und kein `auth_basic`, `auth_basic_user_file` oder `satisfy`, solange das Passwort an ist. Das Panel lehnt das Speichern eines solchen Snippets ab, und es lehnt das Einschalten der Regel ab, solange ein Snippet diese Direktiven nutzt.

## Kommandozeile {#command-line}

```sh
hostashi api sites get-access blog
hostashi api sites add-access-user blog name=office
hostashi api sites set-access blog password:=true 'paths:=["/wp-admin"]'
hostashi api sites set-access blog ipMode=allow 'ips:=["203.0.113.0/24"]'
hostashi api sites set-access-user-password blog office
hostashi api sites delete-access-user blog office
```

`set-access` ersetzt die ganze Einstellung: Felder, die du weglässt, werden ausgeschaltet. Ohne `password` wird kein Benutzername und Passwort mehr abgefragt. `add-access-user` und `set-access-user-password` ohne `password=` erzeugen eines und geben es einmal aus.
