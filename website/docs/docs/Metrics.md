---
tags:
  - Server admin
  - Monitoring
  - API
---

# Metrics

**For:** admins.
{ .hs-for }

Hostashi can serve its numbers in the Prometheus text format at `/metrics`, for a monitoring system that you run yourself ([ADR-0022](https://github.com/maki-it/hostashi/blob/main/docs/adr/0022-metrics-and-tracing.md)). It shows how the panel and its agent are doing, when certificates end, and how much CPU, memory, disk and traffic each site uses. The panel's own graphs on the [dashboard](Services-and-dashboard.md) and the [site usage](Site-usage.md) pages do not need it.

The endpoint is off after the install. While it is off, `/metrics` answers `404`.

## Switch it on

Open **System** in the Server part of the menu, open the tab **Panel**, go to the card **Metrics** and switch on **Serve /metrics**. The card then shows the address to scrape and what a scraper needs.

![The Metrics card on the System page](images/system-metrics.png)

Only admins see the card. The switch takes effect at once, without a restart, and works the same for both ways of scraping below. Scripts can read and change it with `GET` and `PUT /api/v1/settings/metrics` (`{"enabled": true}`), but only with a browser session, not with an API token.

The change is written to the [audit log](Audit-log.md) as `settings.metrics`.

## Scrape over HTTPS with a token

This is the way for a monitoring server on another host.

1. As an admin, create an [API token](API-tokens.md) with only the scope `metrics:read` (in the **Server** group). Give it a name such as `prometheus` and a lifetime that suits you.
2. Scrape `https://PANEL/metrics`, where `PANEL` is the address you open the panel at, with its port if it has one. Send the token as `Authorization: Bearer TOKEN`.

What the endpoint checks:

- Only an API token opens it. A browser session does not, so being logged in to the panel is not enough.
- The token needs the scope `metrics:read`, and its owner must be an admin. A token of a manager or a user gets `403`.
- Without a token the answer is `401` with `WWW-Authenticate: Bearer`.
- The [token IP allowlist](API-tokens.md) and the panel allowlist apply as for every other API call.

Hostashi publishes `hostashi_metrics_token_expiry_timestamp_seconds`, the earliest end of an active token with `metrics:read`, so you can alert before the scraper loses access. The token list in the panel marks tokens that end soon as well.

## Scrape on the server without a token

A scraper on the same server, such as a local Prometheus or an agent of your monitoring system, can use a separate listener that needs no token.

1. Add the address to `/etc/hostashi/hostashi.env`:

    ```sh
    HOSTASHI_METRICS_LISTEN=127.0.0.1:9471
    ```

2. Restart the panel: `systemctl restart hostashi`.
3. Scrape `http://127.0.0.1:9471/metrics`.

The address must be a loopback IP address with a port, such as `127.0.0.1:9471` or `[::1]:9471`. Host names such as `localhost` and other addresses are refused, and the panel does not start. The listener serves only `GET /metrics`, and it too answers `404` while metrics are switched off.

<div class="admonition warning" markdown>
<p class="admonition-title">Every local user can read it</p>

The listener has no token, so every process on the server can read it, including the sites' PHP code and their SSH and SFTP accounts. Metrics hold no passwords or domains, but they do show the system names of all sites and how busy each one is. On a server with site users you do not trust, leave `HOSTASHI_METRICS_LISTEN` empty and scrape with a token instead, also from the server itself.
</div>

## Prometheus example

With a token, from another host. Save the token in a file that only Prometheus can read:

```yaml
scrape_configs:
  - job_name: hostashi
    scheme: https
    metrics_path: /metrics
    scrape_interval: 60s
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/hostashi.token
    static_configs:
      - targets: ["panel.example.com"]
```

On the server itself, with the local listener:

```yaml
scrape_configs:
  - job_name: hostashi
    scrape_interval: 60s
    static_configs:
      - targets: ["127.0.0.1:9471"]
```

Hostashi keeps a scrape result for 15 seconds and serves it again to every scrape in that time, so a shorter interval brings no fresher numbers. The per-site numbers come from the agent with a time limit of 5 seconds each, so set `scrape_timeout` to at least 10 seconds (the Prometheus default is 10).

Monitoring systems that cannot scrape a Prometheus endpoint themselves can usually read the numbers from a Prometheus server instead. Checkmk, for example, has an integration that queries a Prometheus server; this has not been tested with Hostashi. For Checkmk's states and alerts, the [Checkmk local check](Checkmk.md) is simpler.

## What is in it

All Hostashi series start with `hostashi_`. Labels only take values from fixed lists in the code or the sites' system names: never a domain, a user name, an IP address or a path. Each site is labelled with its system name in `site`, the name you see in the site's address in the panel.

### Panel

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hostashi_http_requests_total` | counter | `route`, `code` | Requests to the panel. `route` is the API route pattern, such as `GET /api/v1/sites/{name}`, or `ui` for the web interface and `unmatched` for an API path without a route. `code` is the status class: `2xx`, `4xx` and so on. |
| `hostashi_http_request_duration_seconds` | histogram | `route` | How long the panel took to answer. |
| `hostashi_auth_failures_total` | counter | `kind` | Failed logins and rejected API tokens. `kind` is `password`, `totp`, `passkey` or `token`. |
| `hostashi_auth_throttled_total` | counter | `kind` | Login and token attempts the rate limit refused, with the same `kind`. |
| `hostashi_metrics_token_expiry_timestamp_seconds` | gauge | | Earliest end of an active token with `metrics:read`, as Unix time. Missing when no such token ends. |

### Agent and web server

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hostashi_agent_ops_total` | counter | `op`, `result` | Calls of the panel to the root agent. `op` is the operation, such as `web.apply`. `result` is `ok`, an error code (`bad_request`, `invalid_argument`, `unknown_operation`, `not_found`, `conflict`, `failed_precondition`, `internal`), `unavailable` when the agent could not be reached, or `error`. |
| `hostashi_agent_op_duration_seconds` | histogram | `op` | How long agent calls took. |
| `hostashi_web_apply_total` | counter | `result` | Web server configurations sent to the agent, `ok` or `error`. |
| `hostashi_web_generation` | gauge | | Number of the web server configuration the agent last accepted; `0` until the first one after the panel started. |
| `hostashi_agent_snapshot_up` | gauge | | `1` if the agent answered the last request for the per-site status below, else `0`. |
| `hostashi_agent_site_usage_up` | gauge | | `1` if the agent answered the last request for the sites' usage below, else `0`. |

When the agent does not answer, the series that come from it are missing from that scrape, and the matching `_up` series is `0`. Alert on `_up`, not on missing series.

### Certificates

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hostashi_tls_cert_not_after_timestamp_seconds` | gauge | `site`, `cert` | End of a live certificate, as Unix time. For a site, `site` and `cert` are its system name. The panel's own certificate has an empty `site` and `cert="_panel"`. |

### Sites: status

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hostashi_site_php_up` | gauge | `site`, `php_version` | `1` if the site's PHP-FPM runs. Only for sites with PHP. |
| `hostashi_site_php_memory_bytes` | gauge | `site`, `php_version` | Memory of the site's PHP-FPM. |
| `hostashi_site_disk_used_bytes` | gauge | `site` | Disk space of the site's home directory at the last measurement. Hostashi measures about every 15 minutes, so the value lags. |
| `hostashi_site_disk_measured_timestamp_seconds` | gauge | `site` | When the disk space was measured, as Unix time. Missing until the first measurement. |
| `hostashi_site_object_cache_up` | gauge | `site` | `1` if the site's [object cache](Object-cache.md) runs. Only for sites with a cache. |
| `hostashi_site_object_cache_memory_bytes` | gauge | `site` | Memory of the site's object cache. |
| `hostashi_site_object_cache_max_bytes` | gauge | `site` | The size set for the site's object cache. |

### Sites: usage

These are the same numbers as on the [site usage](Site-usage.md) pages. The counters start again from zero when a site's control group is created anew or the agent restarts; Prometheus' `rate()` and `increase()` handle that as a counter reset.

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hostashi_site_cpu_seconds_total` | counter | `site` | CPU time of the site's processes, including its SSH and SFTP sessions. |
| `hostashi_site_memory_bytes` | gauge | `site` | Memory the site's processes use, without the file cache. |
| `hostashi_site_tasks` | gauge | `site` | Processes and threads of the site. |
| `hostashi_site_io_bytes_total` | counter | `site`, `direction` | Bytes the site's processes read from (`read`) and wrote to (`write`) disk. |
| `hostashi_site_http_bytes_total` | counter | `site`, `direction` | Web traffic of the site: `in` from visitors, `out` from nginx. |
| `hostashi_site_http_requests_total` | counter | `site` | Requests nginx answered for the site. |

### Go and process

The standard `go_*` and `process_*` series of the Prometheus Go client describe the panel process itself: memory, goroutines, open files, CPU time and start time. They do not cover the agent or the sites.

## Example alerts

```yaml
groups:
  - name: hostashi
    rules:
      - alert: HostashiAgentDown
        expr: hostashi_agent_snapshot_up == 0
        for: 5m
      - alert: HostashiCertificateEndsSoon
        expr: hostashi_tls_cert_not_after_timestamp_seconds - time() < 14 * 86400
      - alert: HostashiSitePHPDown
        expr: hostashi_site_php_up == 0
        for: 5m
      - alert: HostashiMetricsTokenEndsSoon
        expr: hostashi_metrics_token_expiry_timestamp_seconds - time() < 14 * 86400
```

Hostashi renews certificates about 30 days before they end, so a certificate with less than 14 days left means renewal has failed.

## Security

- Metrics are off until an admin switches them on, and only admins' tokens can read them.
- A token with only `metrics:read` can read nothing else. Do not give the monitoring token other scopes.
- Use a separate token for each scraper, so you can revoke one without the others.
- The numbers contain no secrets, domains, user names or IP addresses, but the system names of all sites and their load. Treat them as internal.
- Prefer the token over the local listener on servers with site users you do not trust.
