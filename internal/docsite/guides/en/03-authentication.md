# Authentication

Every request (except `GET /`, `GET /health` and this documentation) carries a key in the
`Authorization` header:

```
Authorization: Bearer <key>
```

Keys never go in the URL: URLs end up in proxy and server logs.

## Two kinds of key

| Key | Where it comes from | What it can do |
|---|---|---|
| **Admin key** | The `FZ_ADMIN_KEY` environment variable (at least 24 characters) | Everything: create and delete instances, new instance keys, the global webhook, every instance's routes, the event monitor of all instances, the dashboard. |
| **Instance key** (`fzk_…`) | Returned once by `POST /instances` (or by a key rotation) | Only the routes of **its** instance: `/instances/{id}/…` with its own id. |

Each route in the API reference shows which key it accepts:

- **Admin key**: administration (`POST /instances`, `GET /instances`, `DELETE /instances/{id}`,
  `POST /instances/{id}/key`), the global webhook (`/webhook…`) and `GET /events`.
- **Admin or instance key**: every `/instances/{id}/…` route. The instance key must belong to the
  instance in the path.
- **Admin or any instance key**: `POST /mcp` (the key decides what the tools can reach, see
  [MCP](07-mcp.md)).

Give each system the key of the number it uses, and keep the admin key on the server and with
the people who administer it. An instance key that leaks exposes one number, not all of them.

## The key is shown once

The server stores only a SHA-256 hash of each instance key, so a copy of the database does not
give working keys. The consequence: the key is in the answer of `POST /instances` and **nowhere
else**. If it is lost, make a new one.

## Rotating an instance key

```bash
curl -X POST https://api.example.com/instances/my-number/key \
  -H "Authorization: Bearer $FZ_ADMIN_KEY"
```

```json
{ "apiKey": "fzk_yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy", "note": "Save the apiKey now: it is shown only once. The previous key no longer works." }
```

The previous key stops working at once. The dashboard has the same action on the instance page.

The admin key is changed by setting a new `FZ_ADMIN_KEY` and restarting the server.

## Errors

| Status | Answer | When |
|---|---|---|
| `401` | `{"error": "invalid or missing admin key"}` | An admin route without the admin key. |
| `401` | `{"error": "missing API key"}` | No `Authorization: Bearer` header. |
| `401` | `{"error": "invalid API key for this instance"}` | Unknown key, or the key of **another** instance. |

The answer is the same for an unknown key and for another instance's key, so a key holder cannot
find out which other instances exist. For the same reason, an instance key on an id that does not
exist gets `401`, not `404`.

`POST /mcp` also answers `403` when the request carries an `Origin` header for a different host
(protection against DNS rebinding from a browser).

## Webhook secrets are not keys

The secret of a webhook (instance or global) signs the events the server **sends** to you
(`X-FireZAP-Signature`). It does not authenticate requests to the API. See
[Webhooks and events](04-webhooks-and-events.md).
