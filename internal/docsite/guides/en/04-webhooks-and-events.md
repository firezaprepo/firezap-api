# Webhooks and events

Everything that happens to a number (a message arrives, a receipt, the connection drops, a group
changes, a call rings) becomes an **event**. Events go to:

- the **instance webhook**: a URL set per instance, with `PUT /instances/{id}/webhook`;
- the **global webhook**: one URL that receives the events of every instance, set with the admin
  key (`PUT /webhook`);
- the **event monitor**: a live stream, even without any webhook (see [Event monitor](05-event-monitor.md)).

The same event goes to all three, with the same body and the same `id`.

## The envelope

Every event is a JSON `POST` with this envelope:

```json
{
  "id": "5f1c2a9e8b7d6c5b4a392817",
  "event": "message.received",
  "instance": "my-number",
  "timestamp": "2026-12-22T14:03:11Z",
  "data": { "...": "depends on the event" }
}
```

| Field | Meaning |
|---|---|
| `id` | Unique per event. A repeated delivery has the same `id`: use it to drop duplicates. |
| `event` | The event name (below). |
| `instance` | The instance the event belongs to (essential for the global webhook). |
| `timestamp` | When the server emitted the event, UTC. |
| `data` | The payload, different for each event. |

Request headers: `Content-Type: application/json`, `User-Agent: FireZAP-API-Webhook/1` and
`X-FireZAP-Signature` (below).

## Events

| Event | When |
|---|---|
| `connection.update` | The connection status changed, or the QR flow ended without linking. |
| `message.received` | A message in any chat of the number, including messages typed on the phone. |
| `message.status` | A message sent by the number was delivered, read or played. |
| `group.update` | A group's name, description, settings or members changed, or the number joined a group. |
| `call.update` | A call rang, was accepted, rejected or ended. |
| `send.paused` | Sending was paused after failed sends in a row. |
| `label.update` | A WhatsApp Business label was created, renamed, recolored or deleted. |
| `label.chat` | A chat got or lost a label. |
| `label.message` | A message got or lost a label. |
| `template.status` | Cloud API mode: Meta approved, rejected or paused a template. |
| `poll.vote` | Someone voted on a poll, changed their vote or took it back. |
| `chat.update` | A chat was archived, pinned, muted, marked as read or unread, cleared or deleted. |
| `blocklist.update` | Someone was blocked or unblocked on the phone or another device. |
| `privacy.update` | Privacy settings changed on the phone or another device. |
| `optout.update` | A contact joined the opt-out list (sent a stop word, or was added by request) or left it. |

The full schema of each `data` is under **Webhook events** in the menu. A summary:

### connection.update

```json
{ "status": "connected" }
```

`status` is `disconnected`, `connecting`, `qr` (a new QR code is ready), `connected` or
`logged_out` (the number was unlinked: link it again). `reason` comes when the QR flow ended
without a scan (for example `timeout`). A linked number that drops reconnects by itself: expect
`disconnected` followed by `connected`.

### message.received

```json
{
  "id": "3EB0A1B2C3D4E5F60718",
  "chat": "100000000000001@lid",
  "sender": "100000000000001@lid",
  "senderPn": "5511900000002@s.whatsapp.net",
  "chatPn": "5511900000002@s.whatsapp.net",
  "fromMe": false,
  "isGroup": false,
  "chatType": "private",
  "pushName": "Maria",
  "timestamp": "2026-12-22T14:03:10Z",
  "type": "text",
  "text": "Hi! Are you open on Saturday?"
}
```

- `chat` and `sender` come as WhatsApp sends them, often a **LID** (`…@lid`), which is not a phone
  number. `senderPn` and, in private chats, `chatPn` carry the phone-number JID when it is known.
- `fromMe: true` for messages sent by the number, through the API or typed on the phone.
- `chatType`: `private`, `group`, `status` (WhatsApp Status), `broadcast` or `newsletter` (a
  Channel). Filter out what you do not handle: you probably do not want to open a conversation
  for someone's Status.
- `type`: `text`, `image`, `video`, `audio`, `document`, `sticker`, `location`, `contact`,
  `contacts`, `poll`, `event`, `group_invite`, `reaction`, `revoke`, `edit` or `other`.
