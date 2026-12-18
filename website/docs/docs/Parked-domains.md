---
tags:
  - Domains
---

# Parked domains

A parked domain is a domain without a site. The web server answers every request for it with a parking page and status 200, over HTTPS once its certificate is there. Use it for a domain you own but do not use yet, or for an old domain you want to keep answering.

A domain is either parked or belongs to a site, never both.

## Parked domains of an agency

An agency sees only its own parked domains: those it parked itself, directly or by deleting one of its sites. It changes, removes and turns into a site only those. The other parked domains of the server do not show up for it, and it cannot add them to its sites; that answers "domain taken". Admins and managers see every parked domain, and a domain an agency parked stays the agency's when they change it. If the agency's account is removed, its parked domains stay parked and belong to the server.

A site made of a parked domain counts against the agency's maximum number of sites like any new site. At its maximum, the agency sees no **Make site** for its parked domains, and the domain's page says to ask an admin to raise the maximum (under **Administration → Users**).

An admin hands an existing parked domain to an agency, or back to the server: open the domain and choose the agency under **Agency** → **Owner**, or pick several at once on the agency's page under **Administration → Users** (also while inviting it). Visitors notice nothing; the page and the certificate stay. The **Agency** column on the list shows admins who owns each domain.

![Handing a parked domain to an agency](images/parked-owner-edit.png)

An agency chooses from the server's parking pages but cannot add its own; the admin manages them under **Maintenance pages**.

![The parked domains of an agency](images/parked-agency.png)

## Park a domain

**For:** admins, managers and agencies.
{ .hs-for }

1. Open **Parked domains** and choose **Park a domain**.
2. Enter the domain, pick a parking page and choose whether it gets HTTPS.

The built-in parking page is used unless you choose one of your own under **Maintenance pages**.

To change the page or owner of several domains, renew their certificates or unpark them at once, see [Bulk actions](Bulk-actions.md).

## Make a site of a parked domain

**For:** admins, managers and agencies.
{ .hs-for }

1. Open **Parked domains**. In the domain's row, choose the globe button **Make a site**, or open the domain and use **Make a site** there.
2. The **New site** form opens with the domain filled in and HTTPS set as it was for the parked domain. Add more domains, such as the `www.` name, if you want.
3. Choose **Create site**.

The parking page ends when the site is live. The site gets its own certificate; until it is there, the domain is served over HTTP only. If the site cannot be created, the domain stays parked as before, with its page and certificate.

## Delete a site and park its domains

**For:** admins, managers and agencies.
{ .hs-for }

This deletes the site with its files, databases, cron jobs and SSH logins, like **Delete**, and parks the domains you choose in the same step, so they keep answering.

1. Open the site. On the **Overview** tab, in the **Danger zone** under **Delete site**, choose **Delete and park domains**.
2. All domains of the site are checked. Uncheck the ones you do not want to park; they are free afterwards. At least one must stay checked.
3. Pick a parking page and choose whether the parked domains get HTTPS.
4. Type the site's name and choose **Delete *site* and park**.

Backups of the site stay until they expire. With HTTPS, a parked domain keeps the site's certificate if it covers the domain, so it stays on HTTPS without a break; it is renewed before it expires with a certificate for that domain alone. An own certificate stays an own certificate. A domain the site's certificate does not cover gets a new certificate; until it is there, it is served over HTTP only.

If deleting stops halfway, for example because the server could not remove the site's files, the domains are parked already and the site shows as being deleted. Use **Delete** on the site again to finish.

## API

- `GET /api/v1/parked-domains`, `GET`/`PUT`/`DELETE /api/v1/parked-domains/{domain}`. For an agency, the list holds its own domains only (`"mine": true`), and any other domain answers `404`. A token limited to some sites cannot reach parked domains.
- Hand to an agency (admins, browser session only): `PUT /api/v1/parked-domains/{domain}/owner` with `{"owner": <account id>}`, `0` for the server.
- All parked domains of an agency at once (admins, browser session only): `GET`/`PUT /api/v1/users/{id}/parked-domains` with `{"parkedDomains": ["example.com"]}`; the ones left out go back to the server. `POST /api/v1/users` takes `parkedDomains` as well when it creates an agency.
- Make a site: `POST /api/v1/sites` with the parked domain in `domains`.
- Delete and park: `POST /api/v1/sites/{name}/park` with `{"domains": ["example.com"], "page": "", "tls": true, "confirm": "<name>"}`. A token needs the scopes `sites:delete` and `sites.maintenance:write`.
