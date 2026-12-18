---
tags:
  - Domains
source_hash: b4844f7e6055
---

# Geparkte Domains

Eine geparkte Domain ist eine Domain ohne Site. Der Webserver beantwortet jede Anfrage dafür mit einer Parkseite und Status 200, über HTTPS, sobald ihr Zertifikat da ist. Nimm sie für eine Domain, die dir gehört, die du aber noch nicht nutzt, oder für eine alte Domain, die weiter antworten soll.

Eine Domain ist entweder geparkt oder gehört zu einer Site, nie beides.

## Geparkte Domains einer Agentur {#parked-domains-of-an-agency}

Eine Agentur sieht nur ihre eigenen geparkten Domains: die, die sie selbst geparkt hat, direkt oder durch das Löschen einer ihrer Sites. Nur diese ändert und entfernt sie und macht daraus Sites. Die anderen geparkten Domains des Servers tauchen für sie nicht auf, und sie kann sie ihren Sites nicht hinzufügen; das ergibt „Domain vergeben“. Admins und Manager sehen jede geparkte Domain, und eine Domain, die eine Agentur geparkt hat, bleibt bei der Agentur, wenn sie sie ändern. Wird das Konto der Agentur entfernt, bleiben ihre geparkten Domains geparkt und gehören dem Server.

Eine Site aus einer geparkten Domain zählt wie jede neue Site gegen die Höchstzahl an Sites der Agentur. Hat sie die Höchstzahl erreicht, sieht die Agentur bei ihren geparkten Domains kein **Site anlegen**, und die Seite der Domain sagt, dass ein Admin die Höchstzahl erhöhen muss (unter **Verwaltung → Benutzer**).

Ein Admin übergibt eine bestehende geparkte Domain an eine Agentur oder zurück an den Server: Öffne die Domain und wähle die Agentur unter **Agentur** → **Besitzer**, oder wähle mehrere auf einmal auf der Seite der Agentur unter **Verwaltung → Benutzer** (auch beim Einladen). Besucher merken nichts; Seite und Zertifikat bleiben. Die Spalte **Agentur** in der Liste zeigt Admins, wem jede Domain gehört.

![Eine geparkte Domain an eine Agentur übergeben](images/parked-owner-edit.png)

Eine Agentur wählt aus den Parkseiten des Servers, kann aber keine eigenen hinzufügen; die verwaltet der Admin unter **Wartungsseiten**.

![Die geparkten Domains einer Agentur](images/parked-agency.png)

## Domain parken {#park-a-domain}

**Für:** Admins, Manager und Agenturen.
{ .hs-for }

1. Öffne **Geparkte Domains** und wähle **Domain parken**.
2. Gib die Domain ein, wähle eine Parkseite und ob sie HTTPS bekommt.

Die eingebaute Parkseite wird verwendet, wenn du keine eigene unter **Wartungsseiten** wählst.

Um Seite oder Inhaber mehrerer Domains zu ändern, ihre Zertifikate zu erneuern oder sie auf einmal nicht mehr zu parken, siehe [Massenaktionen](Bulk-actions.md).

## Aus einer geparkten Domain eine Site machen {#make-a-site-of-a-parked-domain}

**Für:** Admins, Manager und Agenturen.
{ .hs-for }

1. Öffne **Geparkte Domains**. Wähle in der Zeile der Domain den Globus-Button **Site anlegen**, oder öffne die Domain und nimm dort **Site anlegen**.
2. Das Formular **Neue Site** öffnet sich mit der eingetragenen Domain und HTTPS so eingestellt wie bei der geparkten Domain. Füge weitere Domains hinzu, etwa den `www.`-Namen, wenn du willst.
3. Wähle **Site anlegen**.

Die Parkseite endet, wenn die Site live ist. Die Site bekommt ihr eigenes Zertifikat; bis es da ist, wird die Domain nur über HTTP ausgeliefert. Lässt sich die Site nicht anlegen, bleibt die Domain geparkt wie zuvor, mit ihrer Seite und ihrem Zertifikat.

## Site löschen und ihre Domains parken {#delete-a-site-and-park-its-domains}

**Für:** Admins, Manager und Agenturen.
{ .hs-for }

Das löscht die Site mit ihren Dateien, Datenbanken, Cron-Jobs und SSH-Anmeldungen, wie **Löschen**, und parkt im selben Schritt die Domains, die du auswählst, damit sie weiter antworten.

1. Öffne die Site. Wähle im Tab **Übersicht** in der **Gefahrenzone** unter **Site löschen** **Löschen und Domains parken**.
2. Alle Domains der Site sind angehakt. Nimm den Haken bei denen weg, die du nicht parken willst; sie sind danach frei. Mindestens eine muss angehakt bleiben.
3. Wähle eine Parkseite und ob die geparkten Domains HTTPS bekommen.
4. Tipp den Namen der Site ein und wähle **_Site_ löschen und parken**.

Backups der Site bleiben, bis sie ablaufen. Mit HTTPS behält eine geparkte Domain das Zertifikat der Site, wenn es die Domain abdeckt, und bleibt so ohne Unterbrechung auf HTTPS; vor dem Ablauf wird es durch ein Zertifikat nur für diese Domain erneuert. Ein eigenes Zertifikat bleibt ein eigenes Zertifikat. Eine Domain, die das Zertifikat der Site nicht abdeckt, bekommt ein neues Zertifikat; bis es da ist, wird sie nur über HTTP ausgeliefert.

Bricht das Löschen auf halbem Weg ab, zum Beispiel weil der Server die Dateien der Site nicht entfernen konnte, sind die Domains schon geparkt, und die Site wird als „wird gelöscht“ angezeigt. Nimm erneut **Löschen** auf der Site, um es abzuschließen.

## API {#api}

- `GET /api/v1/parked-domains`, `GET`/`PUT`/`DELETE /api/v1/parked-domains/{domain}`. Für eine Agentur enthält die Liste nur ihre eigenen Domains (`"mine": true`), und jede andere Domain antwortet mit `404`. Ein Token, das auf einige Sites beschränkt ist, erreicht keine geparkten Domains.
- An eine Agentur übergeben (Admins, nur Browser-Sitzung): `PUT /api/v1/parked-domains/{domain}/owner` mit `{"owner": <account id>}`, `0` für den Server.
- Alle geparkten Domains einer Agentur auf einmal (Admins, nur Browser-Sitzung): `GET`/`PUT /api/v1/users/{id}/parked-domains` mit `{"parkedDomains": ["example.com"]}`; die weggelassenen gehen an den Server zurück. `POST /api/v1/users` nimmt beim Anlegen einer Agentur auch `parkedDomains`.
- Site anlegen: `POST /api/v1/sites` mit der geparkten Domain in `domains`.
- Löschen und parken: `POST /api/v1/sites/{name}/park` mit `{"domains": ["example.com"], "page": "", "tls": true, "confirm": "<name>"}`. Ein Token braucht die Scopes `sites:delete` und `sites.maintenance:write`.
