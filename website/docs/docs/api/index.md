---
description: "The HTTP API of the Hostashi panel: how to log in with an API token, send requests and read errors, and where the OpenAPI document is."
tags:
  - API
  - Automation
---

# API

**For:** developers and admins who automate Hostashi with scripts, CI jobs or monitoring.
{ .hs-for }

Everything the panel does goes through its HTTP API, and the `hostashi` [command line](../Command-line.md) uses the same API. Whatever you can click in the panel, a script can do with an API token.

The pages under **Endpoints** list every operation, generated from the OpenAPI document of the current release. The request and response bodies are on [Schemas](schemas.md). The search of this site finds the pages, but not every single operation; use your browser's search on the page for that.

## Base address

The API lives on your panel's address under `/api/v1`, for example `https://panel.example.com/api/v1`. It speaks JSON over HTTPS.

## Log in with a token

Create an [API token](../API-tokens.md) on your account page and send it as a bearer token:

```sh
curl -H "Authorization: Bearer $HOSTASHI_TOKEN" https://panel.example.com/api/v1/sites
```

Each operation names what it needs under **Access**:

- **Token scope**: the token must have this scope, for example `sites:read`. The scope `sites:read` covers reading sites, `sites:write` changing them; scopes marked *high risk* in the panel, such as `files:write`, can change code that runs on the server. `GET /api/v1/scopes` lists all scopes with their risk.
- **Role permission**: your [role](../Users-and-roles.md) must allow the action as well. A token never gets more than the account it belongs to, and a token limited to some sites works only on those.
- **Browser session only**: account security such as passwords, passkeys and creating tokens needs a login in the browser. A token cannot do it.

A missing or revoked token gets `401`, a token without the scope or the permission `403`.

## Errors

An error has a status code of 4xx or 5xx and this body:

```json
{
  "error": {
    "code": "invalid_argument",
    "message": "The domain is not valid.",
    "reasons": [],
    "requestId": "…"
  }
}
```

`code` is meant for scripts, for example `invalid_argument`, `not_found`, `forbidden` or `rate_limited`; `message` is for people. `reasons` lists the single problems when there are several. Give the `requestId` when you report a problem.

## OpenAPI document

The whole API is described in an [OpenAPI 3.1 document](openapi.json). Your own panel serves the one for its version at `/api/v1/openapi.json` to every logged-in user or token. Use it to generate a client or to import the API into a tool such as an HTTP client.

## Endpoints

| Area | Pages |
|---|---|
| Account and access | [Login and session](auth.md), [Your account](account.md), [Passkeys](passkeys.md), [API tokens](tokens.md), [Users](users.md) |
| Sites | [Sites](sites.md), [Files](files.md), [Git deploy](git.md), [Cron jobs](cron.md), [SSH and SFTP](ssh.md), [PHP](php.md), [Node.js](node.md), [Python](python.md), [Parked domains](parked.md), [DNS accounts](dns-accounts.md), [Virus scan](malware.md), [Limits](limits.md) |
| Data | [Databases](databases.md), [Database servers](db-servers.md), [Backups](backups.md), [Migrations](migrations.md) |
| Server | [Maintenance and error pages](pages.md), [Services](services.md), [Firewall](firewall.md), [Audit log](audit.md), [Settings](settings.md), [System](system.md), [Panel](panel.md) |
