---
tags:
  - API
  - Users
  - Security
---

# API tokens

**For:** everyone with a panel account.
{ .hs-for }

An API token lets a script, a monitoring system, a deploy job or the `hostashi` command line use the panel's API as you. You can have several tokens, one for each job, and each one has its own name, scopes, sites and lifetime. Revoke a token and only the job that used it stops working.

A token never gets more than your account: only the scopes your [role](Users-and-roles.md) can use and only the sites you can reach. If your account is disabled, its tokens stop working too.

For an AI assistant, create a token with the **AI assistant (read-only)** preset; see [AI assistants (MCP)](AI-assistants.md).

![API tokens on the account page](images/account-tokens.png)

## Create a token

1. Open **Your account** (your name at the bottom of the menu) and go to **API tokens**.
2. Click **New token** and give it a name that says what uses it, for example "Uptime monitoring".
3. Pick what the token may do. **Only reading** ticks the scopes that read, **All but high risk** everything except the scopes marked *high risk*, **None** clears the list. Pick high-risk scopes such as `files:write` or `cron:write` only if the job needs them.
4. Leave **Every site I can reach** on, or untick it and pick the sites. A token limited to some sites works only on those sites; it cannot do what spans the server, such as creating a site, cloning one (a clone is a new site) or parking domains.
5. Set how many days the token is valid, 1 to 365. **Never expires** is for a job you look after yourself; such a token works until you revoke it.
6. Click **Create token**.

![A new API token](images/account-token-new.png)

The panel then shows the token once. Copy it into your password manager or the secret store of your CI system and click **I have saved it**. Hostashi keeps only a hash and cannot show it again; if it is lost, [rotate the token](#rotate-a-token) to get a new secret.

![The token is shown once](images/account-token-created.png)

Creating, listing, rotating and revoking tokens needs a login in the browser. A token cannot create other tokens.

## Use a token

Send it in the `Authorization` header:

```sh
curl -H "Authorization: Bearer $HOSTASHI_TOKEN" https://panel.example.com/api/v1/sites
```

For the command line, pass it on stdin, or set `HOSTASHI_URL` and `HOSTASHI_TOKEN` (see [Command line](Command-line.md)):

```sh
pass show hostashi/ci | hostashi login -token https://panel.example.com
```

`hostashi login` without `-token` creates a token for you through the browser, with the same choice of scopes, sites and lifetime. Those tokens are listed here as well, named after the computer.

## Rotate a token

Rotating gives a token a new secret and keeps everything else, so you can replace a token that leaked, that a colleague who left had seen, or that has expired, without setting it up again.

1. Click the rotate button at the end of the row. It is there for working and expired tokens; tick **Show revoked and expired tokens** to see the expired ones. A revoked token cannot be rotated; create a new one.
2. The form starts with the token's scopes, sites and lifetime. Change them if the job needs more or less. You can only pick what your role allows now; a scope your role no longer has is named and left out. The name stays.
3. Click **Rotate token** and save the new token, which is shown once, like a new one.

![Rotating a token](images/account-token-rotate.png)

The old secret stops working at once: whatever still uses it gets `401` from that moment, so put the new token in its place right after. The lifetime counts again from the day you rotate. **Last used** starts empty, so you can see when the job first uses the new secret.

![The new secret is shown once](images/account-token-rotated.png)

Over the API, `POST /api/v1/tokens/{id}/rotate` does the same; fields you leave out keep what the token has (see the [API reference](https://hostashi.com/docs/api/)).

## Revoke a token

Click the revoke button at the end of the row and confirm. Everything that uses the token gets `401` at once. Revoked and expired tokens stay in the list for reference; tick **Show revoked and expired tokens** to see them.

The list shows when and from which address each token was last used, so a token that nobody uses any more is easy to spot. A token that runs out within 30 days is marked **Expires soon**.

Every new token, rotation and revocation is written to the [audit log](Audit-log.md), and you get an email about a new or rotated token if you have [an address set](Email-notifications.md).

There can be up to 100 working tokens per account.

Several tokens can be revoked at once from the list: see [Bulk actions](Bulk-actions.md).

## Limit where tokens are accepted from

Admins can allow tokens only from known addresses, for example the office, the VPN and the CI runners. Open **Firewall**, go to the card **API tokens** and enter one IP address or CIDR range per line. An empty list accepts tokens from anywhere.

![Where API tokens are accepted from](images/firewall-api-tokens.png)

The list applies to the tokens of every account, at once. It is not a firewall rule, so it works without the Hostashi firewall and has no rollback; logins in the browser are not affected, so a wrong list cannot lock you out of the panel. A token used from another address gets `403 ip_not_allowed`, and the attempt is written to the audit log.

The server itself, `127.0.0.1` and `::1`, is always allowed, so the `hostashi` command on it keeps working whatever the list says. A token is still needed from there, so a local user of the server (for example a site's SSH account) gets no more than with any other address.
