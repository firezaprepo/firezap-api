# Authentication

Every request (except `GET /`, `GET /health` and this documentation) carries a key in the
`Authorization` header:

```
Authorization: Bearer <key>
```

Keys never go in the URL: URLs end up in proxy and server logs.

## Three kinds of key

| Key | Where it comes from | What it can do |
|---|---|---|
| **Admin key** | The `FZ_ADMIN_KEY` environment variable (at least 24 characters) | Everything: create and delete instances, new instance keys, the global webhook, every instance's routes, the event monitor of all instances, the dashboard. |
| **Instance key** (`fzk_…`) | Returned once by `POST /instances` (or by a key rotation) | Only the routes of **its** instance: `/instances/{id}/…` with its own id. |
| **Limited key** (`fzk_…`) | Returned once by `POST /instances/{id}/keys` | Part of the routes of one instance: read only, or read and send; optionally only some chats. See [Limited keys](#limited-keys). |

Each route in the API reference shows which key it accepts:

- **Admin key**: administration (`POST /instances`, `GET /instances`, `DELETE /instances/{id}`,
  `POST /instances/{id}/key`), the global webhook (`/webhook…`) and `GET /events`.
- **Admin or instance key**: every `/instances/{id}/…` route. The instance key must belong to the
  instance in the path. Routes marked **Limited keys: read** or **Limited keys: send** also
  accept a limited key of that instance.
- **Admin or any instance key**: `POST /mcp` (the key decides what the tools can reach, see
  [MCP](07-mcp.md)).

Give each system the key of the number it uses, and keep the admin key on the server and with
the people who administer it. An instance key that leaks exposes one number, not all of them.

## Limited keys

A limited key is an extra key of one instance with less power than the instance key. Make one for
each integration or AI agent: if it leaks, it can do less, and revoking it does not touch the
others.

```bash
curl -X POST https://api.example.com/instances/my-number/keys \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Website chat", "access": "send", "chats": ["5511900000001"]}'
```

```json
{
  "key": { "id": "k_3f9a0c7e1b2d", "instance": "my-number", "name": "Website chat", "access": "send", "chats": ["5511900000001"], "createdAt": "2026-12-22T12:00:00Z", "lastUsedAt": null },
  "apiKey": "fzk_zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
  "note": "Save the apiKey now: it is shown only once."
}
```

| Access | What the key can do |
|---|---|
| `read` | Read the instance (`GET /instances/{id}`), its groups and communities, profile photos, invite link info, channels, the number's own profile, how a chat is organized, the blocklist and the privacy settings; check numbers; download media; watch the live events. |
| `send` | Everything `read` does, plus send text, media, contact cards, locations and polls, react, edit, delete, "typing…", mark as read, and archive, pin, mute or mark a chat as unread. |

Whatever the access, a limited key **never** connects or unlinks the number, changes the webhook
or the settings, changes groups (create, rename, members, invite links), rejects calls, deletes chats,
blocks people, changes the privacy settings, manages keys, or reads or changes the opt-out list and the send log. Those need the instance key or the admin key.

**Only some chats.** With `chats` (up to 100 phone numbers or group JIDs), the key only reaches
those chats:

- a send, reaction, edit, deletion, typing or read receipt to another chat answers `403`;
- `contacts/check` only accepts numbers in the list;
- `GET /instances/{id}/groups` and the groups of a community list only the allowed groups, and a
  group route about another group answers `403`;
- `GET /instances/{id}/labels` counts, for each label, only the key's chats;
- the live events of other chats are left out of the stream (events that name no chat, like
  connection changes, still arrive);
- `GET /instances/{id}/newsletters` is refused, because it cannot be narrowed to some chats.

Phone numbers match in any format and with or without the Brazilian ninth digit. Without `chats`,
the key reaches every chat.

**Expiry.** `expiresAt` (RFC 3339, at most 10 years ahead) makes the key stop working by itself:
from then on it answers `401` like an unknown key. Give one to a contractor or a test and forget
about revoking it. Without `expiresAt` the key never expires.

```json
{ "name": "Campaign agency", "access": "send", "expiresAt": "2027-03-31T23:59:59Z" }
```

Up to 20 limited keys per instance, expired ones included until revoked. `GET /instances/{id}/keys`
lists them (never the key itself, with the last time each was used and `expiresAt`) and
`DELETE /instances/{id}/keys/{keyId}` revokes one at once. The dashboard has the same actions on the
instance page, under **Limited keys**. Deleting the instance deletes its keys; rotating the instance
key keeps them, unless you ask otherwise (below).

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

The previous key stops working at once. Limited keys keep working. **After a leak**, revoke them in
the same step: whoever held the old key may have created limited keys of their own.

```bash
curl -X POST https://api.example.com/instances/my-number/key \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" \
  -H "Content-Type: application/json" -d '{"revokeKeys": true}'
```

The answer then carries `revokedKeys`, how many were revoked. The webhook secret is not changed:
set a new one with `PUT /instances/{id}/webhook` too. The dashboard has the same action on the
instance page, with a box for revoking the limited keys.

The admin key is changed by setting a new `FZ_ADMIN_KEY` and restarting the server.

## Errors

| Status | Answer | When |
|---|---|---|
| `401` | `{"error": "invalid or missing admin key", "code": "unauthorized"}` | An admin route without the admin key. |
| `401` | `{"error": "missing API key", "code": "unauthorized"}` | No `Authorization: Bearer` header. |
| `401` | `{"error": "invalid API key for this instance", "code": "unauthorized"}` | Unknown key, or the key of **another** instance. |
| `403` | `{"error": "this key can only read", "code": "key_scope"}` (or `… read and send messages`) | A limited key on a route that needs more access. |
| `403` | `{"error": "this key cannot reach this chat", "code": "key_scope"}` | A limited key on a chat that is not in its `chats`. |
| `429` | `{"error": "too many wrong API keys from this address: try again in 15 minutes", "code": "too_many_wrong_keys"}` | The address sent 10 wrong keys within 10 minutes (below). |

**Wrong keys.** An address that sends 10 wrong keys within 10 minutes is answered `429`, with
`Retry-After`, for 15 minutes, without the key being checked. An address that used a right key in
the last 24 hours is never blocked, so the server of an integration keeps working even when a
forgotten script beside it still sends an old key. Behind the installer's proxy (Caddy, or nginx
with `$proxy_add_x_forwarded_for`) the address is the client's, read from the last entry of
`X-Forwarded-For`; IPv6 addresses count by their /64. Instance keys are long random values that
cannot be guessed; this protects mostly the admin key, which a person chooses.

The answer is the same for an unknown key and for another instance's key, so a key holder cannot
find out which other instances exist. For the same reason, an instance key on an id that does not
exist gets `401`, not `404`.

`POST /mcp` also answers `403` when the request carries an `Origin` header for a different host
(protection against DNS rebinding from a browser).

## Webhook secrets are not keys

The secret of a webhook (instance or global) signs the events the server **sends** to you
(`X-FireZAP-Signature`). It does not authenticate requests to the API. See
[Webhooks and events](04-webhooks-and-events.md).
