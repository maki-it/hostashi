# ADR drafts

Full drafts for the decisions that need the project owner's input. The overview table and the German summaries live in [`../07-decisions.md`](../07-decisions.md).

| ADR | Topic | Status |
|-----|-------|--------|
| [0002](0002-license.md) | Project license | Accepted |
| [0003](0003-language-and-stack.md) | Language and stack | Accepted |
| [0005](0005-web-server.md) | Web server | Accepted |
| [0008](0008-backups-with-restic.md) | Backups with restic | Accepted |
| [0010](0010-target-audience-and-v1-scope.md) | Target audience and v1 scope | Accepted |
| [0013](0013-business-model-and-governance.md) | Business model and governance | Accepted |
| [0015](0015-per-site-resource-limits.md) | Per-site resource limits | Accepted |
| [0016](0016-per-site-storage-location.md) | Per-site storage location (storage pools) | Accepted |
| [0017](0017-cloudpanel-import-and-presets.md) | CloudPanel import as migration, and Hostashi presets | Accepted |
| [0018](0018-public-rest-api.md) | Public REST API design | Accepted |
| [0019](0019-php-package-source-and-versions.md) | PHP package source and multiple PHP versions | Accepted |
| [0020](0020-nginx-package-source-and-brotli.md) | nginx package source and brotli | Accepted |
| [0021](0021-brute-force-and-intrusion-protection.md) | Brute-force and intrusion protection | Accepted |
| [0022](0022-metrics-and-tracing.md) | Metrics, logs and tracing | Accepted |
| [0023](0023-panel-https.md) | HTTPS for the panel | Accepted |
| [0024](0024-mariadb-databases-per-site.md) | MariaDB databases per site | Accepted |
| [0025](0025-database-import-export.md) | Database import and export | Accepted |
| [0026](0026-cloudpanel-migration-transfer.md) | Data transfer for the CloudPanel migration | Accepted |
| [0027](0027-maintenance-and-parking-pages.md) | Maintenance and parking pages | Accepted |
| [0028](0028-cron-jobs-per-site.md) | Cron jobs per site | Accepted |
| [0029](0029-custom-nginx-snippets.md) | Custom nginx snippets per site | Accepted |
| [0030](0030-loading-dumps-with-definers.md) | Loading imported dumps with definers | Accepted |
| [0031](0031-dns-cut-over-per-site.md) | DNS cut-over per site in the CloudPanel migration | Accepted |
| [0032](0032-ssh-and-sftp-per-site.md) | SSH and SFTP access per site | Accepted |
| [0033](0033-system-hardening-baseline.md) | System hardening baseline before v1 | Accepted |
| [0034](0034-firewall-rules-in-panel.md) | Firewall rules in the panel | Accepted |
| [0035](0035-users-and-roles.md) | Users and roles | Accepted |
| [0036](0036-php-versions-from-the-panel.md) | Installing PHP versions from the panel | Accepted |
| [0037](0037-panel-ui-redesign.md) | Panel UI redesign: layout, look and themes | Accepted |
| [0038](0038-web-database-tool.md) | Web database tool with short-lived access | Accepted |
| [0039](0039-certificate-management.md) | Certificate management: own certificates, renew and delete | Accepted |
| [0040](0040-file-manager.md) | File manager in the panel | Accepted |
| [0041](0041-external-database-servers.md) | External database servers | Accepted (Addendum 1 too) |
| [0042](0042-panel-on-port-443.md) | Panel on port 443 under its own host name | Accepted |
| [0043](0043-user-documentation.md) | User documentation in the GitHub wiki | Superseded by 0079 |
| [0044](0044-outgoing-email.md) | Outgoing email through an SMTP relay | Accepted |
| [0045](0045-object-cache-per-site.md) | Object cache (Valkey) per site | Accepted |
| [0046](0046-page-cache-per-site.md) | Page cache (nginx FastCGI cache) per site | Accepted |
| [0047](0047-status-page-for-disabled-sites.md) | Status page for disabled sites | Accepted |
| [0049](0049-php-settings-per-site.md) | PHP settings per site | Accepted |
| [0050](0050-signed-releases-and-apt-updates.md) | Signed releases, install and updates through apt | Accepted |
| [0051](0051-external-postgresql-servers.md) | External PostgreSQL servers | Accepted |
| [0052](0052-service-management-and-server-dashboard.md) | Service management and server dashboard | Accepted |
| [0053](0053-site-logs-in-the-panel.md) | Site logs in the panel | Accepted |
| [0054](0054-site-types-nodejs-proxy-redirect.md) | Site types Node.js, reverse proxy and redirect | Accepted (Addenda 1–4 too) |
| [0055](0055-service-outage-notifications.md) | Email notifications for service outages | Accepted |
| [0056](0056-security-headers-per-site.md) | Security headers per site | Accepted |
| [0057](0057-database-size-and-connection-limits.md) | Database size and connection limits per site | Accepted |
| [0058](0058-openapi-spec-and-cli-parity.md) | OpenAPI specification and CLI parity | Accepted |
| [0059](0059-real-client-ip-behind-proxies.md) | Real client IP behind CDNs and proxies | Accepted |
| [0060](0060-time-zone-hostname-and-reboot.md) | Time zone, hostname and reboot from the panel | Accepted |
| [0061](0061-site-type-python.md) | Site type Python | Accepted |
| [0062](0062-git-deploy-per-site.md) | Git deploy per site | Accepted (Addendum 1 too) |
| [0063](0063-resource-usage-per-site.md) | Resource usage per site | Accepted |
| [0064](0064-optional-malware-scan.md) | Optional malware scan per site | Accepted |
| [0065](0065-www-redirect-per-site.md) | www/non-www redirect per site | Accepted |
| [0066](0066-basic-auth-and-ip-rules-per-site.md) | Password protection and IP rules per site | Accepted |
| [0067](0067-reset-site-permissions.md) | Reset the file permissions of a site | Accepted |
| [0068](0068-change-the-domain-of-a-site.md) | Change the domain of a site | Accepted |
| [0069](0069-application-profiles-and-wordpress-install.md) | Application profiles (vhost templates) and WordPress quick install | Accepted |
| [0070](0070-staging-and-cloning-a-site.md) | Staging and cloning a site | Accepted |
| [0071](0071-panel-ui-in-english-and-german.md) | Panel UI in English and German | Accepted |
| [0072](0072-rename-a-site.md) | Rename a site | Accepted |
| [0073](0073-mcp-server.md) | MCP server for AI assistants | Accepted |
| [0074](0074-backups-of-deleted-sites.md) | Backups of deleted sites | Accepted |
| [0075](0075-wildcard-domains-for-proxy-and-redirect-sites.md) | Wildcard domains for reverse proxy and redirect sites | Accepted |
| [0076](0076-dns-01-certificates-via-dns-provider-apis.md) | DNS-01 certificates via DNS provider APIs | Accepted |
| [0077](0077-automatic-security-updates-for-pinned-runtimes.md) | Automatic security updates for pinned runtimes | Accepted |
| [0078](0078-fail2ban-bans-in-the-panel.md) | fail2ban bans in the panel | Accepted |
| [0079](0079-website-and-docs-with-zensical.md) | Website and documentation with Zensical, self-hosted on Hostashi | Accepted |
| [0080](0080-wordpress-management-after-install.md) | WordPress management after the install | Accepted |
| [0081](0081-s3-object-storage-as-backup-target.md) | S3-compatible object storage as a backup target | Accepted |
| [0082](0082-moving-a-site-between-storage-pools.md) | Moving a site between storage pools | Accepted |
| [0083](0083-checkmk-local-check.md) | Checkmk local check from hostashi doctor | Accepted |
| [0084](0084-excluding-a-site-from-backups.md) | Excluding a site from backups | Accepted |
| [0085](0085-php-pools-on-demand.md) | Starting PHP pools on demand | Accepted |
| [0086](0086-snippets-for-reverse-proxy-sites.md) | Custom nginx snippets for reverse proxy sites | Accepted |
| [0088](0088-agency-role.md) | An agency role between user and manager | Accepted (Addendum 1 too) |
| [0090](0090-opcache-in-the-memory-breakdown.md) | OPcache in the memory breakdown of a site | Accepted |
| [0091](0091-counting-installations-from-apt-requests.md) | Counting Hostashi installations from apt requests | Accepted |
| [0092](0092-block-page-for-web-jails.md) | A page for addresses blocked by the web jails | Rejected |
| [0093](0093-documentation-in-german.md) | The documentation and website in German | Accepted |
| [0094](0094-migrating-an-instance-to-a-new-server.md) | Migrating a whole Hostashi instance to a new server | Accepted |
| [0096](0096-memory-per-php-request.md) | Memory per PHP request | Accepted |
| [0097](0097-php-mail-per-site.md) | PHP `mail()` per site, delivered directly from the server | Accepted |
| [0098](0098-configurable-site-disk-warnings.md) | Configurable site disk warnings | Accepted |
| [0099](0099-notes-per-site.md) | Notes per site | Accepted |
| [0100](0100-bulk-actions-in-lists.md) | Bulk actions in lists | Accepted |
| [0102](0102-typo3-tab.md) | TYPO3 tab: version, caches and scheduler | Accepted |
| [0103](0103-wordpress-integrity.md) | Virus scan for WordPress: originals and PHP in uploads | Accepted |
| [0104](0104-branding-of-the-panel.md) | Branding of the panel | Proposed |

Only the project owner sets a status to `Accepted`.

## Evidence tags

Every non-trivial claim carries one tag so that facts, guesses and numbers stay separable:

- **[V] Verified**: read in this repository or checked against a source during drafting.
- **[A] Assumption**: plausible, but not checked. Needs confirmation by the owner or a spike.
- **[E] Estimate**: a number or duration without a data basis. Recalibrate after Phase 0.
- **[U] Unverified general knowledge**: stated from memory (licenses, third-party projects, legal mechanics). No web or legal check was done. Verify before relying on it.

Nothing here is legal advice. License, trademark and contract questions should be reviewed by a lawyer before publication.

## Decision order and dependencies

```text
Q1 purpose ──► ADR-0013 business model ──► ADR-0002 license (and CLA vs DCO)
Q5 scope   ──► ADR-0010 audience
Q2 team    ──► ADR-0003 stack
```

Recommended order: ADR-0013 and ADR-0010 first, then ADR-0002, then ADR-0003. The stack decision is independent of the license, so it can run in parallel once the team's skills are known.
