---
tags:
  - PHP
  - Domains
---

# Sending email

**For:** everyone who can change the site; the pause switch and the limits for admins.
{ .hs-for }

A PHP site can send email straight from the server, for example from a contact form, a shop or WordPress. It needs no SMTP account and no mail server of yours ([ADR-0097](https://github.com/maki-it/hostashi/blob/main/docs/adr/0097-php-mail-per-site.md)). Every message is signed with the domain's own DKIM key.

Sending is off for every site until someone turns it on. While it is off, PHP's `mail()` fails as it did before, and the site's error log says so.

A site that sends through an SMTP plugin or its own mail server does not need this: leave it off.

## Turn it on

1. Open the site and go to the **App › Email (sendmail)** tab.
2. Under **Sending email**, switch on **Send email**.

![The Sending email card of a site](images/site-mail.png)

The first site on a server that turns it on also sets up the mail server (Postfix). That takes about a minute; email waits until then. Postfix only sends: it takes no mail from outside and is reachable only by Hostashi itself.

The server needs Hostashi's firewall; on a server installed with `--no-firewall` sending stays off.

## Sender

The **Sender** is used when an email has no sender of its own, for example `wordpress@example.com`. A script may also name a sender itself:

- on one of the site's domains, or on a verified [sender domain](#further-sender-domains): the email goes out with it;
- on any other domain: the email is **not sent**. `mail()` returns `false`, and the site's last messages show the reason.

A server must not send under domains that are not yours: receivers would reject the email, and the server's reputation would suffer for every site on it.

## DNS records

So that receivers such as Gmail or Outlook trust the email, the sender's domain needs three DNS records. The card shows them with a copy button and checks each one:

| Record | Name | What it does |
|---|---|---|
| DKIM (TXT) | `hostashi._domainkey.<domain>` | The public key; receivers check the signature with it. |
| SPF (TXT) | `<domain>` | Lists the servers that may send for the domain. Hostashi proposes one with this server's addresses, or your existing record with them added. |
| DMARC (TXT) | `_dmarc.<domain>` | Tells receivers what to do with email that fails the checks. Hostashi proposes `v=DMARC1; p=none` if there is none. |

Everyone who sees the site sees these records, including customers who look after their DNS themselves. Missing records do not stop the email, but it then often lands in spam. The card turns red only when the records as they stand make receivers refuse the email: an SPF record ending in `-all` without this server together with a strict DMARC policy.

Every domain the site sends from needs these records, each with its own DKIM key. The card shows the default sender's domain first; pick another domain of the site above the records to see its own.

An SPF record with `include:` may already cover the server; Hostashi cannot look inside it and shows *Check yourself*.

## Further sender domains

A site can also send under up to ten domains that are not its own, for example the company's main domain:

1. Under **Further sender domains**, enter the domain and click **Add**.
2. Set the DKIM record shown for it at the domain's DNS provider.
3. Click **Check record**. As soon as Hostashi finds the record, the domain shows *Usable* and appears in the sender's list.

The record proves that whoever controls the domain agreed. A domain of another site on this server cannot be added. **Remove** deletes the domain's key; added again later, it needs a new record.

## Limits

Every recipient address counts: an email to three people counts three. By default a site sends at most **100 recipients per hour** and **500 in 24 hours**; the whole server at most 1000 per hour. Once a limit is reached, further email is refused until there is room again, and the site's last messages show *Limit reached*.

Only admins change the limits of a site and can **pause** a site that sends spam. A paused site sends nothing until an admin starts it again.

## Last messages

The card lists the site's last messages with their recipients and result: *Sent*, *Refused*, *Limit reached* or *Try again*. Hostashi keeps this list for 14 days. *Sent* means the server took the email; whether the receiver accepted it shows only in the mail server's log.

## Check the server

`hostashi doctor` and the **Health** page check, once a site sends:

- that the mail server runs,
- how many messages wait in its queue, for example because a receiver defers them,
- that the server's addresses have a reverse DNS name (PTR). Without one many receivers reject the email; your hosting provider sets it.

Some hosting providers block outgoing port 25 on new servers. Then every message waits in the queue; ask the provider to open it.
