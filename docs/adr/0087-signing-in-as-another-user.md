# ADR-0087 Signing in as another user (impersonation)

**Status:** Proposed. **Date drafted:** 2026-12-02. **Decides:** Kim. **Related:** ADR-0018 (API, scopes), ADR-0035 (users and roles, audit `actor`), ADR-0044 (account emails), ADR-0073 (MCP server), [`05-security.md`](../05-security.md) 5.4.

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

Kim wants to switch from their admin account into another user's account, to see and do exactly what that user sees and does [V: Kim, 2026-12-02]. Typical cases [A]: a customer reports "the button is missing", a new grant must be checked before the customer is told, or a customer asks the admin to do a step "as them".

What exists:

- Browser sessions are rows in `sessions` (SHA-256 of the token, `user_id`, `created_at`, `expires_at`), 12 hours absolute, one `HttpOnly`, `Secure`, `SameSite=Strict` cookie [V: `0002_auth.sql`, `internal/auth/service.go` `SessionTTL`, `internal/serve/auth_api.go` `setSessionCookie`]. Unsafe methods also need a same-origin request [V: `secure`, `sameOrigin`].
- Every request becomes an `auth.Principal` (user, token id, scopes, token site list); roles and grants are read on every request and checked by `internal/authz` [V: `internal/auth/tokens.go`, ADR-0035]. Routes that concern the caller's own account (password, TOTP, passkeys, tokens, account email, device login approval) need a browser session [V: `authn.session` in `internal/serve/tokens_api.go`].
- Admins and managers must have a second factor; TOTP or passkey [V: ADR-0035].
- `audit_log` stores `user_id` and `actor` (the username at the time), the client IP and a diff; MCP calls add `via`/`mcpTool` to `detail` from the context [V: `internal/store/users.go` `AuditChange`]. Update and delete triggers keep it append-only [V: `0002_auth.sql`].
- Account security events send an email to the account's owner (ADR-0044) [V: `internal/auth/notify.go`].
- A new role between `user` and `manager` is being designed in parallel [V: project chat, 2026-12-02]; this ADR must work for any non-admin role.

