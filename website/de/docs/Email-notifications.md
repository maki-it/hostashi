---
tags:
  - Monitoring
  - Panel-Admin
source_hash: 448c13a8a6c2
---

# E-Mail-Benachrichtigungen

Hostashi kann Einladungen, Sicherheitshinweise und Benachrichtigungen per E-Mail verschicken. Es betreibt keinen Mailserver: Es übergibt jede Nachricht an ein SMTP-Relay, das du schon hast, etwa deinen eigenen Mailserver oder einen Versanddienst.

Diese Seite behandelt die E-Mails des Panels selbst. E-Mails, die das PHP einer Site verschickt, stehen unter [E-Mail-Versand](Sending-email.md).

E-Mail ist aus, bis ein Admin ein Relay einrichtet. Ohne funktioniert alles wie bisher: Das Panel zeigt Einladungslinks zum Kopieren, und Probleme erscheinen in der Übersicht und auf der Seite „Zustand“.

## Relay einrichten {#set-up-the-relay}

**Für:** Admins.
{ .hs-for }

1. Öffne **E-Mail** im Verwaltungsteil des Menüs.
2. Gib das Relay ein:
   - **Host** und **Port** des SMTP-Servers.
   - **Verschlüsselung**: *STARTTLS* (meist Port 587) oder *TLS* (meist Port 465). Hostashi verschickt nie Mails ohne Verschlüsselung und prüft immer das Zertifikat des Servers. Für ein Relay mit einem Zertifikat deiner eigenen CA füg diese CA unter **CA-Zertifikat (PEM)** ein.
   - **Benutzername** und **Passwort**, wenn das Relay eine Anmeldung verlangt. Hostashi schickt sie nur innerhalb der verschlüsselten Verbindung und speichert das Passwort mit dem Serverschlüssel verschlüsselt. Die Seite zeigt es nie wieder; lass das Feld leer, um es zu behalten.
   - **Absenderadresse** und **Absendername**: der Absender jeder E-Mail, zum Beispiel `panel@example.com` und `Hostashi`.
   - **Antwortadresse**, optional.
3. Speichere, gib dann unter **Senden an** deine eigene Adresse ein und schick eine Test-E-Mail. Die Seite zeigt die Antwort des Relays, zum Beispiel `535 5.7.8 authentication failed`, wenn etwas nicht stimmt.

Beispiele für Relay-Einstellungen (prüf die aktuellen Werte in der Dokumentation deines Anbieters):

| Relay | Host | Port | Verschlüsselung |
|---|---|---|---|
| Dein eigener Mailserver | `mail.example.com` | 587 | STARTTLS |
| Amazon SES (eu-central-1) | `email-smtp.eu-central-1.amazonaws.com` | 587 | STARTTLS |
| Brevo | `smtp-relay.brevo.com` | 587 | STARTTLS |
| Postmark | `smtp.postmarkapp.com` | 587 | STARTTLS |

**Die Zustellbarkeit ist Sache des Relays.** Richte bei deinem Anbieter SPF und DKIM für die Absenderdomain ein, sonst landen die E-Mails womöglich im Spam. Hostashi signiert Nachrichten nicht selbst.

Links in E-Mails zeigen auf die eigene Adresse des Panels (die `--panel-domain` des Installers), nie auf die Adresse, über die eine Anfrage hereinkam.

## Deine E-Mail-Adresse {#your-email-address}

**Für:** jedes Konto.
{ .hs-for }

Gib unter **Dein Konto → E-Mail** deine Adresse ein. Hostashi schickt einen Link dorthin; die Adresse wird erst genutzt, wenn du diesen Link öffnest (innerhalb von 24 Stunden). Eine Änderung der Adresse schickt einen Hinweis an die alte. Lädt dich ein Admin mit einer Adresse ein, bestätigt das Annehmen der Einladung sie.

## Was Hostashi verschickt {#what-hostashi-sends}

**Konto-E-Mails** gehen an deine eigene bestätigte Adresse und lassen sich nicht abschalten:

- eine Einladung oder ein Reset-Link von einem Admin,
- ein zweiter Faktor hinzugefügt oder entfernt, ein Passkey hinzugefügt oder entfernt, ein neues API-Token,
- deine E-Mail-Adresse geändert.

**Benachrichtigungen** betreffen den Server und die Sites. Schalte sie unter **Dein Konto → Benachrichtigungen** ein oder aus. Standardmäßig sind sie für Admins an und für alle anderen aus; Git-Deploys sind für alle aus, bis sie eingeschaltet werden. Du bekommst nur Benachrichtigungen über das, was deine Rolle sehen darf: Backups, Server-Prüfungen und E-Mail-Versand gehen nur an Admins; Manager bekommen die aller Sites, Benutzer die ihrer eigenen Sites.

