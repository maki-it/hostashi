---
tags:
  - PHP
  - Domains
source_hash: f24f0d4d2ed2
---

# E-Mail-Versand

**Für:** alle, die die Site ändern dürfen; Pausieren und Limits nur Admins.
{ .hs-for }

Eine PHP-Site kann E-Mails direkt vom Server verschicken, zum Beispiel aus einem Kontaktformular, einem Shop oder WordPress. Dafür braucht es weder ein SMTP-Konto noch einen eigenen Mailserver ([ADR-0097](https://github.com/maki-it/hostashi/blob/main/docs/adr/0097-php-mail-per-site.md)). Jede E-Mail wird mit dem eigenen DKIM-Schlüssel der Domain signiert.

Der Versand ist für jede Site aus, bis ihn jemand einschaltet. Solange er aus ist, scheitert PHPs `mail()` wie bisher, und das Fehlerlog der Site sagt das.

Eine Site, die über ein SMTP-Plugin oder einen eigenen Mailserver verschickt, braucht das nicht: Lass den Versand dort aus.

## Einschalten {#turn-it-on}

1. Öffne die Site und geh auf den Tab **App › E-Mail (sendmail)**.
2. Schalte unter **E-Mail-Versand** den Schalter **E-Mails verschicken** ein.

![Die Karte E-Mail-Versand einer Site](images/site-mail.png)

Die erste Site eines Servers, die den Versand einschaltet, richtet auch den Mailserver (Postfix) ein. Das dauert etwa eine Minute; so lange warten die E-Mails. Postfix verschickt nur: Er nimmt keine E-Mails von außen an und ist nur für Hostashi selbst erreichbar.

Der Server braucht die Firewall von Hostashi; auf einem mit `--no-firewall` installierten Server bleibt der Versand aus.

## Absender {#sender}

Der **Absender** wird genutzt, wenn eine E-Mail keinen eigenen Absender hat, zum Beispiel `wordpress@example.com`. Ein Skript kann den Absender auch selbst setzen:

- auf einer Domain der Site oder einer freigeschalteten [Absender-Domain](#further-sender-domains): Die E-Mail geht damit raus;
- auf einer anderen Domain: Die E-Mail wird **nicht verschickt**. `mail()` gibt `false` zurück, und die letzten Nachrichten der Site zeigen den Grund.

Ein Server darf nicht unter fremden Domains verschicken: Empfänger würden die E-Mails ablehnen, und der Ruf des Servers litte für jede Site darauf.

## DNS-Einträge {#dns-records}

Damit Empfänger wie Gmail oder Outlook den E-Mails vertrauen, braucht die Domain des Absenders drei DNS-Einträge. Die Karte zeigt sie mit Kopieren-Knopf und prüft jeden:

| Eintrag | Name | Wozu |
|---|---|---|
| DKIM (TXT) | `hostashi._domainkey.<domain>` | Der öffentliche Schlüssel; Empfänger prüfen damit die Signatur. |
| SPF (TXT) | `<domain>` | Nennt die Server, die für die Domain senden dürfen. Hostashi schlägt einen mit den Adressen dieses Servers vor, oder deinen vorhandenen Eintrag mit ihnen ergänzt. |
| DMARC (TXT) | `_dmarc.<domain>` | Sagt Empfängern, was mit E-Mails passiert, die die Prüfungen nicht bestehen. Hostashi schlägt `v=DMARC1; p=none` vor, wenn es keinen gibt. |

Alle, die die Site sehen, sehen diese Einträge, auch Kunden, die ihr DNS selbst verwalten. Fehlende Einträge halten die E-Mails nicht auf, aber sie landen dann oft im Spam. Rot wird die Karte nur, wenn Empfänger die E-Mails mit den Einträgen, wie sie stehen, ablehnen: ein SPF-Eintrag, der auf `-all` ohne diesen Server endet, zusammen mit einer strengen DMARC-Richtlinie.

Jede Domain, von der die Site verschickt, braucht diese Einträge, jede mit ihrem eigenen DKIM-Schlüssel. Die Karte zeigt zuerst die Domain des Standard-Absenders; über den Einträgen wählst du eine andere Domain der Site, um ihre eigenen zu sehen.

Ein SPF-Eintrag mit `include:` deckt den Server vielleicht schon ab; Hostashi kann nicht hineinschauen und zeigt *Selbst prüfen*.

## Weitere Absender-Domains {#further-sender-domains}

Eine Site kann auch unter bis zu zehn Domains verschicken, die nicht zu ihr gehören, etwa der Hauptdomain der Firma:

1. Trag die Domain unter **Weitere Absender-Domains** ein und klick auf **Hinzufügen**.
2. Setz den angezeigten DKIM-Eintrag beim DNS-Anbieter der Domain.
3. Klick auf **Eintrag prüfen**. Sobald Hostashi den Eintrag findet, zeigt die Domain *Nutzbar* und steht in der Auswahl des Absenders.

Der Eintrag belegt, dass zustimmt, wer die Domain verwaltet. Eine Domain einer anderen Site auf diesem Server lässt sich nicht hinzufügen. **Entfernen** löscht den Schlüssel der Domain; fügst du sie später wieder hinzu, braucht sie einen neuen Eintrag.

## Limits {#limits}

Gezählt wird jede Empfängeradresse: Eine E-Mail an drei Personen zählt drei. Standardmäßig verschickt eine Site höchstens **100 Empfänger pro Stunde** und **500 in 24 Stunden**, der ganze Server höchstens 1000 pro Stunde. Ist ein Limit erreicht, werden weitere E-Mails abgelehnt, bis wieder Platz ist, und die letzten Nachrichten der Site zeigen *Limit erreicht*.

Nur Admins ändern die Limits einer Site und können eine Site, die Spam verschickt, **pausieren**. Eine pausierte Site verschickt nichts, bis ein Admin sie wieder startet.

## Letzte Nachrichten {#last-messages}

Die Karte zeigt die letzten Nachrichten der Site mit Empfängern und Ergebnis: *Verschickt*, *Abgelehnt*, *Limit erreicht* oder *Später erneut*. Hostashi behält diese Liste 14 Tage. *Verschickt* heißt, der Server hat die E-Mail angenommen; ob der Empfänger sie angenommen hat, steht nur im Log des Mailservers.

## Den Server prüfen {#check-the-server}

`hostashi doctor` und die Seite **Zustand** prüfen, sobald eine Site verschickt:

- ob der Mailserver läuft,
- wie viele Nachrichten in seiner Warteschlange liegen, etwa weil ein Empfänger sie zurückstellt,
- ob die Adressen des Servers einen Reverse-DNS-Namen (PTR) haben. Ohne ihn lehnen viele Empfänger die E-Mails ab; ihn setzt dein Hosting-Anbieter.

Manche Hosting-Anbieter sperren ausgehenden Port 25 bei neuen Servern. Dann bleibt jede Nachricht in der Warteschlange; bitte den Anbieter, ihn zu öffnen.
