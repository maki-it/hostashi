---
tags:
  - Dateien
  - Fehlersuche
source_hash: a3a7dfbd63a8
---

# Dateirechte zurücksetzen

Die Dateien einer Site gehören dem eigenen Linux-Benutzer der Site (dem Namen der Site). Wurden Dateien als root hineinkopiert, aus einem Archiv entpackt oder auf zu offene oder zu enge Rechte gesetzt, kann die Site aufhören zu funktionieren: PHP kann seine Uploads nicht schreiben, oder nginx antwortet mit 403 für eine Datei, die es gibt. **Dateirechte zurücksetzen** bringt alles in einem Schritt in Ordnung.

Du findest es im Tab **Dateien › Dateimanager** der Site, unter dem Dateimanager.

![Die Karte Dateirechte zurücksetzen mit dem zur Bestätigung eingetippten Namen der Site](images/site-permissions.png)

## Was es macht {#what-it-does}

| Was | Eigentümer | Rechte |
|-----|------------|--------|
| das Home-Verzeichnis (`/home/<site>`) | der Site-Benutzer, Gruppe `www-data` | `750` |
| jeder Ordner darunter | der Site-Benutzer und seine Gruppe | `755` |
| jede Datei | der Site-Benutzer und seine Gruppe | `644`, oder `755`, wenn sie vorher ausführbar war |
| Ordner und Dateien in `.ssh` und `.gnupg` | der Site-Benutzer und seine Gruppe | `700` und `600` |

setuid, setgid und das Sticky-Bit werden entfernt. Links bekommen den Site-Benutzer als Eigentümer, werden aber nie verfolgt, damit ein Link den Reset nichts außerhalb der Site ändern lassen kann. Der Link eines [Git-Deploys](Git-deploy.md) bleibt, wie er ist.

Manche Einträge bleiben, wie sie sind, und werden nach dem Reset aufgelistet:

- Einträge auf einem anderen Dateisystem, das in der Site eingehängt ist, etwa eine Netzwerkfreigabe
- Gerätedateien
- Dateien mit mehreren Hardlinks, die jemand anderem gehören

Laufende Programme laufen weiter. Ein zweiter Reset liest nur: Er ändert nichts, was schon stimmt.

![Das Ergebnis eines Resets mit einem übersprungenen Eintrag](images/site-permissions-done.png)

## Vor dem Reset {#before-you-reset}

Dateien, die ein Programm privat gemacht hat, werden für den Webserver lesbar. Eine `wp-config.php` mit `600` wird zum Beispiel zu `644`. Andere Sites können sie trotzdem nicht lesen, weil das Home-Verzeichnis für sie verschlossen ist, und nginx liefert nie Dateien aus, deren Name mit einem Punkt beginnt. Braucht eine Anwendung eine private Datei, setz ihre Rechte nach dem Reset im [Dateimanager](File-manager.md) erneut.

Eine sehr große Site (Hunderttausende Dateien) wird unter Umständen nicht innerhalb von 50 Sekunden fertig. Das Panel sagt das dann; führ den Reset erneut aus, und er macht dort weiter, wo er aufgehört hat.

Weiterleitungs- und Reverse-Proxy-Sites haben keine Dateien und keinen Reset.

## Wer es nutzen kann {#who-can-use-it}

Alle, die eine Site ändern dürfen: Admins und Manager für jede Site, Benutzer für die ihnen zugewiesenen Sites. API-Tokens brauchen den Scope `sites:write`. Jeder Reset landet im [Audit-Log](Audit-log.md) mit der Zahl der geprüften, geänderten und übersprungenen Einträge.

Über die Kommandozeile:

```sh
hostashi api sites reset-permissions blog
```