- `text`: the text or caption; for `edit`, the new text; for `reaction`, the emoji (empty when the
  reaction was removed); for location, contact, poll, event and group invite, its name.
- `target`: for `revoke` (deleted for everyone), `edit` and `reaction`, the id of the affected
  message.
- `media`: for image, video, audio, document and sticker. Send this object back to
  `POST /instances/{id}/media/download` to get the file. `media.ptt` marks a voice note and
  `media.videoNote` a round video. WhatsApp keeps media for a limited time: download what you need
  when it arrives.
- `contacts` (`contact`, `contacts`): a list of `{name, vcard}`; the numbers are in the vCard's
  `TEL` lines. `location`: `latitude`, `longitude`, `name`, `address`, `url`, and `live: true` for
  a live location (only its starting point is delivered). `poll`: `name`, `options`, `selectable`
  (each vote arrives as a `poll.vote` event).
- `replyTo`: when the message answers an earlier one, its `id` and `participant`.
- `rawType`: for `other`, the WhatsApp field name, so nothing arrives silently.

### message.status

```json
{ "ids": ["3EB0A1B2C3D4E5F60718"], "chat": "100000000000001@lid", "status": "read", "timestamp": "2026-12-22T14:05:00Z", "chatPn": "5511900000002@s.whatsapp.net" }
```

`status` is `delivered`, `read` or `played` (a voice note or video was played). One receipt may
cover several `ids`. In a group each member sends their own receipt, identified by `participant`
and `participantPn`. Read receipts only arrive from people who have them turned on.

The same receipt may arrive more than once, each with its own event `id`: WhatsApp sends one for
each device of the person (phone, WhatsApp Web, desktop). Treat `status` as a state that only moves
forward (`delivered` → `read` → `played`) and keep the furthest one you have seen.

### group.update

Only the fields that changed are present:

```json
{ "chat": "120363000000000001@g.us", "sender": "100000000000009@lid", "senderPn": "5511900000001@s.whatsapp.net", "join": ["100000000000001@lid"] }
```

Possible fields: `name`, `description`, `announce`, `locked`, `join`, `leave`, `promote`,
`demote`, `joinReason`, `inviteReset: true` (the link was revoked; the new link is not sent) and
`joined: true` (this number joined or was added to the group).

### call.update

```json
{ "callId": "A1B2C3D4E5F60718293A4B5C6D7E8F90", "status": "offer", "from": "100000000000001@lid", "caller": "100000000000001@lid", "callerPn": "5511900000002@s.whatsapp.net", "timestamp": "2026-12-22T14:03:10Z", "video": false }
```

`status` is `offer` (ringing), `accept`, `reject` or `terminate` (`reason` when WhatsApp tells
it). `group` is set for group calls. The API cannot answer calls. Decline one with
`POST /instances/{id}/calls/reject` (`callId` and `from`), or all of them with the
`rejectCalls` setting; then the event carries `autoRejected: true`.

### send.paused

```json
{ "failures": 5, "until": "2026-12-22T14:20:00Z", "lastError": "this number is not on WhatsApp: +5511900000099 (checked with and without the ninth digit)" }
```

See [Sending limits](06-sending-limits.md).

### label.update, label.chat, label.message

```json
{ "labelId": "5", "name": "VIP", "color": 7, "deleted": false }
{ "labelId": "5", "chat": "123456789012345@lid", "chatPn": "5511900000001@s.whatsapp.net", "labeled": true }
{ "labelId": "5", "chat": "5511900000001@s.whatsapp.net", "messageId": "3EB0C767D26A1D8E2F9B", "labeled": true }
```

See [Labels](12-labels.md).

### optout.update

```json
{ "chat": "5511900000001@s.whatsapp.net", "chatPn": "5511900000001@s.whatsapp.net", "optedOut": true, "source": "keyword", "word": "parar" }
```

`source` is `keyword` (the contact sent `word`) or `api`. See [Opt-out and send log](14-opt-out-and-send-log.md).

### poll.vote

```json
{ "pollId": "3EB0A1B2C3D4E5F60718", "name": "Which day suits you?", "chat": "120363000000000001@g.us", "voter": "100000000000002@lid", "voterPn": "5511900000002@s.whatsapp.net", "fromMe": false, "selected": ["Wednesday"] }
```

