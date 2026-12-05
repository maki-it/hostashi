---
tags:
  - Erste Schritte
  - Panel-Admin
source_hash: 1eb7ee5a8bf5
---

# Erste Schritte im Panel

**Für:** den ersten Panel-Admin, direkt nach der [Installation](Install.md).
{ .hs-for }

## 1. Admin-Konto anlegen {#1-create-the-admin-account}

Öffne den Link, den der Installer am Ende ausgegeben hat, zum Beispiel `https://panel.example.com:8443/#/setup/3f9c…`. Auf einem neuen Server zeigt das Panel **Ersteinrichtung** mit dem bereits eingetragenen Setup-Token. Wähle einen Benutzernamen und ein Passwort. Ohne den Link öffnest du die Panel-Adresse und gibst das Token von Hand ein.

Token verloren? Auf dem Server gibt `sudo hostashi setup-token` es erneut aus. Es gilt 24 Stunden nach der Installation.

## 2. Zweiten Faktor hinzufügen {#2-add-a-second-factor}

Admins und Manager brauchen einen zweiten Faktor. Bis du einen hinzufügst, lässt dich das Panel nichts anderes tun.

- **Authenticator-App (TOTP):** Scanne den QR-Code mit einer App wie Aegis, 2FAS oder deinem Passwortmanager und gib den aktuellen Code ein. Danach zeigt das Panel **Wiederherstellungscodes**. Jeder funktioniert einmal, anstelle eines Codes aus der App. Bewahre sie außerhalb des Servers auf, zum Beispiel in deinem Passwortmanager.
- **Passkey:** Füge einen unter **Dein Konto → Anmeldung und Sicherheit** hinzu. Ein Passkey ersetzt Passwort und Code: Du meldest dich mit Fingerabdruck, Gesicht oder PIN deines Geräts an. Passkeys brauchen das Panel unter seinem Hostnamen (`--panel-domain`).

Wenn du beides verlierst, siehe [Wiederherstellung](Recovery.md).

## 3. Zustand des Servers ansehen {#3-look-at-the-servers-health}

Öffne **Server → Zustand**. Dort laufen dieselben Prüfungen wie bei `hostashi doctor`, und du siehst, was Aufmerksamkeit braucht, zum Beispiel eine Disk-Quota, die auf ihren Neustart wartet.

## 4. Backups einrichten {#4-set-up-backups}

Öffne **Server → Backups** und trag ein, wohin die Backups gehen: auf einen beliebigen SFTP-Server, zum Beispiel eine Hetzner Storage Box, ein NAS oder einen anderen Linux-Server, oder auf S3-kompatiblen Speicher. Siehe [Backups](Backups.md). Gib danach die Backup-Schlüssel einmal auf dem Server aus und bewahre sie außerhalb des Servers auf:

```sh
sudo hostashi backup key show
```

Ohne diese Schlüssel lassen sich Backups auf einem neuen Server nicht wiederherstellen.

## 5. Erste Site anlegen {#5-create-your-first-site}

Geh zu **Hosting → Sites → Neue Site**. Siehe [Sites](Sites.md).

## 6. Andere einladen {#6-invite-others}

Unter **Verwaltung → Benutzer** lädst du weitere Personen mit der Rolle `admin`, `manager`, `agency` oder `user` ein. Jede Person bekommt einen Link, um ihr eigenes Passwort zu setzen. Siehe [Benutzer und Rollen](Users-and-roles.md).

## 7. Sprache wählen {#7-choose-your-language}

Das Panel spricht Englisch und Deutsch. Unter **Dein Konto → Darstellung → Sprache** wählst du **English**, **Deutsch** oder **Wie der Browser**. Die Einstellung gehört zu deinem Konto und gilt deshalb in jedem Browser, mit dem du dich anmeldest. Anmelde- und Einrichtungsseite folgen dem Browser; das Sprachmenü unter dem Anmeldeformular schaltet sie um, und der Browser merkt sich diese Wahl. Ein Konto mit *Wie der Browser* übernimmt sie nach der Anmeldung, ein Konto mit Englisch oder Deutsch behält seine eigene. E-Mails nutzen dieselbe Einstellung; mit *Wie der Browser* sind sie auf Englisch. Siehe [E-Mail-Benachrichtigungen](Email-notifications.md#language).

## 8. Schnell finden {#8-find-things-fast}

Drück `Strg`+`K` (`Cmd`+`K` auf dem Mac) oder klick auf **Suche** und tipp einen Teil eines Namens. Die Suche findet deine Sites, die Bereiche jeder Site (etwa ihren PHP- oder Cron-Tab), geparkte Domains und die Seiten des Panels, aber nur die, die deine Rolle öffnen darf. Die englischen Seitennamen funktionieren auch auf Deutsch. Mit den Pfeiltasten und `Enter` öffnest du ein Ergebnis, mit `Esc` schließt du die Suche.
