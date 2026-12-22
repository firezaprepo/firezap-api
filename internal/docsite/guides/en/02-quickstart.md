# Quick start

From zero to a message sent and received, with `curl`. You need the server running and its
admin key (`FZ_ADMIN_KEY`, set at install). In the examples:

```bash
export API=https://api.example.com
export FZ_ADMIN_KEY=fz_admin_xxx
```

## 1. Create an instance

An instance is one WhatsApp number. Pick an id (3 to 40 lowercase letters, digits or hyphens):

```bash
curl -X POST "$API/instances" \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{"id": "my-number", "name": "Store front desk"}'
```

```json
{
  "instance": { "id": "my-number", "name": "Store front desk", "status": "disconnected", "...": "..." },
  "apiKey": "fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "note": "Save the apiKey now: it is shown only once."
}
```

Save `apiKey`: it is the **instance key**, and the server keeps only its hash. Give it to the
system that uses this number; keep the admin key for administration.

```bash
export INSTANCE_KEY=fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

## 2. Link the number

### By QR code

Start the connection, then read the QR code:

```bash
curl -X POST "$API/instances/my-number/connect" -H "Authorization: Bearer $INSTANCE_KEY"
curl "$API/instances/my-number/qr" -H "Authorization: Bearer $INSTANCE_KEY"
```

```json
{ "status": "qr", "code": "2@AbCdEf...", "expiresAt": "2026-12-22T14:03:30Z", "image": "data:image/png;base64,iVBORw0..." }
```

`image` is a PNG you can put straight in an `<img src>`. On the phone: **WhatsApp > Linked
devices > Link a device**, and scan it. The code changes after `expiresAt`: read the route again.
If `status` is `connecting`, wait a second and ask again.

### Or by pairing code

No camera needed: ask for a code for the number being linked and type it on the phone.

```bash
curl -X POST "$API/instances/my-number/pair" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"phone": "5511900000001"}'
```

```json
{ "code": "ABCD-EFGH", "hint": "On the phone: WhatsApp > Linked devices > Link a device > Link with phone number instead." }
```

### Check the status

```bash
curl "$API/instances/my-number" -H "Authorization: Bearer $INSTANCE_KEY"
```

When `status` is `connected`, `phone` shows the linked number. From now on the instance
reconnects by itself, also after a server restart.

## 3. Set a webhook

Tell the API where to send this number's events:

```bash
curl -X PUT "$API/instances/my-number/webhook" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"url": "https://api.example.com/whatsapp/events"}'
```

```json
{ "url": "https://api.example.com/whatsapp/events", "secretSet": true, "secret": "3f9a0c7e...", "note": "Save the secret now: it is shown only once." }
```

Keep `secret`: every event carries an `X-FireZAP-Signature` header made with it, so your
receiver can tell the request really came from your server. See
[Webhooks and events](04-webhooks-and-events.md).

No receiver yet? Watch the events live instead:

```bash
curl -N "$API/instances/my-number/events" -H "Authorization: Bearer $INSTANCE_KEY"
```

## 4. Send a text

```bash
curl -X POST "$API/instances/my-number/messages/text" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511900000002", "text": "Hello from FireZAP API!"}'
```

```json
{ "id": "3EB0A1B2C3D4E5F60718", "to": "5511900000002@s.whatsapp.net" }
```

`id` is the WhatsApp message id: receipts (`message.status`) refer to it, and so do replies,
reactions, edits and deletions. A `429` answer means a sending limit held the message back and
**nothing was sent**: wait `retryAfter` seconds (see [Sending limits](06-sending-limits.md)).

## 5. Receive a message

When someone writes to the number, your webhook gets a `POST` like this:

```json
{
  "id": "5f1c2a9e8b7d6c5b4a392817",
  "event": "message.received",
  "instance": "my-number",
  "timestamp": "2026-12-22T14:03:11Z",
  "data": {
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
}
```

Answer with any `2xx` status, quickly; do the slow work afterwards. Note that `chat` may be a LID
(not a phone number): use `chatPn` / `senderPn` when you key conversations by phone.

To reply in the same chat, send to `chat` (or `chatPn`), optionally quoting the message:

```bash
curl -X POST "$API/instances/my-number/messages/text" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "100000000000001@lid", "text": "Yes, from 9 to 1!", "replyTo": {"messageId": "3EB0A1B2C3D4E5F60718", "text": "Hi! Are you open on Saturday?"}}'
```

## Where to go next

- Media, contact cards, reactions, edits and deletions: **Messages** in the API reference.
- Groups, communities and channels: their sections in the API reference.
- One receiver for every number on the server: the global webhook, in
  [Webhooks and events](04-webhooks-and-events.md).
- Using the API from an AI assistant: [MCP](07-mcp.md).
