# Configuration

Every setting comes from environment variables (the `.env` file in a Docker install), so the same
binary runs anywhere. Invalid values stop the server at start with a message that names the
variable.

## Required

| Variable | Description |
|---|---|
| `FZ_ADMIN_KEY` | The admin key: dashboard and admin routes. At least 24 characters; use a long random value. |
| `DATABASE_URL` | PostgreSQL connection string (sessions, instances, outbox). |

## Server

| Variable | Default | Description |
|---|---|---|
| `HTTP_PORT` | `8080` | Port of the API, the dashboard and this page. Put it behind HTTPS. |
| `PANEL_URL` | — | Address of the dashboard. A request to its host that opens `/` goes to the dashboard (it is also always at `/dashboard/`). |
| `PUBLIC_URL` | — | Public address of the API, as clients reach it (for example behind a proxy). `GET /` reports it with the docs address, and the dashboard uses it for the API address and the MCP settings it shows. Without it, the address the browser is on. |
| `DEFAULT_LANGUAGE` | `en` | Dashboard language: `en` or `pt-BR`. |
| `DEVICE_NAME` | `FireZAP` | Name the phone shows under Linked devices (up to 50 characters). Sent when a number is linked: numbers already linked keep their old name until linked again. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `DB_CONNECT_TIMEOUT_SECONDS` | `120` | How long the server keeps trying to reach the database when it starts (1 to 3600). After a reboot the database may come up after the API. |
| `DB_MAX_CONNS` | `40` | Database connections the server keeps open (4 to 1000). Keep it below PostgreSQL's `max_connections` (100 by default), minus what other programs use. |
| `TZ` | `UTC` | Time zone of the day used by the daily limits (for example `America/Sao_Paulo`). |

## Media

| Variable | Default | Description |
|---|---|---|
| `MEDIA_MAX_MB` | `16` | Largest file sent or downloaded, in MB (1 to 100). Files are held in memory while sent. |
| `MEDIA_MEMORY_MB` | `512` | Memory that requests carrying files may hold at once, in MB (64 to 65536). Each holds about twice its body, a download the largest file; past it, they wait for each other (up to a minute, then `503`). Small images barely count. |

## Webhooks

| Variable | Default | Description |
|---|---|---|
| `WEBHOOK_TIMEOUT` | `10` | Seconds a receiver has to answer (1 to 120). Longer counts as a failure. |
| `WEBHOOK_FAILED_RETENTION_HOURS` | `72` | How long events that could not be delivered are kept to be sent again (0 to 720; `0` = drop them). |
| `WEBHOOK_ALLOW_PRIVATE` | `false` | Allow webhooks and media URLs to loopback and private networks (same host or Docker network). Keep `false` if other people can set webhooks; link-local and cloud metadata stay blocked. |

## Sending limits

See [Sending limits](06-sending-limits.md) for how they work.

| Variable | Default | Description |
|---|---|---|
| `SEND_MIN_INTERVAL_MS` | `1000` | Minimum time between two messages of the same instance (0 to 60000). |
| `SEND_MAX_PER_MINUTE` | `30` | Most messages per instance in any 60 seconds (0 to 1000; `0` = no limit). |
| `SEND_MAX_PER_HOUR` | `600` | Most messages per instance in any 60 minutes (0 to 100000; `0` = no limit). |
| `SEND_QUEUE_MAX` | `50` | Most send requests waiting per instance (1 to 10000); more get `429`. |
| `SEND_DAILY_SCHEDULE` | empty | Most messages per day by days since the number was linked, e.g. `20,40,80,160,320,640,1000`. Empty = no daily limit. |
| `SEND_NEW_CHAT_SCHEDULE` | empty | Same, counting only first messages to private chats the number never talked to, e.g. `5,10,20,40,60,80,100`. Empty = no limit. |
| `SEND_PAUSE_AFTER_FAILURES` | `5` | Failed sends in a row that pause the instance's sending (0 to 1000; `0` = never). |
| `SEND_PAUSE_MINUTES` | `15` | How long that pause lasts (1 to 1440). |
| `SEND_LOG_DAYS` | `30` | Days the send log keeps (0 to 365; `0` = no log). See [Opt-out and send log](14-opt-out-and-send-log.md). |

Schedules accept up to 366 values; each must be a positive number and never smaller than the one
before it.

## Monitoring with Prometheus

`GET /metrics` (admin key) answers the server's state in the Prometheus text format:

| Metric | Labels | Meaning |
|---|---|---|
| `firezap_build_info` | `version` | Version of the running server (always 1). |
| `firezap_database_up` | | 1 when the database answers. |
| `firezap_instances` | `status` | Instances by connection status. |
| `firezap_instance_connected` | `instance` | 1 when the instance is linked and online. |
| `firezap_instance_sent_last_hour` | `instance` | Messages sent in the last 60 minutes. |
| `firezap_instance_sent_today` | `instance` | Messages sent today. |
| `firezap_instance_send_queue` | `instance` | Send requests waiting for their turn. |
| `firezap_instance_sending_paused` | `instance` | 1 while sending is paused after failures. |
| `firezap_webhook_events` | `instance`, `state` | Webhook events `pending` or `failed`, per instance. |
| `firezap_global_webhook_events` | `state` | Global webhook events `pending` or `failed`. |
| `firezap_events_total` | `event` | Events emitted since the server started (counter). |
| `firezap_event_stream_viewers` | | Open live event streams. |

Instances appear by id only: no message content and no phone numbers. A minimal scrape config:

```yaml
scrape_configs:
  - job_name: firezap-api
    scheme: https
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/firezap_admin_key
    static_configs:
      - targets: ["api.example.com"]
```

Useful alerts: `firezap_instance_connected == 0` for a few minutes (a number dropped or was
unlinked), `firezap_webhook_events{state="failed"} > 0` (a receiver is refusing events),
`firezap_database_up == 0`.

## Health check

`GET /health` answers `{"status": "ok"}` without a key while the HTTP server runs: use it for
container and load balancer checks.

> Never commit your `.env` file. Use a long random `FZ_ADMIN_KEY` and serve everything over HTTPS.