Without impersonation the admin can only guess what a user sees, or ask for the user's password, which is worse [A].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. The admin's session temporarily acts as the user (two columns on `sessions`)** | No second credential exists; the impersonation cannot outlive or leave the admin's session; ending it needs no stored admin token; small change | All tabs of that admin session switch together |
| B. A second session for the user, plus a second cookie that keeps the admin's session | Tabs could differ | Two cookies to keep consistent; a stolen impersonation cookie is a full session of the user; "back to admin" must restore a token the server only stores hashed |
| C. Read-only "view as" (preview of the user's permissions, no actions) | Cannot change anything | Does not cover "do this step as the user", which Kim asked for [A]; needs a second rendering of every page |
| D. A token minted for the user (API or MCP) | Works for scripts | A token that acts as another person can leak and be used anywhere; no banner, no clear end |

## Recommendation

**A.**

### Who may impersonate whom

1. Only an **admin**, only in a **browser session**. API tokens, MCP (ADR-0073) and the CLI cannot start it, and a token never acts as another user.
2. The target must be an enabled account with an accepted invitation and a role other than `admin` (today `manager` and `user`, and the new role once it exists). Never another admin, never oneself, never an impersonation inside an impersonation.
3. **Fresh second factor.** Starting needs a TOTP code or a passkey confirmation of the admin, even inside a valid session, so a session left open on another computer cannot be turned into another person's account [A].

### How it works

4. Migration 0082 adds to `sessions` the columns `impersonating_id` (references `users`, `ON DELETE SET NULL`) and `impersonation_expires_at`. Starting sets both on the admin's own session row; no new cookie and no new token.
5. On every request with that session the principal is built for the **target** (its role, grants, second-factor state), and carries the admin as `Impersonator`. Before that, the server checks again that the admin is still an enabled admin and the target still an enabled non-admin; if not, the impersonation ends and the request continues as the admin.
6. **Time limit: 60 minutes**, not extended by activity; afterwards the session is the admin's again and the panel says so. It also ends with the admin's session (logout, 12-hour limit, the admin being disabled), and when the target is disabled, deleted or made an admin.
7. **The admin gets exactly the user's rights, never more**: what the user cannot do answers `403`/`404` as it would for the user. Server settings, the Users page and the audit log are therefore out of reach until the admin goes back.
8. **Blocked while impersonating**, also where the user could do it: password, TOTP, passkeys, account email, API tokens (create, list, delete), approving a CLI device login, changing the user's preferences, starting another impersonation. These change the user's credentials or create something that outlives the impersonation. The answer is `403 impersonation_active`. One `authz` rule enforces it, and the route matrix test of ADR-0035 gets an "impersonating admin" principal for every route.
9. **Back to admin:** `DELETE /api/v1/auth/impersonation` clears the two columns. Apart from it, the only account routes allowed while impersonating are `GET /api/v1/auth/me` and logout (which ends the admin's whole session).
10. CSRF protection is unchanged: start and end are unsafe methods on the same `SameSite=Strict` cookie and pass the same-origin check.

### Audit log

11. Every entry written while impersonating keeps `user_id`/`actor` = the **user** (so the account's history stays complete) and fills a new column **`impersonator`** with the admin's username (migration 0082, `''` otherwise, protected by the append-only trigger). It comes from the request context, like the MCP marker today, so no call site changes.
12. Start and end are entries of their own, written as the admin: `auth.impersonation.start` (target, expiry) and `auth.impersonation.end` (target, reason: `back`, `expired`, `logout`, `target_changed`).
13. The audit log page shows "kim as bob" in the actor column and gets a filter "impersonated actions". The API gains the filter `impersonator`.

### Panel

14. Users page: a row action "Sign in as" ("Als … anmelden") for eligible accounts. The dialog names the target clearly (bold username, as on every confirmation) and asks for the TOTP code or a passkey.
15. While impersonating, a banner that cannot be closed stays at the top of every page: "You are signed in as **bob** (manager) · 42 min left · Back to admin". Language and time zone stay the admin's.
16. `GET /api/v1/auth/me` returns `impersonator` (id, username, expiresAt) so the panel can show the banner and the remaining time.

### API

- `POST /api/v1/users/{id}/impersonation` with `{"code": "..."}` or a passkey ceremony id and response: admin, browser session, action `users:impersonate` (no token scope).
- `DELETE /api/v1/auth/impersonation`.
- Both through `mux.Op` with OpenAPI entries.

### Notifying the user

The user gets **no email** by default [A: Kim operates the server for these customers and often acts on their request]. Every action stays in the audit log with both names. A per-server switch "Tell users by email when an admin signs in as them" can follow later if Kim wants it (open question 3).

## Consequences

- Migration 0082 (`sessions.impersonating_id`, `sessions.impersonation_expires_at`, `audit_log.impersonator`), no new dependency, no agent change, no `os/exec`.
- `auth.Principal` gets `Impersonator`; `SessionPrincipal` resolves it; `authz` gets the rule for blocked account actions; the route matrix test covers it.
- The admin can see and change everything the user can, including site files and databases of the user's sites. That is the purpose, and why only admins can do it, with a fresh second factor, a time limit and a full audit trail [A].
- All tabs of the admin's browser session switch together; the banner makes this visible.
- Work in three PRs [E]: 1. store and auth (migration, principal, blocked actions, matrix test, audit column); 2. API (start, end, `/auth/me`, audit filter, OpenAPI); 3. panel (Users action, dialog, banner, audit display, docs), with screenshots before the PR.

## Risks to name openly

- **A forgotten block is a way to change a user's credentials.** The rule sits in one place in `authz`, and the matrix test runs every route as an impersonating admin [A].
- **A stolen admin session** could impersonate only with the admin's second factor, and the impersonation dies with that session [A].
- **Privacy.** The admin reads what the user can read. Customers of Maki IT should know that the operator can do this; that belongs in Kim's contract or privacy terms, not in the code. Not legal advice.
- Not a pentest.

## Out of scope

Impersonating admins, impersonation through tokens, MCP or CLI, SSH or SFTP as the user, a read-only "view as" mode, emails to the user (see open question 3).

## Open questions

1. Admins may impersonate every enabled non-admin account (`manager`, `user`, the new role), never another admin? Recommendation: yes.
2. Time limit 60 minutes, not extended by activity? Recommendation: yes.
3. No email to the user by default, audit log only? Recommendation: yes; a switch for emails later if needed.
