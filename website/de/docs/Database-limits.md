---
tags:
  - Datenbanken
  - Monitoring
source_hash: 25ab4fe73523
---

# Datenbank-Limits

**Für:** Admins, die die Vorlagen bearbeiten, und Manager, die die Limits einer Site ändern. Alle, die eine Site öffnen dürfen, sehen ihre Werte.
{ .hs-for }

Jede Site hat neben Speicherplatz und Arbeitsspeicher zwei Werte für ihre lokalen Datenbanken: eine Größe, ab der Hostashi warnt, und wie viele Verbindungen jeder ihrer Datenbankbenutzer gleichzeitig öffnen darf. Sie kommen aus der Limit-Vorlage der Site und lassen sich pro Site ändern.

## Die Werte {#the-values}

| Feld | Was es macht | small | medium | large |
|------|--------------|-------|--------|-------|
| Datenbankgröße | Warnschwelle für alle lokalen Datenbanken der Site zusammen, in GiB | 2 GiB | 5 GiB | 10 GiB |
| Datenbankverbindungen | Gleichzeitige Verbindungen pro Datenbankbenutzer (`MAX_USER_CONNECTIONS`) | 20 | 40 | 80 |

Die Werte der Vorlagen sind Schätzungen für typische WordPress-Sites. *Unbegrenzt* schaltet einen Wert aus.

## Ändern {#change-them}

- **Eine Site:** Öffne die Site, geh zum Tab **Betrieb › Limits** und wähle eine andere Vorlage, oder *Eigene Werte* und trag die Werte unter **Datenbank** ein.
- **Eine Vorlage:** Öffne **Limit-Vorlagen** im Menü und bearbeite die Vorlage. Jede Site, die der Vorlage folgt, bekommt die neuen Werte.

## Datenbankgröße {#database-size}

Die Größe sind die Daten und Indizes der Tabellen der Site, so wie MariaDB sie meldet. Bei InnoDB-Tabellen ist das eine Schätzung und kann um einige Prozent von den Dateien auf der Disk abweichen. Hostashi misst sie höchstens alle fünf Minuten. Der Tab **Datenbanken** zeigt die Größe jeder Datenbank, der Tab **Betrieb › Limits** die Summe im Vergleich zur Schwelle.

Die Größe ist **nur eine Warnung**. Nichts hindert eine Datenbank daran, darüber hinaus zu wachsen, weil ein harter Stopp die Site sofort kaputt machen würde: keine Logins, keine Bestellungen. Hostashi warnt an drei Stellen:

- im Tab **Betrieb › Limits** der Site, ab 80 Prozent,
- auf der Seite **Zustand**, Prüfung *Datenbankgröße*: eine Warnung ab 80 Prozent und ein Fehler ab 95 Prozent,
- per E-Mail ab 90 Prozent, in der Kategorie *Speicherplatz* der [E-Mail-Benachrichtigungen](Email-notifications.md), höchstens einmal am Tag.

Das sind die Standardwerte. Admins ändern sie unter [System › Panel](System-settings.md#site-disk-warnings) oder schalten die Warnungen dort aus; sie gelten für Speicherplatz und Datenbanken gleichermaßen.

Kommt die Warnung, such nach Daten, die die Site nicht mehr braucht (alte Logs, Sitzungen, Beitragsrevisionen, zwischengespeicherte Daten in Tabellen), oder erhöhe die Schwelle, wenn die Disk des Servers Platz hat. Datenbanken liegen in `/var/lib/mysql` und zählen nicht zum Speicherplatz der Site.

## Datenbankverbindungen {#database-connections}

Ein Login über dem Limit scheitert mit dem MariaDB-Fehler 1226 (*User has exceeded the 'max_user_connections' resource*). Das Limit verhindert, dass ein außer Kontrolle geratenes Skript einer Site alle Verbindungen des Servers belegt. Es zählt pro Datenbankbenutzer, eine Site mit zwei Benutzern kann also doppelt so viele Verbindungen öffnen.

Braucht eine Site zu Recht mehr, erhöhe den Wert in ihrem Tab **Betrieb › Limits**. Hostashi setzt den neuen Wert sofort für jeden Datenbankbenutzer der Site; schon offene Verbindungen bleiben offen.

Die temporären Benutzer des Web-Datenbankwerkzeugs (Adminer) und von Import- und Exportaufträgen behalten ihre eigenen festen Limits.

## Externe Datenbankserver {#external-database-servers}

Datenbanken auf [externen Datenbankservern](https://github.com/maki-it/hostashi/blob/main/docs/adr/0041-external-database-servers.md) werden nicht gemessen und bekommen kein Verbindungslimit: Hostashi verwaltet nicht den Speicher oder die Verbindungen eines Servers, den es nicht selbst betreibt.
