---
tags:
  - Domains
  - HTTPS
  - Sites
source_hash: c7935d4f5496
---

# Domains und HTTPS

**Für:** Panel-Admins und Manager sowie Agenturen auf ihren Sites. Benutzer können Domains und Zertifikate nicht ändern, weil eine Domain ein Anspruch auf einen Namen ist, den andere Kunden brauchen könnten.
{ .hs-for }

## Domain auf den Server zeigen lassen {#point-the-domain-to-the-server}

Bevor du einer Site eine Domain hinzufügst, leg bei deinem DNS-Anbieter DNS-Einträge an:

| Eintrag | Name | Wert |
|---------|------|------|
| `A` | `example.com` und `www.example.com` | die IPv4-Adresse des Servers |
| `AAAA` | dieselben Namen | die IPv6-Adresse des Servers, falls er eine hat |

Hostashi betreibt kein DNS. Die kostenlosen SSL-Zertifikate kommen von Let's Encrypt (letsencrypt.org), das jeden Namen prüft über HTTP auf Port 80, deshalb müssen die Einträge auf diesen Server auflösen, und Port 80 muss offen sein. Mit einem [DNS-Konto](DNS-accounts.md) können Admins eine Site stattdessen auf eine Prüfung über DNS umstellen.

## Domains einer Site ändern {#change-the-domains-of-a-site}

Bearbeite im Tab **Domains & HTTPS › Domains** der Site die Liste: eine Domain pro Zeile, die erste ist die Hauptdomain. Die Site behält ihren Namen, Linux-Benutzer, Dateien, Datenbanken, Backups und Einstellungen; nur die Namen, auf die sie antwortet, ändern sich.

**Weiterleitungs-Domains** beantworten jede Anfrage mit einer dauerhaften Weiterleitung (301) auf die Hauptdomain, Pfad und Query eingeschlossen. Nimm sie für alte Namen nach einem Umzug oder für weitere Namen, die die Site nicht selbst zeigen sollen. Sie bleiben im Zertifikat der Site, deshalb müssen ihre DNS-Einträge weiter auf diesen Server zeigen; entferne einen Namen aus der Liste, sobald du ihn nicht mehr brauchst.

Eine Domain kann nur zu einer Site oder geparkten Domain gehören und nie der eigene Hostname des Panels sein.

![Der Tab Domains einer Site](images/site-domains.png)

### Wildcard-Domains {#wildcard-domains}

[Reverse-Proxy- und Weiterleitungs-Sites](Site-types.md) können auch für jede Subdomain antworten: Füge `*.example.com` nach der Hauptdomain hinzu. Eine Anfrage für einen beliebigen Namen unter `example.com`, den keine andere Site ausliefert, erreicht dann diese Site. Typische Fälle sind eine App, die ihre Kunden unter deren eigener Subdomain bedient, oder eine Weiterleitung aller alten Subdomains auf die Hauptsite.

- Namen anderer Sites, [geparkte Domains](Parked-domains.md) und die Adresse des Panels gewinnen immer. Mit `*.example.com` auf einer Site und `www.example.com` auf einer anderen geht `www.example.com` an seine eigene Site. Der Tab **Domains** listet solche Namen.
- `*.example.com` deckt `example.com` selbst nicht ab; trag beide ein, wenn die Site für beide antworten soll.
- Die Wildcard passt auch auf tiefere Namen wie `a.b.example.com`, aber ein Wildcard-Zertifikat deckt nur eine Ebene ab, deshalb bekommen diese über HTTPS einen Zertifikatsfehler.
- Die Wildcard kann nicht die Hauptdomain oder eine Weiterleitungs-Domain sein, und andere Site-Typen können keine haben. Um den Typ einer solchen Site zu ändern, entferne zuerst die Wildcard.
- Eine Weiterleitungs-Site darf `*.example.com` auf `https://www.example.com` schicken, wenn eine andere Site `www.example.com` ausliefert. Ein Ziel, auf das die Site selbst antworten würde, wird abgelehnt, weil es eine Schleife wäre.
- DNS: Leg einen Wildcard-Eintrag wie `A *.example.com` an, der auf den Server zeigt.

Let's Encrypt prüft eine Wildcard nur über DNS. Leg die Site ohne HTTPS an und wähle dann entweder im Tab **HTTPS** **DNS** als Prüfung (Admins, mit einem [DNS-Konto](DNS-accounts.md) für die Zone) und schalte HTTPS ein, oder lade ein eigenes Wildcard-Zertifikat hoch. Beide Tabs warnen, wenn kein DNS-Konto eine Zone für die Wildcard hat.

![Eine Wildcard-Domain auf einer Reverse-Proxy-Site](images/site-domains-wildcard.png)

### Wann die Änderung wirkt {#when-the-change-takes-effect}

- **Site auf HTTPS mit Let's Encrypt, neue Namen:** Die Änderung wartet, bis ein Zertifikat für alle neuen Namen da ist, meist weniger als eine Minute. Bis dahin bleibt die Site mit ihren bisherigen Domains auf HTTPS. Hat ein neuer Name noch keinen funktionierenden DNS-Eintrag, ändert sich nichts: Der Tab zeigt den Fehler, und das Panel versucht es innerhalb einer Stunde erneut. Du kannst **Jetzt erneut versuchen**, **Jetzt ohne HTTPS wechseln** (die Site läuft dann über HTTP, bis das Zertifikat da ist; mit eingeschaltetem HSTS lehnen Browser, die die Site kennen, das ab) oder **Wechsel abbrechen**. Die neuen Namen sind für diese Site reserviert, solange die Änderung wartet.
- **Alles andere** (Site auf HTTP, eigenes Zertifikat oder das Zertifikat nennt schon jede Domain): sofort.

