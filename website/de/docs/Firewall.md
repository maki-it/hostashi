---
tags:
  - Sicherheit
  - Server-Admin
source_hash: cb5e96cfaf27
---

# Firewall

**Für:** Panel-Admins.
{ .hs-for }

Hostashi betreibt eine eigene Firewall (nftables). Sie lässt SSH, die Websites und das Panel herein und verwirft alles andere. Ausgehender Verkehr wird nicht eingeschränkt. Hat dein Anbieter zusätzlich eine Firewall vor dem Server, gilt die weiterhin: Öffne einen Port auch dort.

Öffne **Server → Firewall**. Der Tab **Firewall** enthält die Regeln unten und die Allowlist für API-Tokens; der Tab **Gesperrte Adressen** zeigt, was fail2ban sperrt (siehe [Gesperrt nach fehlgeschlagenen Anmeldungen](#blocked-after-failed-logins)).

## Was immer offen ist {#what-is-always-open}

Die Ports 80 und 443 (TCP, und UDP für HTTP/3) sind für die Sites immer offen und lassen sich im Panel nicht schließen. SSH (22) und der Panel-Port (8443) sind für alle offen, bis du eine Allowlist setzt.

## Allowlists für SSH und das Panel {#allowlists-for-ssh-and-the-panel}

Gib unter **Allowlists** die Adressen oder Netze ein (zum Beispiel `203.0.113.7` oder `198.51.100.0/24`), die SSH oder das Panel erreichen dürfen. Alle anderen werden verworfen. Die Seite zeigt **deine Adresse, so wie das Panel sie sieht**, damit du dich nicht aussperrst.

Läuft das Panel auf Port 443 unter einem eigenen Hostnamen, prüft stattdessen nginx seine Allowlist (siehe [Installation](Install.md#panel-without-a-port)).

![Die Seite „Firewall“](images/firewall.png)

Woher API-Tokens angenommen werden, stellst du auf derselben Seite in einer eigenen Karte ein; siehe [API-Tokens](API-tokens.md#limit-where-tokens-are-accepted-from).

## Weitere Ports öffnen {#open-more-ports}

Füg unter **Geöffnete Ports** einen Port oder einen Bereich hinzu (`3000` oder `6000-6010`), das Protokoll und optional die Adressen, für die er offen ist.

## Jede Änderung wird zurückgerollt, wenn du sie nicht bestätigst {#every-change-rolls-back-unless-you-confirm-it}

Eine falsche Regel könnte dich aussperren, deshalb wird jede Änderung zuerst getestet:

- **Panel-Zugang geändert:** Dein Browser prüft, ob das Panel noch antwortet, und bestätigt von selbst.
- **SSH-Allowlist geändert:** Das Panel bittet dich, ein **neues** Terminal zu öffnen und dich per SSH anzumelden. Lass deine offene Sitzung offen, bis das klappt, und wähle dann **SSH klappt, Regeln behalten**.

Ohne Bestätigung werden die Regeln nach der auf der Seite gezeigten Zeit zurückgerollt. Die Seite sagt dann, dass die letzte Änderung zurückgerollt wurde.

## Gesperrt nach fehlgeschlagenen Anmeldungen {#blocked-after-failed-logins}

Unabhängig von diesen Regeln sperrt fail2ban Adressen für eine Weile nach wiederholt fehlgeschlagenen SSH- oder Panel-Anmeldungen, nach wiederholt falschen Passwörtern auf einer Site mit [Zugriffsschutz](Access-protection.md) und nach 10 fehlgeschlagenen WordPress-Anmeldungen innerhalb von 10 Minuten auf einer Site, deren Härtung `wp-login.php` mit einem Ratenlimit versieht (das tun die [Anwendungsprofile](Application-profiles.md) WordPress und WooCommerce). Eine Adresse, die immer wieder gesperrt wird, wird für eine Woche von allem gesperrt, auch von SSH.

Eine Sperre gilt für den ganzen Server: Eine gesperrte Adresse erreicht eine Stunde lang keine seiner Sites, nicht nur den WordPress-Login. Um eine Site aus der WordPress-Login-Prüfung herauszunehmen, entferne `wp-login.php` aus ihren PHP-Dateien mit Ratenlimit im Tab **Sicherheit › Härtung** der Site.

Hinter einem CDN oder Proxy wie Cloudflare zählt fail2ban die fehlgeschlagenen Anmeldungen einer Site mit der Einstellung [Echte IP](Real-visitor-address.md) weiter, aber die Sperre hält diesen Besucher nicht auf: Die Verbindungen kommen vom CDN, dessen Adressen nie gesperrt werden. Nutze für solche Sites den eigenen Schutz des CDN.

Bei IPv6 sperrt fail2ban das ganze /64-Netz der Adresse, weil ein Anschluss meist ein eigenes /64 hat und ein Angreifer für jeden Versuch eine neue Adresse daraus nehmen kann. Enthält das /64 auch eine Adresse dieses Servers (ein Netz, das mit anderen Kunden geteilt wird), wird nur die einzelne Adresse gesperrt. Das Entsperren einer Adresse hebt die Sperre ihres /64 auf.

Der Tab **Gesperrte Adressen** auf der Seite „Firewall“ zeigt jede gesperrte Adresse, warum sie gesperrt wurde, seit wann und bis wann, und wie viele fehlgeschlagene Anmeldungen jede Art von Schutz gezählt hat. Filtere die Liste nach **Art der Sperre** (SSH-Anmeldungen, Panel-Anmeldungen, passwortgeschützte Sites, WordPress-Anmeldungen, Wiederholungstäter; WordPress-Anmeldungen nur, solange eine Site sie braucht) und nach IP-Adresse: ein Teil wie `203.0.113.`, eine ganze Adresse oder ein Bereich wie `203.0.113.0/24` oder `2001:db8::/32`. Die Liste zeigt 50 Adressen pro Seite, die neuesten zuerst, so bleibt sie auch bei Tausenden gesperrter Adressen schnell. Wurde ein Kunde oder du versehentlich ausgesperrt, wähle neben der Adresse **Entsperren** und bestätige. Die Adresse ist sofort überall entsperrt; neue fehlgeschlagene Anmeldungen sperren sie wieder. Jedes Entsperren steht im Audit-Log.

![Gesperrte Adressen auf der Seite „Firewall“](images/firewall-bans.png)

Auf der Kommandozeile listet `hostashi firewall bans` die gesperrten Adressen (`-jail JAIL` und `-address TEXT` filtern wie die Seite), und `hostashi firewall unban ADRESSE` entsperrt eine. Läuft fail2ban nicht, sagt die Karte das, und **Zustand** zeigt eine Warnung.

### Eigene Adressen nie sperren {#never-block-your-own-addresses}

Füg unter **Nie sperren** unter der Liste die Adressen und Bereiche hinzu, die fail2ban nie sperren soll, etwa dein Büro (`203.0.113.7`), ein VPN (`2001:db8:4d2::/48`) oder den Monitoring-Server, jeweils mit einer kurzen Notiz. **Meine Adresse** fügt die Adresse hinzu, die das Panel für deinen Browser sieht. **Speichern** wendet die Liste sofort auf jede Art von Schutz an, auch SSH, und entsperrt gesperrte Adressen, die auf der Liste stehen.

Füg nur Adressen hinzu, denen du vertraust: Von dort lassen sich Passwörter unbegrenzt ausprobieren. Bereiche breiter als `/16` (IPv4) oder `/32` (IPv6) werden abgelehnt, und das Formular warnt bei allem, was breiter als `/24` oder `/48` ist. Loopback wird ohnehin nie gesperrt. Die eigenen Adressen des Servers brauchen ebenfalls keinen Eintrag.

![Die Nie-sperren-Liste auf der Seite „Firewall“](images/firewall-never-block.png)

Mehrere Adressen lassen sich auf einmal entsperren: siehe [Massenaktionen](Bulk-actions.md).

## Ohne die Hostashi-Firewall {#without-the-hostashi-firewall}

Ein mit `--no-firewall` installierter Server hat keine Hostashi-Firewall; die Seite sagt das. Nutze das nur hinter einer Firewall des Anbieters. Um stattdessen bei der Installation weitere Ports hinzuzufügen, nimm `--firewall-allow PORT/PROTO`.
