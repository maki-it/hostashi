---
template: home.html
hide:
  - footer
title: Hostashi – quelloffenes Control Panel für einen einzelnen Linux-Server
description: Hoste PHP-, Node.js-, Python- und statische Sites auf deinem eigenen Debian- oder Ubuntu-Server, mit HTTPS, Datenbanken, Backups und Git-Deploy. Frei und quelloffen unter der AGPL.
source_hash: 5241a84f3887
---

<!-- SPDX-License-Identifier: CC-BY-4.0 -->

<section class="hs-hero" markdown>

<div class="hs-hero__text" markdown>

<p class="hs-eyebrow">Ein Produkt von <a href="https://maki-it.de/">Maki IT</a> · Open Source · AGPL-3.0</p>

# Hosting-Panel für deinen eigenen Server

Hostashi ist ein Hosting-Control-Panel für einen einzelnen Linux-Server. Es betreibt PHP-, Node.js-, Python- und statische Sites auf nginx, mit HTTPS, Datenbanken, Backups und Git-Deploy, und der Webprozess braucht nie Root-Rechte.

<div class="hs-install" markdown>

```sh
curl -fsSLO https://get.hostashi.com/install.sh
sudo bash install.sh --yes --panel-domain panel.example.com
```

</div>

<div class="hs-actions" markdown>
[Installation](docs/Install.md){ .md-button .md-button--primary }
[Zur Doku](docs/index.md){ .md-button }
[Code auf GitHub](https://github.com/maki-it/hostashi){ .md-button .hs-button--plain }
</div>

</div>

<figure class="hs-shot hs-shot--hero">
  <img src="assets/home/sites-650.png" srcset="assets/home/sites-650.png 650w, assets/home/sites-1300.png 1300w" sizes="(max-width: 60em) 92vw, 650px" data-full="docs/images/sites.png" alt="Die Seite Sites im Hostashi-Panel: eine Liste von PHP-, statischen, Node.js-, Python- und Proxy-Sites, jede mit HTTPS" width="1300" height="812">
</figure>

</section>

<section class="hs-band" markdown>

## Alles, was eine Site braucht, und nichts darüber hinaus {#everything-a-site-needs-nothing-it-does-not}

<div class="hs-grid" markdown>

<div class="hs-card" markdown>
### Jede Art von Site {#every-kind-of-site}
PHP in mehreren Versionen nebeneinander, Node.js, Python, statische Sites, Reverse Proxies, Weiterleitungen und eigene Apps. WordPress in einem Schritt.
</div>

<div class="hs-card" markdown>
### HTTPS ohne Nachdenken {#https-without-thinking}
Let's Encrypt für jede Domain, Wildcard-Zertifikate über deinen DNS-Anbieter oder ein eigenes Zertifikat. HSTS und Sicherheits-Header pro Site.
</div>

<div class="hs-card" markdown>
### Datenbanken {#databases}
MariaDB auf dem Server, dazu externe MariaDB-, MySQL- und PostgreSQL-Server. Größenlimits, Import, Export und ein Datenbank-Tool im Browser.
</div>

<div class="hs-card" markdown>
### Backups, die sich wiederherstellen lassen {#backups-you-can-restore}
Verschlüsselte restic-Backups von Dateien und Datenbanken auf jeden SFTP-Server oder S3-kompatiblen Speicher, bis zu stündlich. Wiederherstellen im Panel, auch an Ort und Stelle; Backups gelöschter Sites bleiben, bis du sie entfernst.
</div>

<div class="hs-card" markdown>
### Git-Deploy und Staging {#git-deploy-and-staging}
Deploy per Push mit Webhook, Build-Befehle, atomare Releases und Rollback. Kopiere eine Site ins Staging und zurück.
</div>

<div class="hs-card" markdown>
### Von Anfang an abgesichert {#locked-down-by-default}
Jede Site läuft als eigener Linux-Benutzer mit Limits. Firewall, fail2ban, Virenscan, Passkeys und TOTP, Rollen und ein Audit-Log.
</div>

</div>

</section>

<section class="hs-feature" markdown>

<div class="hs-feature__text" markdown>

## Aus Git deployen, mit einem Klick zurück {#deploy-from-git-roll-back-in-a-click}

Verbinde ein Repository von GitHub, GitLab, Gitea, Forgejo oder Bitbucket. Jeder Deploy baut in einem neuen Release-Verzeichnis und geht erst live, wenn der Build klappt. Die letzten Releases bleiben, zurück geht es mit einem Klick.

[So funktioniert Git-Deploy](docs/Git-deploy.md){ .hs-link }

</div>

<figure class="hs-shot">
  <img src="assets/home/site-git-650.png" srcset="assets/home/site-git-650.png 650w, assets/home/site-git-1300.png 1300w" sizes="(max-width: 60em) 92vw, 650px" data-full="docs/images/site-git.png" alt="Der Git-Tab einer Site mit Repository, Branch, Build-Befehlen und dem Deploy-Verlauf" loading="lazy" width="1300" height="812">
</figure>

</section>

<section class="hs-feature hs-feature--flip" markdown>

<div class="hs-feature__text" markdown>

## Backups, die laufen, während du schläfst {#backups-that-run-while-you-sleep}

Wähle einen Zeitplan und wie viele tägliche, wöchentliche und monatliche Snapshots bleiben sollen. restic verschlüsselt jeden Snapshot, und das Panel warnt dich, wenn ein Backup überfällig ist.

[Backups einrichten](docs/Backups.md){ .hs-link }

</div>

<figure class="hs-shot">
  <img src="assets/home/backups-650.png" srcset="assets/home/backups-650.png 650w, assets/home/backups-1300.png 1300w" sizes="(max-width: 60em) 92vw, 650px" data-full="docs/images/backups.png" alt="Die Seite Backups mit dem Backup-Ziel, dem Zeitplan und der Liste der Snapshots" loading="lazy" width="1300" height="812">
</figure>

</section>

<section class="hs-feature" markdown>

<div class="hs-feature__text" markdown>

## Sieh, wer anklopft, und lass die Richtigen rein {#see-who-knocks-and-let-the-right-ones-in}

Die Firewall nimmt Änderungen zurück, die du nicht bestätigst, so kannst du dich nicht aussperren. fail2ban-Sperren stehen im Panel, und du kannst eine Sperre ohne Shell aufheben.

[Firewall und fail2ban](docs/Firewall.md){ .hs-link }

</div>

<figure class="hs-shot">
  <img src="assets/home/firewall-bans-650.png" srcset="assets/home/firewall-bans-650.png 650w, assets/home/firewall-bans-1300.png 1300w" sizes="(max-width: 60em) 92vw, 650px" data-full="docs/images/firewall-bans.png" alt="Die Seite Firewall mit offenen Ports und der Liste der Adressen, die fail2ban gesperrt hat" loading="lazy" width="1300" height="812">
</figure>

</section>

<section class="hs-band hs-band--split" markdown>

<div markdown>

## Gemacht für {#made-for}

- Agenturen und Freelancer, die die Sites ihrer Kunden auf eigenen Servern hosten.
- Admins, die ein Panel wollen, das sie lesen, prüfen und ändern können.
- Alle, die von CloudPanel umziehen: Hostashi scannt den alten Server, kopiert Sites und Datenbanken und gleicht vor der DNS-Umstellung noch einmal ab.

</div>

<div markdown>

## Nicht gemacht für {#not-made-for}

- Mail- oder DNS-Server: Nutze einen Mail-Anbieter und das DNS deines Registrars.
- Abrechnung, Reseller oder viele Server aus einem Panel.
- Server, auf denen schon Websites laufen: Hostashi wird auf einem frischen Server installiert.

</div>

</section>

<section class="hs-cta" markdown>

## Probier es auf einem frischen Server aus {#try-it-on-a-fresh-server}

Ein Skript installiert alles, und das Panel begrüßt dich mit einer Einrichtungsseite.

<p class="hs-maker">Hostashi wird von <a href="https://maki-it.de/">Maki IT</a> entwickelt und gepflegt, und Maki IT nutzt es auf den eigenen Servern.</p>

<div class="hs-actions" markdown>
[Hostashi installieren](docs/Install.md){ .md-button .md-button--primary }
[Release Notes](https://github.com/maki-it/hostashi/releases){ .md-button }
</div>

</section>
