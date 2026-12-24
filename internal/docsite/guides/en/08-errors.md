# Errors

Every error answers with a JSON body and an HTTP status that says what kind of problem it is:

```json
{ "error": "instance is not connected", "code": "not_connected" }
```

Decide what to do by the **`code`** (the stable name of the error, listed below) or the **status**.
The message is in English, meant for developers and logs: show or log it, but do not compare it,
since it may be reworded in any version. Unknown routes and methods answer the same way.

A `429` (and `labels_syncing`) also carries `retryAfter`; Meta's errors also carry `metaCode`:

```json
{ "error": "the sending limit of this instance was reached", "code": "rate_limited", "retryAfter": 12 }
```

## Error codes

`code` names the error. The list is part of the API contract: new codes may be added, but a code
is never renamed or given another meaning. If you meet a code you do not know, act on the HTTP
status.

| Code | Status | Meaning |
|---|---|---|
| `invalid_request` | 400 | The request cannot work; the message says which field. |
| `message_not_remembered` | 400 | Edit, delete or react by `messageId` alone, but this number did not send that message in the last days: send `chat` too. |
| `call_not_remembered` | 400 | Reject by `callId` alone, but that call did not ring in the last minutes: send `from` too. |
| `unauthorized` | 401 | Missing or wrong key, or the key of another instance. |
| `key_scope` | 403 | A [limited key](03-authentication.md) on a route or chat it may not reach. |
| `photo_hidden` | 403 | The profile photo is hidden from this number. |
| `whatsapp_refused` | 400, 403, 409 | WhatsApp refused the action (usually: admin required). |
| `instance_not_found` | 404 | The instance does not exist. |
| `group_not_found` | 404 | The group does not exist, or this number is not in it. |
| `label_not_found` · `key_not_found` · `not_opted_out` · `no_photo` | 404 | The label, the limited key, the opt-out or the photo does not exist. |
| `not_found` | 404 | No such route, or WhatsApp did not find it. |
| `method_not_allowed` | 405 | The route does not answer this method (see the `Allow` header). |
| `not_connected` | 409 | The instance is not connected. |
| `already_linked` | 409 | The instance is already linked (on `pair`). |
| `instance_exists` | 409 | An instance with this id already exists. |
| `opted_out` | 409 | The contact is on the [opt-out list](14-opt-out-and-send-log.md): nothing was sent. |
| `cloud_unsupported` · `cloud_only` | 409 | Not available in [Cloud API](13-cloud-api.md) mode · only in Cloud API mode. |
| `cloud_locked` | 409 | The Cloud API secrets cannot be decrypted with this server's `FZ_DATA_KEY`: send them again. |
| `send_log_off` | 409 | The send log is off (`SEND_LOG_DAYS=0`). |
| `labels_syncing` | 409 | The labels are still being read from WhatsApp: retry after `retryAfter`. |
| `too_many_keys` | 409 | The instance already has 20 limited keys. |
| `media_gone` · `invite_revoked` | 410 | The media or the invite link is gone. |
| `too_large` | 413 | The body or the file is too large. |
| `not_on_whatsapp` | 422 | The phone number has no WhatsApp account. |
| `outside_window` | 422 | Outside the 24-hour window (Cloud API): only a template can be delivered. |
| `rate_limited` | 429 | Held back by the [sending limits](06-sending-limits.md): nothing was sent. |
| `whatsapp_rate_limited` | 429 | WhatsApp or Meta is rate limiting this number. |
| `too_many_streams` · `too_many_wrong_keys` | 429 | Too many event streams · too many wrong keys from this address. |
| `meta_token_invalid` | 502 | Meta refused the access token or its permissions. |
| `meta_error` | 400, 409, 422, 502 | Meta refused the request: see `metaCode`. |
| `send_failed` | 502 | WhatsApp did not accept the message. |
| `internal` · `busy` · `timeout` | 500 · 503 · 504 | Unexpected error · busy with large files · timed out. |

`forbidden`, `conflict`, `gone` and `unprocessable` are the codes of a status that has no more
specific one.

## Status codes

| Status | Meaning | What to do |
|---|---|---|
| `400 Bad Request` | The request cannot work: invalid JSON, an unknown field, a missing or invalid value (recipient, media type, emoji, group id, message reference, mentions…), or a request larger than the sending limits allow at all. | Fix the request; the message says which field. Do not retry as is. |
| `401 Unauthorized` | Missing key, wrong key, or the key of another instance. | Check the `Authorization` header and which key the route accepts. |
| `403 Forbidden` | WhatsApp refused: this number is not allowed to do it (usually: not a group admin); a profile photo hidden by privacy settings; a [limited key](03-authentication.md) on a route or chat it may not reach; or an MCP request from another origin. | Do not retry; check permissions or use a key with more access. |
| `404 Not Found` | The instance does not exist; a group not found (or the number is not in it); no profile photo. | Check the id. |
| `405 Method Not Allowed` | The route does not answer this method, for example `GET /mcp`. | Use the method in the `Allow` header (`POST /mcp`). |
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
