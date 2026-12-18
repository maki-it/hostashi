---
tags:
  - Benutzer
  - Sicherheit
  - Panel-Admin
source_hash: 485179ee3505
---

# Benutzer und Rollen

**Für:** Panel-Admins.
{ .hs-for }

## Rollen {#roles}

| Rolle | Sieht | Darf |
|-------|-------|------|
| `admin` | alles | alles, auch Benutzer, Servereinstellungen und andere Admins |
| `manager` | alle Sites | alles rund um Sites, auch anlegen und löschen; keine Servereinstellungen und keine Benutzer |
| `agency` | nur die ihr zugewiesenen Sites | die Arbeit eines Managers an diesen Sites und neue Sites bis zu einer Höchstzahl anlegen, siehe unten |
| `user` | nur die ihm zugewiesenen Sites | die tägliche Arbeit an diesen Sites, siehe unten |

Servereinstellungen sind nur für Admins: Benutzer, Firewall, Backups, PHP- und Node.js-Versionen, E-Mail, Systemeinstellungen, der CloudPanel-Import und die Zustandsprüfungen.

![Die Seite „Benutzer“](images/users.png)

### Was ein Benutzer auf seinen Sites darf {#what-a-user-may-do-on-their-sites}

| Erlaubt | Nicht erlaubt |
|---------|---------------|
| Dateien, SSH- und SFTP-Schlüssel, Cronjobs | Domains und Zertifikate |
| PHP-Version und -Einstellungen | Limits ändern (sehen darf er sie) |
| Wartungsmodus, HSTS | PHP Programme starten lassen |
| Datenbanken der Site, auch Import und Export | eigene nginx-Direktiven |
| ein Backup der Site zurückspielen | die Site deaktivieren oder löschen |

Ein Manager darf auch die Spalte „Nicht erlaubt“, außer eigenen nginx-Direktiven, die bleiben bei Admins.

