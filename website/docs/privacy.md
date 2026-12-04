---
title: Datenschutz / Privacy
description: Datenschutzhinweise für hostashi.com und get.hostashi.com. Privacy notice for hostashi.com and get.hostashi.com.
hide:
  - navigation
  - footer
---

<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Datenschutz / Privacy

[Deutsch](#deutsch) · [English](#english)

## Deutsch

Diese Hinweise gelten für die Websites **hostashi.com** (mit `www.hostashi.com`) und **get.hostashi.com**. Für die Software Hostashi, die Sie auf Ihrem eigenen Server betreiben, sind Sie selbst verantwortlich; sie sendet keine Daten an uns.

### Verantwortlicher

Maki IT (Einzelunternehmen), Kim Oliver Drechsel. Anschrift und weitere Angaben im [Impressum](https://maki-it.de/impressum/). E-Mail: <kontakt@maki-it.de>.

### hostashi.com

hostashi.com wird auf einem Server ausgeliefert, den Maki IT selbst betreibt, in Deutschland.

Bei jedem Aufruf speichert der Webserver ein Zugriffsprotokoll: Ihre IP-Adresse, Datum und Uhrzeit, die aufgerufene Adresse, den HTTP-Statuscode, die übertragene Datenmenge, die zuvor besuchte Seite (Referrer) und die Kennung Ihres Browsers (User-Agent). Wir brauchen diese Daten, um die Website sicher zu betreiben, Fehler zu finden und Angriffe abzuwehren. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO; unser berechtigtes Interesse ist der sichere und stabile Betrieb. Die Protokolle werden nach **7 Tagen** automatisch gelöscht. Wiederholte fehlgeschlagene Zugriffe auf geschützte Bereiche können dazu führen, dass Ihre IP-Adresse vorübergehend gesperrt wird.

Die Website setzt **keine Cookies**. Schriften und Bilder liegen auf demselben Server; außer der Reichweitenmessung und der Anzeige des GitHub-Repositorys unten lädt sie nichts von anderen Servern nach. Ihr Browser speichert lokal, ob Sie das helle oder dunkle Farbschema gewählt haben, und Zwischenstände der Suche. Diese Angaben verlassen Ihr Gerät nicht; die Speicherung ist für die von Ihnen gewünschte Funktion unbedingt erforderlich (§ 25 Abs. 2 Nr. 2 TDDDG).

Links zu GitHub und anderen Websites führen zu deren Angeboten; dort gelten deren Datenschutzhinweise.

Oben rechts zeigt die Website das GitHub-Repository mit der neuesten Version und der Zahl der Sterne und Forks. Diese Angaben lädt Ihr Browser direkt von `api.github.com` der GitHub, Inc. (USA, unter dem EU-US Data Privacy Framework zertifiziert); GitHub erhält dabei Ihre IP-Adresse und die Kennung Ihres Browsers. Das Ergebnis speichert Ihr Browser lokal zwischen, damit die Abfrage nicht bei jedem Seitenaufruf erneut erfolgt. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO; unser berechtigtes Interesse ist, auf den Quelltext und seine Verbreitung hinzuweisen.

#### Reichweitenmessung mit Rybbit

Um zu sehen, welche Seiten gelesen werden und wo die Dokumentation fehlt, verwenden wir [Rybbit](https://rybbit.io/), ein quelloffenes Statistikwerkzeug. Es läuft auf einem eigenen Server von Maki IT (`tracking.maki-it.de`); die Daten gehen an keinen Dritten. Rybbit setzt keine Cookies und erfasst: aufgerufene Seiten und Zeitpunkt, die zuvor besuchte Seite (Referrer), Browsertyp, Betriebssystem und Gerätetyp, das aus der IP-Adresse abgeleitete Land bzw. die Region, Kampagnenangaben aus der Adresse (`utm_…`) sowie angeklickte Links zu anderen Websites. Die IP-Adresse selbst wird nicht gespeichert. Um Besuche zu zählen, bildet Rybbit aus IP-Adresse und Browserkennung einen Hashwert, der täglich wechselt; daraus lässt sich die IP-Adresse nicht zurückgewinnen. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO; unser berechtigtes Interesse ist, die Website und die Dokumentation zu verbessern. Sie können der Messung jederzeit per E-Mail widersprechen oder sie mit einem Inhaltsblocker verhindern.

### get.hostashi.com

get.hostashi.com stellt das Installationsskript, das apt-Repository und einen WP-CLI-Spiegel bereit. Die Seite wird wie hostashi.com auf einem Server ausgeliefert, den Maki IT selbst betreibt, in Deutschland. Für jeden Abruf, auch durch `curl` oder `apt` auf Ihrem Server, speichert der Webserver dasselbe Zugriffsprotokoll wie oben für hostashi.com beschrieben; es wird nach **7 Tagen** automatisch gelöscht.

Aus diesen Protokollen zählen wir einmal am Tag, wie viele Hostashi-Installationen es ungefähr gibt: wie viele verschiedene IP-Adressen die Paketliste abgerufen haben, wie oft das Installationsskript geladen wurde, wie oft welche Version heruntergeladen wurde und welche apt-Versionen dabei vorkamen. Gespeichert werden nur diese Zahlen, keine IP-Adressen. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO; unser berechtigtes Interesse ist der sichere Betrieb und zu wissen, wie verbreitet Hostashi ist und welche Versionen noch im Einsatz sind.

Die Hostashi-Pakete selbst (`.deb`) leitet der Server an die Releases auf **GitHub** weiter, einen Dienst der GitHub, Inc., 88 Colin P. Kelly Jr. Street, San Francisco, CA 94107, USA. Beim Herunterladen verarbeitet GitHub Ihre IP-Adresse und technische Angaben zum Abruf, um die Datei auszuliefern und den Dienst zu schützen; GitHub zählt die Downloads je Datei. Dabei können Daten in die USA übertragen werden. GitHub ist unter dem EU-US Data Privacy Framework zertifiziert. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO; unser berechtigtes Interesse ist eine schnelle und ausfallsichere Verteilung der Pakete. Fällt unser Server aus, liefern wir get.hostashi.com vorübergehend über **GitHub Pages** aus; dann verarbeitet GitHub auch die übrigen Abrufe. Einzelheiten: [GitHub General Privacy Statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).

Auf der Startseite von get.hostashi.com messen wir die Reichweite ebenfalls mit Rybbit, wie oben für hostashi.com beschrieben. Abrufe der Dateien durch `curl` oder `apt` werden dabei nicht erfasst, denn dabei läuft kein Skript.

### Ihre Rechte

Sie haben das Recht auf Auskunft (Art. 15 DSGVO), Berichtigung (Art. 16), Löschung (Art. 17), Einschränkung der Verarbeitung (Art. 18), Datenübertragbarkeit (Art. 20) und Widerspruch gegen die Verarbeitung (Art. 21). Schreiben Sie dazu an <kontakt@maki-it.de>. Sie können sich außerdem bei einer Datenschutz-Aufsichtsbehörde beschweren, zum Beispiel beim Bayerischen Landesamt für Datenschutzaufsicht (BayLDA), Promenade 18, 91522 Ansbach.

## English

This notice covers the websites **hostashi.com** (including `www.hostashi.com`) and **get.hostashi.com**. The German version above is authoritative. The Hostashi software you run on your own server is under your own responsibility; it sends no data to us.

### Controller

Maki IT (sole proprietorship), Kim Oliver Drechsel. Postal address and further details in the [legal notice](https://maki-it.de/impressum/). Email: <kontakt@maki-it.de>.

### hostashi.com

hostashi.com is served from a server that Maki IT operates itself, in Germany.

For every request the web server writes an access log: your IP address, date and time, the requested address, the HTTP status code, the number of bytes sent, the referring page and your browser's user agent. We need this to run the site securely, find errors and fend off attacks. The legal basis is Art. 6(1)(f) GDPR; our legitimate interest is secure and stable operation. The logs are deleted automatically after **7 days**. Repeated failed requests to protected areas can get your IP address blocked for a while.

The site sets **no cookies**. Fonts and images come from the same server; apart from the statistics and the GitHub repository widget below it loads nothing from other servers. Your browser stores locally whether you chose the light or dark colour scheme, and the state of the search. This never leaves your device and is strictly necessary for the function you asked for (Section 25(2) no. 2 TDDDG).

Links to GitHub and other sites lead to their services, where their privacy notices apply.

At the top right the site shows the GitHub repository with its latest version and its number of stars and forks. Your browser loads these directly from `api.github.com` of GitHub, Inc. (USA, certified under the EU-US Data Privacy Framework); GitHub receives your IP address and your browser's user agent. Your browser caches the result locally, so it is not fetched on every page. The legal basis is Art. 6(1)(f) GDPR; our legitimate interest is pointing to the source code and how widely it is used.

#### Statistics with Rybbit

To see which pages are read and where the documentation falls short, we use [Rybbit](https://rybbit.io/), an open-source statistics tool. It runs on Maki IT's own server (`tracking.maki-it.de`); no data goes to third parties. Rybbit sets no cookies and records: pages visited and when, the referring page, browser type, operating system and device type, the country or region derived from the IP address, campaign parameters in the address (`utm_…`) and clicked links to other sites. The IP address itself is not stored. To count visits, Rybbit derives a hash from the IP address and the browser's user agent that changes every day; the IP address cannot be recovered from it. The legal basis is Art. 6(1)(f) GDPR; our legitimate interest is improving the site and its documentation. You can object at any time by email, or prevent it with a content blocker.

### get.hostashi.com

get.hostashi.com serves the install script, the apt repository and a WP-CLI mirror. Like hostashi.com, it is served from a server that Maki IT operates itself, in Germany. For every request, including those by `curl` or `apt` on your server, the web server writes the same access log as described above for hostashi.com; it is deleted automatically after **7 days**.

Once a day we count from these logs roughly how many Hostashi installations exist: how many distinct IP addresses fetched the package list, how often the install script was downloaded, how often each version was downloaded and which apt versions appeared. Only these numbers are stored, no IP addresses. The legal basis is Art. 6(1)(f) GDPR; our legitimate interest is secure operation and knowing how widely Hostashi is used and which versions are still running.

The Hostashi packages themselves (`.deb`) are redirected to the releases on **GitHub**, a service of GitHub, Inc., 88 Colin P. Kelly Jr. Street, San Francisco, CA 94107, USA. When a package is downloaded, GitHub processes your IP address and technical details of the request to deliver the file and protect the service; GitHub counts downloads per file. Data may be transferred to the USA. GitHub is certified under the EU-US Data Privacy Framework. The legal basis is Art. 6(1)(f) GDPR; our legitimate interest is fast and reliable distribution of the packages. If our server fails, we serve get.hostashi.com from **GitHub Pages** for a while; GitHub then also processes the other requests. Details: [GitHub General Privacy Statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).

On the start page of get.hostashi.com we also count visits with Rybbit, as described above for hostashi.com. Downloads by `curl` or `apt` are not counted, because no script runs there.

### Your rights

You have the right of access (Art. 15 GDPR), rectification (Art. 16), erasure (Art. 17), restriction of processing (Art. 18), data portability (Art. 20) and to object (Art. 21). Write to <kontakt@maki-it.de>. You may also complain to a data protection supervisory authority, for example the Bavarian Data Protection Authority (BayLDA), Promenade 18, 91522 Ansbach, Germany.
