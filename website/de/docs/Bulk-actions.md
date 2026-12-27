---
tags:
  - Sites
source_hash: a65c9ea4532d
---

# Massenaktionen

**Für:** alle. Jede Rolle sieht die Aktionen, die sie auch für einen einzelnen Eintrag ausführen darf, und nur für die Einträge, die sie erreicht.
{ .hs-for }

Viele Listen im Panel können eine Aktion für mehrere Einträge auf einmal ausführen: zehn Sites sichern, alte Datenbanken löschen, ein paar Adressen entsperren. Eine Massenaktion macht genau das, was die einzelne Aktion macht, Eintrag für Eintrag. Für jeden Eintrag gelten also dieselben Regeln und Prüfungen.

## Einträge auswählen {#select-items}

1. Klick auf **Auswählen** rechts in der Filterzeile oder, wenn die Liste keine Filter hat, oben rechts in der Karte.
2. Hak die Einträge an. Das Kästchen im Tabellenkopf wählt alle gezeigten Einträge; filtere die Liste also zuerst, um zum Beispiel alle Sites eines Kunden zu wählen. Einträge, die ein Filter ausblendet, werden nie ausgewählt.
3. Die Leiste über der Liste zeigt, wie viele Einträge ausgewählt sind, und die Aktionen. **Auswahl aufheben** leert sie; **Fertig** beendet das Auswählen.

Passt eine Aktion nicht zu allen ausgewählten Einträgen, steht das im Knopf: **Seiten-Cache leeren (3/5)** läuft für drei von fünf Sites und überspringt die anderen zwei mit Grund, zum Beispiel *die Site hat kein PHP*.

![Die Site-Liste mit vier ausgewählten Sites und den Massenaktionen darüber](images/sites-bulk-bar.png)

## Bestätigen und ausführen {#confirm-and-run}

Aktionen, die löschen, widerrufen, in Quarantäne verschieben oder eine Site vom Netz nehmen, lassen dich zuerst Anzahl und Nomen eintippen, zum Beispiel **`3 Datenbanken`**. Das Panel listet jeden Eintrag, den es anfasst, und markiert die übersprungenen. Die anderen Aktionen starten sofort.

![Drei Datenbanken löschen nach Eintippen der Anzahl](images/databases-bulk-delete.png)

Während die Aktion läuft, zeigt das Panel jeden Eintrag als *wartet*, *läuft*, *erledigt*, *übersprungen* oder *fehlgeschlagen*:

- Bis zu vier Einträge laufen gleichzeitig. Backups laufen nacheinander, weil der Server immer nur eine Site gleichzeitig sichert.
- Lass den Tab offen, bis der Lauf endet. **Anhalten** lässt laufende Einträge fertig werden und startet die restlichen nicht mehr.
- **N fehlgeschlagene erneut versuchen** führt nur die fehlgeschlagenen Einträge noch einmal aus. Nach **Schließen** bleiben die fehlgeschlagenen ausgewählt; ist nichts fehlgeschlagen, endet das Auswählen.

![Das Ergebnis einer Massenaktion mit einer übersprungenen Site](images/sites-bulk-result.png)

Jeder Eintrag bekommt seinen eigenen Eintrag im [Audit-Log](Audit-log.md), als Teil des Laufs markiert. In den Listen der Sites, Datenbanken, Benutzer, geparkten Domains und gesperrten Adressen bekommen Admins (und Manager, wo sie das Log lesen) **Im Audit-Log zeigen**; das öffnet genau die Einträge dieses Laufs.

## Listen und Aktionen {#lists-and-actions}

| Liste | Aktionen |
|-------|----------|
| [Sites](Sites.md) | jetzt sichern, Seiten-Cache leeren, PHP-Version ändern, Objekt-Cache leeren, [TYPO3](TYPO3.md)-Caches leeren, Wartung an oder aus, Virenscan starten, Zertifikat erneuern, Limit-Vorlage anwenden, aktivieren, deaktivieren |
| [Datenbanken](Databases.md) | löschen |
| [Benutzer](Users-and-roles.md) | erneut einladen, deaktivieren, aktivieren, löschen |
| [API-Tokens](API-tokens.md) | widerrufen |
| [Geparkte Domains](Parked-domains.md) | Seite ändern, Inhaber ändern (Admins), Zertifikat erneuern, Parken beenden |
| [Firewall › Gesperrte Adressen](Firewall.md) | entsperren |
| Site › [Cron-Jobs](Cron-jobs.md) | pausieren, fortsetzen, löschen |
| Site › Funde des [Virenscans](Virus-scan.md) | Original wiederherstellen, Quarantäne, Fehlalarm |
| Site › [SSH-Keys](SSH-and-SFTP.md) | löschen |
| Site › Benutzer des [Zugriffsschutzes](Access-protection.md) | entfernen |

Manche Aktionen haben eigene Regeln:

- **Dein eigenes Konto** wird in der Benutzerliste immer übersprungen.
- **Erneut einladen** schickt neue Links nur per E-Mail, an die Adresse der jeweiligen Einladung. Eine Einladung ohne Adresse wird übersprungen; öffne das Konto, um ihren Link zu kopieren.
- **Sites deaktivieren** verlangt das Eintippen der Anzahl, weil deaktivierte Sites ihre Wartungsseite zeigen.
- Einen **Cron-Job, den das Panel für WordPress oder TYPO3 anlegt**, kannst du pausieren, aber nicht löschen.
- Solange der **Passwortschutz** an ist, bleibt ein Benutzer des Zugriffsschutzes stehen.
- **Gesperrte Adressen** werden pro Seite der Liste ausgewählt.

Sites löschen und Backups zurückspielen bleiben Einzelaktionen: Sie entfernen oder ersetzen viel auf einmal, und ein Versehen in der Auswahl wäre zu teuer.