| Benachrichtigung | Wann |
|---|---|
| Backups | Ein Backup ist fehlgeschlagen oder hat nicht alles gesichert. Einmal pro Lauf. |
| Zertifikate | Eine Erneuerung ist fehlgeschlagen (höchstens einmal am Tag), oder ein Zertifikat läuft in 14 oder in 3 Tagen ab. |
| Server-Prüfungen | Einmal am Tag, wenn die Prüfungen auf der Seite „Zustand“ Fehler finden. Außerdem einmal pro neuer Hostashi-Version, wenn der Server sie nicht selbst installiert (`--auto-update`). |
| Dienste | Ein Dienst ist ausgefallen (systemd hat die Neustarts aufgegeben) oder ist innerhalb von 15 Minuten 3-mal abgestürzt, oder das Panel erreicht den Hostashi-Agent etwa 3 Minuten lang nicht. Noch eine E-Mail, wenn er wieder läuft. Serverdienste gehen an Admins; PHP und der Objekt-Cache einer Site auch an Manager und Benutzer dieser Site. |
| Virenscan | Ein Virenscan einer Site hat Dateien gemeldet, die er vorher nicht gemeldet hatte. Einmal pro Lauf, mit bis zu 10 Pfaden und Signaturen; als Fehlalarm markierte Dateien werden nicht wieder gemeldet. |
| E-Mail-Versand | Eine Site hat den [E-Mail-Versand](Sending-email.md) eingeschaltet oder ein Versandlimit erreicht (höchstens einmal in 6 Stunden pro Site). |
| Git-Deploys | Ein [Git-Deploy](Git-deploy.md) einer Site ist fehlgeschlagen: sein Build, sein Wechsel auf das neue Release oder sein Start. Einmal pro Lauf, mit dem Commit, wer ihn gestartet hat, und dem Fehler; das Log bleibt im Panel. Ein fehlgeschlagenes Zurückrollen schickt keine, weil das Panel es sofort zeigt. |
| PHP-Versionen | Einmal pro Woche und Site, wenn eine Site eine PHP-Version nutzt, die innerhalb von 60 Tagen keine Sicherheitskorrekturen mehr bekommt oder schon keine mehr bekommt. |
| Speicherplatz | Eine Disk des Servers ist zu 90 Prozent oder mehr voll, oder das Speicherlimit einer Site oder die [Warngröße](Database-limits.md) ihrer Datenbanken erreicht die E-Mail-Schwelle der [Speicherwarnungen der Sites](System-settings.md#site-disk-warnings) (standardmäßig 90 Prozent; keine, wenn sie aus sind). Höchstens einmal am Tag. Außerdem ein [Umzug in einen anderen Pool](Moving-a-site.md), der fehlgeschlagen ist oder rückgängig gemacht wurde. |

### Sprache {#language}

E-Mails sind auf Englisch oder Deutsch. Jede hat einen Textteil und eine HTML-Version desselben Texts in den Farben des Panels, mit einem Button für ihren Link und dem ausgeschriebenen Link darunter; mit [eigenem Branding](System-settings.md#branding) stehen dein Name und deine Farbe an der Stelle von Hostashi. Es gibt keine Bilder, externen Ressourcen oder Tracking, und Mailprogramme, die nur Text zeigen, sehen den Textteil. Jeder Empfänger bekommt die Sprache, die unter **Dein Konto → Darstellung → Sprache** eingestellt ist; *Wie der Browser* heißt Englisch, weil eine E-Mail keinen Browser hat, dem sie folgen könnte. Eine Einladung geht an ein Konto, das noch keine Einstellung hat, sie ist also in der Sprache des Admins, der sie verschickt hat. Zeiten sind in der Zeitzone des Servers (Server → System). Die Texte der Server-Prüfungen sind ebenfalls übersetzt, in den E-Mails zu Speicherplatz, Datenbankgröße, PHP-Version und Hostashi-Update genauso wie in der täglichen Liste fehlgeschlagener Prüfungen. Fehlermeldungen von Programmen wie restic, nginx oder dem ACME-Client bleiben auf Englisch.

Pro Stunde gehen höchstens 10 E-Mails pro Empfänger und 100 pro Server hinaus. Darüber warten Benachrichtigungen auf die nächste Stunde; Konto-E-Mails werden immer verschickt.

Hostashi verschickt diese E-Mails selbst und kann deshalb keinen Ausfall des Panels, des ganzen Servers oder seines Netzes melden. Nutze dafür eine Prüfung von außen, zum Beispiel einen Uptime-Monitor, der deine Sites aufruft.

## Wenn keine E-Mail ankommt {#when-email-does-not-arrive}

- Die Seite „Zustand“ und die Übersicht zeigen **E-Mail** mit einer Warnung, wenn in den letzten 24 Stunden Nachrichten fehlgeschlagen sind, mit der letzten Antwort des Relays.
- Hostashi versucht es nach 1, 5, 15 und 30 Minuten erneut und dann alle ein bis zwei Stunden, bis zu 24 Stunden lang. Eine dauerhafte Ablehnung (eine `5xx`-Antwort, zum Beispiel ein unbekannter Empfänger) wird nicht wiederholt.
- Schick auf der Seite **E-Mail** eine Test-E-Mail, um die Antwort des Relays sofort zu sehen.
- Einladungs- und Reset-Links stehen immer auch auf der Seite **Benutzer**, du kannst sie also von Hand kopieren.

E-Mail ist kein sicherer Kanal: Wer Zugriff auf ein Postfach hat, kann einen Einladungslink darin öffnen. Links funktionieren einmal und nur 24 Stunden lang, und Admins, Manager und Agenturen brauchen trotzdem einen zweiten Faktor.
