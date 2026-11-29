# ADR-0081 S3-compatible object storage as a backup target

**Status:** Accepted (Kim, 2026-11-29). **Date drafted:** 2026-11-29. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0008 (backups with restic, and its amendments), ADR-0018 (REST API), ADR-0041 (external database servers, own CA), ADR-0058 (OpenAPI and CLI), ADR-0071 (UI in English and German), ADR-0074 (backups of deleted sites).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants S3-compatible object storage as a backup target next to SFTP (2026-11-29).
- ADR-0008 already names S3 as "later, as a further typed target kind, never as a free-form restic URL" [V: ADR-0008 recommendation 2].
- Today a server has exactly one target, `BackupTarget{User, Host, Port, Path}`, which is always SFTP. The agent's `settings.json` is the source of truth; `Target == nil` means backups are not set up [V: `internal/agentapi/backup.go`].
- `internal/resticctl` runs restic with a cleared environment and accepts only `sftp://…` URLs matching a strict pattern or an absolute local path [V: `internal/resticctl/resticctl.go` `sftpRepoRe`, `exec`]. The repository is initialised by the first backup run; there is no separate connection test, only the SSH host key fetch [V: `internal/backup/setup.go`].
- The agent has no network. Runs happen in `hostashi-backup.service`, which may use `AF_INET`/`AF_INET6` [V: `packaging/systemd/hostashi-backup.service`].
- restic's S3 backend (0.18.1) [V: `restic options` of the upstream 0.18.1 binary; Debian's 0.18.0 assumed the same, A]:
  - repository `s3:https://<endpoint>/<bucket>/<prefix>`; credentials from `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, region from `-o s3.region` or `AWS_DEFAULT_REGION` [U: restic documentation];
  - `-o s3.bucket-lookup=auto|dns|path`, `-o s3.storage-class=…`, `-o s3.list-objects-v1`;
  - `--cacert <file>` for an own CA, and `--insecure-tls` to skip verification;
  - Glacier/Deep Archive objects need the `s3-restore` feature flag and hours to read back.
- Without credentials in the environment, the S3 library falls back to other sources (`~/.aws/credentials`, the cloud instance metadata service) [U: minio-go credential chain]. Hostashi always sets the two variables, so the fallback is never used.
- Providers people use with restic and an S3 API: AWS S3, Hetzner Object Storage, Backblaze B2, Wasabi, Cloudflare R2, Scaleway, OVHcloud, self-hosted MinIO or Garage [U]. They differ in the endpoint, whether virtual-host style works, the region string, minimum storage durations (Wasabi bills 90 days per object) and request prices [U].
- An access key with write and delete rights can wipe the repository, the same as the SFTP key today. restic's `prune` needs delete rights, so a key cannot be append-only [U]. Bucket versioning or object lock on the provider side keeps deleted objects for a while; restic itself cannot read old versions [U].

## Options

### How many targets

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Still one target per server; its kind is SFTP or S3** | Small change: settings, snapshots, retention, restore and ADR-0074 stay as they are; one repository, one status | No second copy; switching the kind starts a new, empty repository |
| B. Several targets at once (for example SFTP and S3), each its own repository, each run backs up to all | Two independent copies (3-2-1) | Every view (snapshots, restore, deleted sites, overdue warning, status) becomes per target; runs take twice as long; much more UI |
| C. One primary target plus `restic copy` to a second | Second copy with deduplication | Same UI growth as B, plus a copy step that can fail on its own |

B and C are a reasonable later step, as their own ADR, once A works.

### Where the S3 secret lives

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Agent-side file `/etc/hostashi-agent/backup/s3.json` (root, 0600), next to the restic password and the SSH key; the API accepts the secret write-only** | Same place and rules as the existing backup secrets; the web process never keeps it; the backup unit already reads that directory | Not encrypted at rest; protected by file permissions, as the restic password is |
| B. Sealed with the panel's secret key in the panel database, handed to the agent per run | Encrypted at rest | The agent would need the panel key or a call into the web process per run; the run must not depend on the web process |

### Connection test

| Option | Pro | Contra |
|--------|-----|--------|
| **A. A oneshot unit `hostashi-backup-test.service` in the same sandbox as the backup, running `restic cat config`** | Same code path, same credentials, same network as a real run; no new Go dependency; works for SFTP too | One more unit |
| B. S3 call from the web process (an S3 client library) | Instant answer | The web process would need the secret; new dependency; tests a different code path than restic's |
| C. No test; the first run shows errors | Nothing new | Typos in endpoint or key show up only hours later |

## Recommendation

Options **A, A, A** (number of targets decided by Kim, 2026-11-29: A).

1. **Target kind.** `BackupTarget` gets `kind`: `sftp` (the current fields) or `s3`. A settings file without `kind` is SFTP, so existing servers keep working without a migration. The S3 fields are typed and validated on their own, never a free-form URL:
   - `endpoint`: DNS name or IP address as for SFTP, optional `:port`; always HTTPS. `http://` is refused [A: plain HTTP is not needed for any listed provider].
   - `bucket`: 3 to 63 characters, lowercase letters, digits, `-` and `.`, as in the AWS naming rules [U].
   - `prefix`: optional directory inside the bucket, same pattern as the SFTP path, no `..`.
   - `region`: optional, `[a-z0-9-]{1,32}`; passed as `-o s3.region`.
   - `bucketLookup`: `auto` (default), `dns` or `path`; passed as `-o s3.bucket-lookup`.
   - `accessKeyId` (shown in the panel) and `secretAccessKey` (write-only, see 3).
   - No storage class field: restic writes `STANDARD`. Cold classes would break the monthly data check and restores.