A new vote replaces the voter's earlier one; `selected: []` means the vote was taken back. For a poll the API does not know, `selectedHashes` replaces the names. See [Locations, polls, status and profile](15-location-polls-status-profile.md).

### chat.update

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "pinned": true, "timestamp": "2026-12-23T15:10:00Z" }
```

Carries the field that changed: `archived`, `pinned`, `muted` (with `mutedUntil` for a timed mute), `unread`, `cleared` or `deleted`. Changes made through the API arrive too. See [Chats, blocking and privacy](16-chats-blocking-privacy.md).

### blocklist.update

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "blocked": true }
```

One event per person. When WhatsApp only says the list changed, the API reads it and compares it with the last one it saw; `reload: true` (and no chat) comes only when it had none to compare with: read `GET /instances/{id}/blocklist` again.

### privacy.update

```json
{ "changed": ["lastSeen"], "settings": { "lastSeen": "contacts", "online": "all", "profilePhoto": "all", "about": "all", "readReceipts": "all", "groupAdd": "all", "callAdd": "all" } }
```

## Verifying the signature

When a webhook has a secret (it always does once a URL is set: one is generated if you do not
send it), every request carries:

```
X-FireZAP-Signature: sha256=<hex HMAC-SHA256 of the raw body, keyed with the secret>
```

Compute the HMAC over the **raw request body, byte for byte**, before any JSON parsing, and
compare in constant time.

Node.js (Express):

```js
const crypto = require("crypto");
const express = require("express");
const app = express();

app.post("/whatsapp/events", express.raw({ type: "application/json" }), (req, res) => {
  const expected = "sha256=" + crypto.createHmac("sha256", process.env.FIREZAP_SECRET).update(req.body).digest("hex");
  const got = req.get("X-FireZAP-Signature") || "";
  if (got.length !== expected.length || !crypto.timingSafeEqual(Buffer.from(got), Buffer.from(expected))) {
    return res.sendStatus(401);
  }
  const event = JSON.parse(req.body);
  res.sendStatus(200);       // answer first...
  handle(event);             // ...then do the work
});
```

PHP:

```php
$body = file_get_contents('php://input');
$expected = 'sha256=' . hash_hmac('sha256', $body, getenv('FIREZAP_SECRET'));
$got = $_SERVER['HTTP_X_FIREZAP_SIGNATURE'] ?? '';
if (!hash_equals($expected, $got)) {
    http_response_code(401);
    exit;
}
$event = json_decode($body, true);
http_response_code(200);
```

Python (Flask):

```python
import hashlib, hmac, os
from flask import Flask, request, abort

app = Flask(__name__)

@app.post("/whatsapp/events")
def events():
    body = request.get_data()
    expected = "sha256=" + hmac.new(os.environ["FIREZAP_SECRET"].encode(), body, hashlib.sha256).hexdigest()
    if not hmac.compare_digest(expected, request.headers.get("X-FireZAP-Signature", "")):
        abort(401)
    event = request.get_json()
    return "", 200
```

The global webhook signs with **its own** secret, not with the instance secrets.

## Delivery: at least once

Every event is written to an **outbox** in the database before it is sent and removed when your
server answers `2xx`. Anything else (another status, a timeout after `WEBHOOK_TIMEOUT` seconds,
a connection error) is a failure, and the event is tried again after:

| Attempt | Wait before it |
|---|---|
| 1st | sent at once |
| 2nd | 5 s |
| 3rd | 30 s |
| 4th | 2 min |
| 5th | 10 min |
| 6th | 30 min |
| 7th | 1 h |

About 1 h 40 min in all, enough for a receiver to come back from a deploy or a short outage. A
restart of the API in the middle loses nothing: the outbox is in the database.

**A receiver that is down does not hold the others.** Each webhook has its own lane: at most four
deliveries at once (sixteen for the global webhook). When a receiver times out, refuses the
connection or answers `5xx`, `429` or `408`, its lane pauses for as long as the next retry wait
(up to 5 minutes), then tries one event at a time until the receiver answers again; the events of
the other instances keep flowing meanwhile. Another `4xx` is an answer about that one event and
does not pause the lane. While a lane is paused its events wait without being tried; those older
than all the retry waits together (about 1 h 40 min) become failed events, as below.

