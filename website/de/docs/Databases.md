---
tags:
  - Datenbanken
source_hash: 8e886fdc247b
---

# Datenbanken

**Für:** alle, die eine Site öffnen dürfen, auch Benutzer.
{ .hs-for }

Jede Datenbank gehört zu einer Site. Standardmäßig liegen Datenbanken im eigenen MariaDB des Servers; Admins können externe Server hinzufügen (siehe unten).

## Datenbank anlegen {#create-a-database}

1. Öffne **Hosting → Datenbanken → Neue Datenbank**.
2. Wähle die **Site**, den **Namen der Datenbank** und den **Benutzernamen** (Kleinbuchstaben, Ziffern und `_`, beginnend mit einem Buchstaben).
3. Gibt es mehrere Datenbankserver, wähle einen. Eine Datenbank bleibt auf dem Server, auf dem sie angelegt wurde.
4. Nach dem Anlegen zeigt das Panel das **Passwort einmal**. Kopier es in die Konfiguration der Site, zum Beispiel `wp-config.php`.

Hostashi speichert keine Datenbank-Passwörter und kann sie nicht noch einmal zeigen. Geht eines verloren, setz auf der Seite der Datenbank ein neues: Das alte Passwort gilt sofort nicht mehr, passe also gleich danach die Konfiguration der Site an.

Nimm in der Konfiguration der Site `localhost` als Datenbank-Host für das eigene MariaDB des Servers. Für einen externen Server nimm den Hostnamen aus der Serverliste.

![Die Seite „Datenbanken“](images/databases.png)

## Import und Export {#import-and-export}

- **Import:** Wähle auf der Seite der Datenbank unter **Import oder Export** die Option **Eine Datei importieren**. MariaDB und MySQL nehmen `.sql` oder `.sql.gz`, PostgreSQL zusätzlich `.dump` (Custom-Format von `pg_dump`).
  - **Meinem Computer:** Wähle die Datei. Das Panel lädt sie nach `hostashi-imports/` im Home-Verzeichnis der Site hoch, importiert sie und entfernt sie wieder. Solange sie dort liegt, zählt sie zum Speicherplatz der Site.
  - **Dem Home-Verzeichnis der Site …:** Gib den Pfad einer Datei ein, die schon im Home-Verzeichnis der Site liegt, zum Beispiel per [SFTP](SSH-and-SFTP.md) oder mit dem [Dateimanager](File-manager.md) hochgeladen.
- **Export:** Gib die Datei an, die geschrieben werden soll, relativ zum Home-Verzeichnis. Eine vorhandene Datei wird nie ersetzt.

## Daten ansehen und bearbeiten {#browse-and-edit-the-data}

Ist das Web-Datenbankwerkzeug installiert, öffnet **In Adminer öffnen** die Datenbank in einem neuen Browser-Tab. Adminer übernimmt die Aufgabe von phpMyAdmin, das Hostashi nicht mitbringt. Hostashi legt dafür einen temporären Datenbankbenutzer an; dieser Benutzer und seine Verbindungen enden nach der gewählten Sitzungsdauer. Kein Passwort erreicht deinen Browser.

Die obere Leiste in Adminer zeigt, wann die Sitzung endet. **+30 min** öffnet das Panel in einem neuen Tab, wo ein Klick die Sitzung verlängert; der Adminer-Tab zeigt die neue Zeit, wenn du zu ihm zurückkehrst. **Logout** in Adminer öffnet das Panel, wo ein Klick die Sitzung beendet: Der temporäre Benutzer wird entfernt und seine Verbindungen werden geschlossen. Die Seite der Datenbank im Panel listet die offenen Sitzungen mit denselben beiden Aktionen.

Um lange Tabellennamen zu lesen, ziehst du in Adminer den rechten Rand der Seitenleiste breiter. Dein Browser merkt sich die Breite; ein Doppelklick auf den Rand setzt sie zurück. Das Auge neben einer Tabelle zeigt ihre Daten, der Name ihre Struktur.

Adminer öffnet sich im Farbschema, das du im Panel verwendest. Der Sonne- oder Mond-Button in der oberen Leiste wechselt für diese Sitzung zwischen hell, dunkel und dem Schema des Systems; das Panel behält seine eigene Einstellung. Hat das Panel ein eigenes [Branding](System-settings.md#branding), zeigt auch Adminer dessen Farbe und Logo.

## Datenbank löschen {#delete-a-database}

Auf der Seite der Datenbank entfernt **Datenbank löschen** sie samt ihren Benutzern. Das lässt sich nicht rückgängig machen. Die Datenbanken einer Site werden auch gelöscht, wenn die Site gelöscht wird.

Mehrere Datenbanken lassen sich in der Liste auf einmal löschen: siehe [Massenaktionen](Bulk-actions.md).

## Externe Datenbankserver {#external-database-servers}

**Für:** Admins. Füg unter **Hosting → Datenbanken → Datenbankserver** einen MariaDB-, MySQL- (8.0 oder neuer) oder PostgreSQL-Server hinzu, auf dem das Panel Datenbanken anlegt:
{ .hs-for }

- Gib ihm einen Namen für das Panel, den Hostnamen oder die Adresse, den Port und ein Administratorkonto. Für MariaDB und MySQL braucht es `CREATE`, `DROP`, `CREATE USER` und `GRANT OPTION`; für PostgreSQL eine Rolle mit `CREATEDB` und `CREATEROLE`, keinen Superuser.
- Das Panel speichert dieses Administratorpasswort verschlüsselt. Es ist das einzige Datenbank-Passwort, das Hostashi aufbewahrt.
- Nutze TLS mit dem CA-Zertifikat des Servers. Unverschlüsselte Verbindungen gehen, aber nur in einem privaten Netz, dem du vertraust.
- Erlaube bei PostgreSQL in der `pg_hba.conf` nur die Adresse dieses Servers.

Neue Datenbanken kommen auf den Server, der als Standard markiert ist. Wird ein Server aus dem Panel entfernt, ändert sich auf dem Server selbst nichts.

Siehe auch [Datenbank-Limits](Database-limits.md).