Benutzer und Agenturen finden die Backups ihrer Sites unter **Hosting → Backups**: die Snapshots, das Zurückspielen als Kopie oder über die Live-Site, **Jetzt sichern** für eine Site (höchstens alle 30 Minuten, auch unter **Aktionen → Backup erstellen** auf der Seite der Site) und ob die Site gesichert wird. Der Backupstand erscheint auch in der Site-Liste und auf der Seite der Site. Backupziel und Zeitplan bleiben bei Admins. Siehe [Eine Site jetzt sichern](Backups.md#back-up-one-site-now).

### Was eine Agentur darf {#what-an-agency-may-do}

Die Rolle `agency` ist für jemanden, der Sites für eigene Kunden baut und betreut, etwa eine Webdesignerin, die sie auf deinem Server hostet. Auf den ihr zugewiesenen Sites darf eine Agentur, was ein Benutzer darf, und außerdem:

- Domains hinzufügen und entfernen, `www` einrichten und Zertifikate anfordern (HTTP-01),
- den Web-Typ ändern, Git-Deploys einrichten, den Virenscanner verwalten und Cache-Größen setzen,
- die Site deaktivieren, klonen oder löschen und ihr SFTP/SSH-Konto entfernen,
- Backups der Site aus- und wieder einschalten,
- die Agentur-Notiz der Site lesen und schreiben, aber nicht die interne Notiz ([Notizen](Sites.md#notes)).

Sie darf keine Limits ändern, PHP keine Programme starten lassen, nicht den PHP-Modus wählen, nicht auf private Adressen weiterleiten, kein DNS-01 nutzen, keine eigenen nginx-Direktiven hinzufügen und keine Site in einen anderen Storage-Pool verschieben. Sie sieht keine Servereinstellungen und keine Benutzer. Sie parkt die Domains ihrer Sites und sieht nur ihre eigenen geparkten Domains ([Geparkte Domains](Parked-domains.md)).

Eine Agentur darf auch selbst Sites anlegen, bis zur **Höchstzahl an Sites**, die du auf der Seite des Kontos unter **Eigene Sites** einstellst (0 bis 1000; 0, der Standard, heißt keine). Eine neue Site kommt in den Standard-Storage-Pool mit den Standard-Limits und wird sofort der Agentur zugewiesen. Jede der Agentur zugewiesene Site zählt, auch die, die du ihr gegeben hast. Hat sie die Höchstzahl erreicht, werden **Neue Site** und Klonen abgelehnt, bis du die Zahl erhöhst oder ihr eine Site wegnimmst.

Eine Site, die einem Benutzer nicht zugewiesen ist, ist für ihn unsichtbar: Sie wird nicht gelistet, und ihre Adresse antwortet, als gäbe es sie nicht.

### Was die Übersicht zeigt {#what-the-overview-shows}

Manager, Agenturen und Benutzer sehen auf der ersten Seite eine Übersicht ihrer eigenen Sites und nichts vom Server:

![Die Übersicht einer Agentur](images/overview-agency.png)

- **Braucht Aufmerksamkeit** listet die Probleme ihrer Sites: ein fehlgeschlagenes Zertifikat, ein eigenes Zertifikat, das bald abläuft, vom Virenscan gemeldete Dateien, fehlschlagende Cronjobs, ein fehlgeschlagenes Backup und eine Disk, die 90 % oder mehr ihres Limits belegt.
- **Backups** zählt, wie die Sites beim letzten Backup-Lauf abgeschnitten haben: OK, fehlgeschlagen und ausgeschlossen. Der Grund für ein fehlgeschlagenes Backup steht nur auf der Backup-Seite des Admins, weil er das Backupziel nennen kann.
- **Traffic** summiert die Anfragen und die gesendeten Daten der letzten 24 Stunden und den Speicherplatz, den die Sites belegen.
- **Deine Sites** listet bis zu acht Sites, Probleme zuerst und dann die meistbesuchten: Status, Speicherplatz und sein Limit, Anfragen, letztes Backup und, bei Sites mit Git-Deploy, das letzte Deploy.

Admins sehen stattdessen den Server: Zustand, Backups, Storage-Pools, Serverlast und alle Sites nach ihrer Auslastung.

## Jemanden einladen {#invite-someone}

1. Öffne **Verwaltung → Benutzer** und wähle **Jemanden einladen**.
2. Gib einen Benutzernamen ein (3 bis 32 Zeichen: Kleinbuchstaben, Ziffern, Punkt, Bindestrich und Unterstrich) und die Rolle.
3. Optional eine E-Mail-Adresse: Der Link wird dorthin geschickt, wenn [E-Mail eingerichtet ist](Email-notifications.md), und die Adresse wird die des Kontos, sobald der Link benutzt wird.
4. Kopier den **Einladungslink** und schick ihn weiter. Er funktioniert einmal, innerhalb von 24 Stunden. Die neue Person setzt ihr eigenes Passwort und, bei Admins, Managern und Agenturen, einen zweiten Faktor.

Für die Rollen `user` und `agency` wählst du im selben Formular unter **Sites** die Sites, die das Konto bekommt. Du kannst sie später auf der Seite des Kontos ändern.

Bei einer Agentur enthält dieselbe Liste auch die geparkten Domains ohne Agentur, markiert mit **Geparkt**, sowohl beim Einladen als auch später auf der Seite des Kontos. Die gewählten gehören ab dann der Agentur; eine, die du von der Liste nimmst, geht an den Server zurück. Was eine Agentur mit ihren geparkten Domains macht, steht unter [Geparkte Domains](Parked-domains.md).

![Die geparkten Domains einer neuen Agentur wählen](images/user-invite-agency.png)

### Wenn der Link nicht benutzt wurde {#when-the-link-was-not-used}

Die Liste **Benutzer** zeigt die E-Mail-Adresse jedes Kontos, markiert, solange sie nicht bestätigt ist, und wann es sich zuletzt angemeldet hat. Ein Konto mit noch offener Einladung ist **Eingeladen**; sein Link ist vielleicht abgelaufen.

Wähle daneben **Erneut einladen** oder öffne das Konto. Mit E-Mail-Adresse schickt **Neue Einladung senden** einen neuen Link dorthin; lässt du die Adresse leer, zeigt **Neuen Einladungslink erzeugen** den Link nur an. Der alte Link funktioniert dann nicht mehr. Ein Konto, das sein Passwort schon gesetzt hat, lässt sich nicht erneut einladen: Nimm stattdessen **Passwort und zweiten Faktor zurücksetzen**, siehe [unten](#when-someone-is-locked-out).

## Zweiter Faktor {#second-factor}

Admins, Manager und Agenturen brauchen immer einen zweiten Faktor (Authenticator-App oder Passkey). Für Benutzer ist er optional; du kannst ihn pro Konto unter **Anmeldung** verlangen.

Um ihn von **jedem** Konto zu verlangen, schalte im Kasten **Zweiter Faktor** unten auf der Seite **Benutzer** die Option **Zweiten Faktor für jedes Konto verlangen** ein. Das Panel listet zuerst die Konten, die noch keinen haben. Diese Konten können sich weiter anmelden, aber nur, um einen einzurichten, und ihre API-Tokens funktionieren erst wieder, wenn sie das getan haben. Schaltest du die Option aus, ist er für Benutzer wieder optional; ab dann gilt wieder die Einstellung pro Konto.

## Eigenes Passwort, Authenticator-App und Passkeys {#your-own-password-authenticator-app-and-passkeys}

Unter **Dein Konto → Anmeldung und Sicherheit** verwaltet jedes Konto seine eigene Anmeldung:

- **Passwort:** Gib das aktuelle und zweimal das neue ein. Deine anderen Sitzungen werden abgemeldet; der Browser, in dem du bist, bleibt angemeldet.
- **Authenticator-App (TOTP):** einrichten oder mit deinem Passwort und einem aktuellen Code oder Wiederherstellungscode ausschalten. Admins, Manager und Agenturen müssen einen zweiten Faktor behalten, sie können sie also nur ausschalten, solange sie einen Passkey haben.
- **Auf neues Gerät umziehen:** Für ein neues Handy oder eine andere App wähle **Auf neues Gerät umziehen**. Gib dein Passwort und einen aktuellen Code der alten App ein, oder einen Wiederherstellungscode, wenn das alte Handy weg ist. Scanne den neuen QR-Code und gib den ersten Code der neuen App ein. Bis dahin funktioniert die alte App weiter. Danach funktionieren die alte App und die alten Wiederherstellungscodes nicht mehr, und du bekommst neue Wiederherstellungscodes.
- **Passkeys:** einen mit Namen hinzufügen (zum Beispiel dem Gerät) oder einen entfernen. Ein Passkey zählt als zweiter Faktor.

Ist eine E-Mail-Adresse gesetzt, schickt Hostashi bei jeder dieser Änderungen einen Hinweis.

## Wenn jemand ausgesperrt ist {#when-someone-is-locked-out}

Auf der Seite des Kontos entfernt **Passwort und zweiten Faktor zurücksetzen** beides, beendet die Sitzungen des Kontos und erzeugt einen neuen Einladungslink. Bist du der letzte Admin und selbst ausgesperrt, siehe [Wiederherstellung](Recovery.md).

## Konto deaktivieren oder löschen {#disable-or-delete-an-account}

**Deaktivieren** beendet die Sitzungen des Kontos und stoppt seine API-Tokens, bis du es wieder aktivierst. **Konto löschen** entfernt das Konto und seine API-Tokens endgültig. Der letzte aktive Admin lässt sich weder deaktivieren noch löschen, und niemand kann seine eigene Rolle ändern.

Jede Änderung an Konten steht im [Audit-Log](Audit-log.md).

Mehrere Konten lassen sich in der Liste auf einmal erneut einladen, deaktivieren, aktivieren oder löschen: siehe [Massenaktionen](Bulk-actions.md).
