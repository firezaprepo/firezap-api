# Errors

Every error answers with a JSON body and an HTTP status that says what kind of problem it is:

```json
{ "error": "instance is not connected" }
```

The message is in English, meant for developers and logs. Decide what to do by the **status**; show
or log the message.

The one exception is a `429` (sending limits, or WhatsApp rate limiting a group action), which also carries `retryAfter`:

```json
{ "error": "the sending limit of this instance was reached", "retryAfter": 12 }
```

## Status codes

| Status | Meaning | What to do |
|---|---|---|
| `400 Bad Request` | The request cannot work: invalid JSON, an unknown field, a missing or invalid value (recipient, media type, emoji, group id, message reference, mentions…), or a request larger than the sending limits allow at all. | Fix the request; the message says which field. Do not retry as is. |
| `401 Unauthorized` | Missing key, wrong key, or the key of another instance. | Check the `Authorization` header and which key the route accepts. |
| `403 Forbidden` | WhatsApp refused: this number is not allowed to do it (usually: not a group admin); a profile photo hidden by privacy settings; a [limited key](03-authentication.md) on a route or chat it may not reach; or an MCP request from another origin. | Do not retry; check permissions or use a key with more access. |
| `404 Not Found` | The instance does not exist; a group not found (or the number is not in it); no profile photo. | Check the id. |
| `405 Method Not Allowed` | `GET /mcp`. | Use `POST /mcp`. |
| `409 Conflict` | The instance is not connected; the instance is already linked (on `pair`); an instance with this id already exists; WhatsApp reported a conflict with the current state; the contact is on the opt-out list (nothing was sent); the send log is off (`SEND_LOG_DAYS=0`). | Connect or link the instance first, or pick another id. |
| `410 Gone` | The media is no longer on WhatsApp's servers; the invite link was revoked. | Not recoverable: the file or link is gone. |
| `413 Payload Too Large` | The request body is larger than 1 MB, or the file is larger than `MEDIA_MAX_MB`. | Send a smaller file. |
| `422 Unprocessable Entity` | The phone number is not on WhatsApp (checked with and without the Brazilian ninth digit). | Remove it from your list. Repeated ones pause sending (see [Sending limits](06-sending-limits.md)). |
| `429 Too Many Requests` | A sending limit held the request back (queue full, pace, daily limit, pause after failures) — **nothing was sent**. Also when WhatsApp itself rate limits a group action (then `retryAfter` is 60). | Wait `Retry-After` seconds (header) / `retryAfter` (body), then send again. |
| `429 Too Many Requests` (other) | 10 wrong keys from the address within 10 minutes (blocked for 15, see [Authentication](03-authentication.md)); or the key already has 10 open event streams (200 on the server). | Fix the key and wait `Retry-After`; close an event stream. |
| `500 Internal Server Error` | Unexpected error. The details go to the server log, not to the answer. | Retry later; check the server log. |
| `502 Bad Gateway` | WhatsApp did not accept the message (`WhatsApp did not accept the message: …`). | It may or may not have arrived; check before resending. Repeated ones pause sending. |
| `503 Service Unavailable` | The server is busy with large files (`MEDIA_MEMORY_MB` in use) and the request waited a minute. Nothing was done. | Retry after `Retry-After`. |
| `504 Gateway Timeout` | The operation timed out (WhatsApp did not answer in time). | Retry later. |

## Errors that are not errors

- **Per-item results.** Some routes succeed (`200`) and report per item: group participant changes
  (`error` on each participant, for example `403` when someone's privacy settings do not allow
  being added) and community link/unlink (`ok` and `error` per group). Check each item.
- **`exists: false`** in `contacts/check` is an answer, not an error.
- **`marked: 0`** in `chats/read` means there was nothing to mark.
- **MCP** reports route errors inside a successful JSON-RPC answer, as a tool result with
  `isError: true` (see [MCP](07-mcp.md)).

## Retrying safely

- `429` from the sending limits: always safe to retry after the given time.
- `502` and `504` on a send: the message may have reached WhatsApp. If duplicates matter, check
  for a `message.status` or ask the user before sending again.
- Webhook deliveries are retried by the server; your receiver does not need to do anything except
  answer `2xx` (see [Webhooks and events](04-webhooks-and-events.md)).