![Ein Domain-Wechsel, der auf sein Zertifikat wartet](images/site-domain-pending.png)

### Hauptdomain ändern {#change-the-primary-domain}

**Hauptdomain ändern** erledigt den üblichen Umzug in einem Schritt: Gib die neue Domain ein, wähle, ob ihr `www`-Name mit hinzukommt und ob die alte Domain (und ihr `www`-Name) zur Weiterleitungs-Domain wird. Das Formular zeigt die Domains nach der Änderung, bevor du speicherst.

Für eine Site mit WordPress bietet das Formular an, die WordPress-Adressen umzustellen, standardmäßig an: Sobald die neue Domain live ist, schreibt das Panel nach einem Dump die Adressen in der Datenbank von WordPress um (siehe [WordPress auf eine neue Domain umziehen](WordPress.md#moving-wordpress-to-a-new-domain)).

Sonst ändert das Panel nicht, was die Site selbst speichert: Adressen in der Datenbank (für WordPress ohne die Option führst du nach einem Backup über SSH `wp search-replace 'https://old.example.com' 'https://example.com' --all-tables` aus), Werte wie `APP_URL` in der Umgebung oder den Konfigurationsdateien der App, und DNS. Das Formular listet diese Punkte mit dem Befehl für deine Domains.

![Die Hauptdomain einer WordPress-Site ändern](images/site-domain-change-wordpress.png)

![Die Hauptdomain ändern](images/site-domain-change.png)

## Weiterleitung auf oder von www {#redirect-to-or-from-www}

Die meisten Sites sollten nur unter einem Namen antworten, entweder `example.com` oder `www.example.com`, und Besucher des anderen Namens dorthin schicken. Das wählst du in der Karte **www-Weiterleitung** im selben Tab:

- **Keine Weiterleitung:** Jede Domain zeigt die Site. Das ist der Standard.
- **Auf den Namen ohne www weiterleiten:** `www.example.com` schickt Besucher zu `example.com`.
- **Auf den www-Namen weiterleiten:** `example.com` schickt Besucher zu `www.example.com`.

Die Weiterleitung ist dauerhaft (301) und behält Pfad und Query, `www.example.com/shop?page=2` geht also auf `example.com/shop?page=2`. Mit eingeschaltetem HTTPS geht sie in einem Schritt direkt auf HTTPS, und HSTS und die Sicherheits-Header werden auch bei der Weiterleitung gesendet.

Beide Namen müssen Domains der Site sein. Fehlt einer, bietet die Karte einen Button wie **`www.example.com` hinzufügen** an; er fügt den Namen hinzu wie die Domainliste oben, leg also zuerst seinen DNS-Eintrag an. Mit eingeschaltetem HTTPS läuft die Site über HTTP, bis das neue Zertifikat ihn auch nennt. Hostashi fügt den anderen Namen nie selbst hinzu, weil ein Name ohne DNS-Eintrag das Zertifikat der ganzen Site aufhalten würde.

Die Einstellung wirkt auf jedes Paar aus einer Domain und ihrem `www`-Namen, eine Site mit `example.com`, `www.example.com`, `example.de` und `www.example.de` leitet also beide Paare weiter. Andere Domains der Site, etwa `shop.example.com`, bleiben unberührt. Weiterleitungs-Sites haben diese Karte nicht: Sie schicken ohnehin jeden Namen an ihr Ziel.

![Die www-Weiterleitung einer Site](images/site-www.png)

## HTTPS {#https}

Die Schalter und das Zertifikat liegen im Tab **Domains & HTTPS › HTTPS**. Mit eingeschaltetem **HTTPS mit einem Zertifikat von Let's Encrypt** holt Hostashi ein Zertifikat für alle Domains der Site, erneuert es selbst und leitet HTTP auf HTTPS um. Sites werden mit HTTP/2 und HTTP/3 ausgeliefert.

Lässt sich das Zertifikat nicht ausstellen, sagt die Seite der Site, warum, zum Beispiel wegen einer Domain, die nicht auf den Server zeigt. Hostashi versucht es innerhalb einer Stunde erneut. Korrigiere den DNS-Eintrag und warte, oder nimm **Jetzt erneuern** auf der Zertifikatskarte.

### HSTS {#hsts}

**HSTS: Browser nutzen für diese Site nur HTTPS** sagt Browsern, für die Domain nie wieder reines HTTP zu verwenden. Schalte es erst ein, wenn HTTPS funktioniert: Browser merken es sich ein Jahr lang, auch wenn du es später ausschaltest.

### Eigenes Zertifikat {#own-certificate}

Bekommst du Zertifikate von einer anderen CA, nimm die Zertifikatskarte im selben Tab:

- **Zertifikat hochladen:** Füge das Zertifikat, die Kette (optional) und den privaten Schlüssel ein oder lade sie hoch (PEM, ohne Passphrase; RSA mit mindestens 2048 Bit oder ECDSA P-256 oder P-384). Der Schlüssel geht dabei durch deinen Browser und das Panel.
- **CSR erstellen:** Hostashi erzeugt den Schlüssel auf dem Server und zeigt einen Certificate Signing Request. Gib ihn deiner CA und lade das Zertifikat hoch, das du zurückbekommst. Der Schlüssel verlässt den Server nie.

Hostashi prüft, dass der Schlüssel passt, die Kette vollständig ist und das Zertifikat gültig ist und jede Domain der Site abdeckt, bevor es live geht. Eigene Zertifikate werden **nicht** automatisch erneuert: Das Panel warnt 30 und 7 Tage vor dem Ablauf.