2. **Provider presets in the UI only.** The form offers AWS, Hetzner, Backblaze, Wasabi, Cloudflare R2, MinIO and "Other S3". A preset fills in the endpoint pattern, region hint and bucket lookup style and links to that provider's docs; the stored kind is always `s3`. Hints per provider: minimum storage duration (Wasabi), versioning costs, which key permissions are enough.
3. **Secret.** `PUT /api/v1/backups` takes `secretAccessKey`; the agent writes it with the key ID to `s3.json` (root, 0600) and drops it from `settings.json`. `GET` returns `secretSet: true`, never the value. Leaving the field empty keeps the stored secret. `hostashi backup key show` (root only) additionally prints endpoint, bucket, prefix and the key ID, not the secret: the provider's console can issue a new key, the restic password cannot be recovered. The audit log records that the secret changed, not its value.
4. **TLS** (own CA in the first version decided by Kim, 2026-11-29). System CAs by default. An optional own CA (PEM, as for external database servers, ADR-0041) for self-hosted MinIO or Garage, stored next to the secret and passed as `--cacert`. `--insecure-tls` is never used.
5. **resticctl.** The repository check accepts `s3:https://<host>[:port]/<bucket>[/<prefix>]` built from the validated fields, with a pattern as strict as the SFTP one. For S3 the cleared environment gets exactly `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` read from `s3.json`, nothing else (no `HOME`, so no `~/.aws` fallback). No new `os/exec` exception and no new Go dependency.
6. **Connection test** (decided by Kim, 2026-11-29). New agent operation `backup.target.test` starts `hostashi-backup-test.service` (same binary, `hostashi backup test`, same sandbox and timeout of 60 s), which runs `restic cat config` and writes one typed result: `ready` (repository exists, password fits), `empty` (bucket reachable, the first run creates the repository), `auth` (key rejected), `notFound` (bucket missing), `tls`, `network`, `wrongPassword` (a repository exists but the password does not open it). The panel shows a "Test connection" button and runs the test before it saves a new target. For SFTP the same test runs after the host key is pinned. New route `POST /api/v1/backups/test` through `mux.Op`, scope `backups:write`.
7. **Retention, prune and check** stay exactly as in ADR-0008, including keep-hourly, keep-yearly and the monthly data check. Hints in the docs: prune deletes and rewrites objects, so providers with a minimum storage duration bill deleted data for that time; with bucket versioning, old versions keep costing until a lifecycle rule removes them. Hourly runs cost requests [E: one run of a few hundred sites is a few thousand requests; cents per month at listed prices, to be checked with a test run].
8. **Backups of deleted sites (ADR-0074)** are unchanged: they live in the same repository, so listing, restore, delete marks and expiry work the same on S3.
9. **Changing the target.** Switching kind or bucket points restic at a new, empty repository with the same restic password; the old repository stays untouched at the old target. The panel warns that the existing snapshots, including those of deleted sites, are no longer listed, and asks to type the new bucket or host name, shown highlighted and copyable. Moving snapshots between targets (`restic copy`) is not part of this ADR.
10. **CI.** The resticctl and backup tests run against an S3-compatible server in a container (MinIO or Garage, chosen during implementation by license and image availability), with a self-signed CA to cover `--cacert`. Never against a real provider. A manual workflow, like the old Storage Box one, can test against Hetzner Object Storage once Kim provides a test bucket.
11. **Steps** (small PRs): ADR; agentapi types and validation; resticctl S3 support with container tests; connection test unit and operation; API and OpenAPI; UI with presets (screenshots light/dark/phone, EN/DE first); docs page.

## Consequences

- `settings.json` gets `kind` and the S3 fields, `s3.json` and an optional CA file are new in the backup config directory. No panel migration [A: the agent's settings stay the source of truth].
- One new agent operation (`backup.target.test`) and one new systemd unit. No new `os/exec` exception, no new Go dependency.
- The installer needs nothing new: restic from the distribution includes the S3 backend [A: checked on 0.18.1 upstream, to be checked on Debian 0.18.0 and Ubuntu 0.18.1 packages].
- Outbound HTTPS (443 or the endpoint's port) from the server to the provider.
- A compromised root still can delete the backups, as with SFTP. The docs recommend bucket versioning or object lock with a lifecycle rule as provider-side protection [U].
- The docs get an "S3 target" section per provider with the needed key permissions.

## Open questions for Kim

1. ~~One target per server with a kind choice, or several at once?~~ Decided by Kim (2026-11-29): A, one target per server with a kind choice; several targets later as their own ADR.
2. ~~Own CA for self-hosted S3 in the first version?~~ Decided by Kim (2026-11-29): yes, optional (recommendation 4).
3. ~~Connection test as a unit, also for SFTP?~~ Decided by Kim (2026-11-29): yes (recommendation 6).