What this means for your receiver:

- **Deduplicate by `id`.** Delivery is *at least once*: an event whose answer was lost (a crash
  at the wrong moment, a timeout after you processed it) is sent again with the same `id`.
- **Do not rely on order.** Up to four deliveries to your webhook run in parallel, and a retried event arrives
  after newer ones. Use `timestamp` and the message ids to order things.
- **Answer fast.** Acknowledge with `2xx` and do the slow work afterwards; a receiver that takes
  longer than `WEBHOOK_TIMEOUT` (10 s by default) counts as a failure even if it finishes.
- Retries go to the webhook URL configured **now**, so fixing a wrong URL is enough.
- Removing the webhook drops the events still waiting for it.

If the database is unavailable at the moment of an event, the server sends it straight from memory
with three quick retries (2 s, 10 s, 30 s); such an event is lost if the process stops meanwhile.

## Failed events

An event that runs out of attempts is kept as **failed** for `WEBHOOK_FAILED_RETENTION_HOURS` (72
by default; `0` drops it at once). Its body stays on the server; the list shows what it was:

```bash
curl "https://api.example.com/instances/my-number/webhook/failures?limit=100" -H "Authorization: Bearer $INSTANCE_KEY"
```

```json
{ "failures": [ { "id": 42, "eventId": "5f1c2a9e8b7d6c5b4a392817", "event": "message.received", "attempts": 7, "lastError": "unexpected status 503", "createdAt": "2026-12-22T10:00:00Z", "failedAt": "2026-12-22T11:41:00Z" } ] }
```

Once the receiver is fixed, send them again (a fresh set of attempts) or drop them. Without a body,
the action applies to every failed event; with `{"ids": [...]}` (up to 500), only those:

```bash
curl -X POST "https://api.example.com/instances/my-number/webhook/failures/retry" -H "Authorization: Bearer $INSTANCE_KEY"
curl -X POST "https://api.example.com/instances/my-number/webhook/failures/discard" -H "Authorization: Bearer $INSTANCE_KEY" \
  -H "Content-Type: application/json" -d '{"ids": [42]}'
```

`GET /instances/{id}` shows the counters in `webhook.pending` and `webhook.failed`, and the
dashboard has the same actions.

## The global webhook

For a platform that hosts many numbers, one receiver for everything is simpler than one webhook per
instance. The global webhook receives the events of **every** instance, in addition to each
instance's own webhook. Admin key only:

```bash
curl -X PUT https://api.example.com/webhook \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" -H "Content-Type: application/json" \
  -d '{"url": "https://api.example.com/whatsapp/all-events"}'
```

```json
{ "url": "https://api.example.com/whatsapp/all-events", "secretSet": true, "secret": "9b8a7c6d...", "note": "Save the secret now: it is shown only once." }
```

- Same envelope; read `instance` to know which number the event belongs to.
- Signed with the global secret (generated and shown once when you do not send one; a secret you
  send is never echoed back).
- Its own outbox, retries and failed events: `GET /webhook/failures`,
  `POST /webhook/failures/retry`, `POST /webhook/failures/discard`, same rules as above.
- `GET /webhook` shows the URL, whether a secret is set, and the `pending` and `failed` counts.
- An empty `url` turns it off and clears the secret.
- When an instance is deleted, its events still waiting for the global webhook are dropped too.

An event delivered to both webhooks carries the **same `id`** in both. If both point to the same
system, deduplicate by `id` across them.

## Address rules

The webhook URL (and every media URL the server downloads) must be `http` or `https`, without a
user name or password, and must not resolve to loopback, private, link-local, carrier-grade NAT,
documentation, benchmarking or reserved addresses. For NAT64 (`64:ff9b::/96`) and 6to4
(`2002::/16`) addresses, the IPv4 address inside is what is checked. Without this, anyone who can set a webhook could make the server call into its
own network. The check runs when the URL is saved **and** again on every connection, so a DNS
change later does not get around it.

If the receiver runs on the same host or Docker network and every instance is yours, set
`WEBHOOK_ALLOW_PRIVATE=true`. Link-local addresses (including the cloud metadata service at
`169.254.169.254`) stay blocked even then.
