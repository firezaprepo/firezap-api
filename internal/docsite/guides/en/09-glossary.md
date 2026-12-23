# Glossary

**Instance** — One WhatsApp number connected to the server. It has an id you choose (`my-number`), its own key,
webhook, settings, send queue and limits. One server runs many instances.

**Admin key** — The server-wide key, from `FZ_ADMIN_KEY`. Manages instances and the global webhook, and works on
every instance route.

**Instance key** — The key of one instance (`fzk_…`), shown once at creation or rotation. Works only on that
instance's routes.

**Linked device** — How the API connects: as one of the "Linked devices" of the phone, like WhatsApp Web. The phone
shows it under the name set in `DEVICE_NAME`.

**QR code** — One way to link a number: scan the code from `GET /instances/{id}/qr` on the phone. The code
changes after a short time.

**Pairing code** — The other way to link: an 8-character code from `POST /instances/{id}/pair` that you type on the
phone (Link with phone number instead). No camera needed.

**JID** — A WhatsApp address: `user@server`. `5511900000001@s.whatsapp.net` is a person by phone number,
`…@lid` a person by LID, `…@g.us` a group, `…@newsletter` a channel, `status@broadcast` the
Status feed.

**PN (phone number JID)** — The `…@s.whatsapp.net` form of a person, which contains their phone number. Fields ending in `Pn`
(`senderPn`, `chatPn`, `callerPn`, `ownerPn`, `participantPn`) carry it when it is known.

**LID** — A WhatsApp id for a person that is **not** their phone number (`100000000000001@lid`). WhatsApp
uses it more and more, especially in groups and for people who are not in the contacts. The API
fills the `…Pn` fields whenever WhatsApp tells it the matching phone number.

**Ninth digit** — Brazilian mobile numbers gained a ninth digit, but many WhatsApp accounts still use the
eight-digit form. The API tries both and sends to the one that exists.

**Message id** — WhatsApp's id of a message (`3EB0A1B2C3D4E5F60718`). Returned by every send and carried by
`message.received`; used by receipts, replies, reactions, edits and deletions.

**Chat** — A conversation: a private chat with a person, a group, a channel, or the Status feed. `chatType`
in `message.received` says which.

**Webhook** — A URL of yours that receives the events by HTTP `POST`. There is one per instance, plus the
global webhook.

**Global webhook** — One URL, set with the admin key, that receives the events of every instance.

**Event** — Something that happened to a number (`message.received`, `message.status`, `connection.update`,
`group.update`, `call.update`, `send.paused`, `label.update`, `label.chat`, `label.message`, `template.status`, `optout.update`, `poll.vote`, `chat.update`, `blocklist.update`, `privacy.update`), delivered in a common envelope.

**Envelope** — The JSON around every event: `id`, `event`, `instance`, `timestamp`, `data`.

**Signature** — The `X-FireZAP-Signature` header: an HMAC-SHA256 of the body with the webhook's secret, so your
receiver can check the request came from your server.

**Outbox** — The table where events wait until their webhook accepts them. It makes delivery survive restarts
and receiver outages, and holds the failed events for a manual retry.

**At least once** — The delivery guarantee: every event arrives, but some may arrive twice. Deduplicate by `id`.

**Failed event** — An event that ran out of delivery attempts. Kept for `WEBHOOK_FAILED_RETENTION_HOURS` to be sent
again or discarded.

**Event monitor** — The live stream of events (Server-Sent Events) at `GET /instances/{id}/events` and `GET /events`.

**Send queue** — Each instance's line of outgoing actions: one at a time, in order, within the sending limits.

**Sending limits** — The pace (interval, per minute, per hour), the optional daily allowances and the pause after
failures that protect a number's reputation.

**Breaker / pause after failures** — Sending stops for a while after several failed sends in a row (`send.paused`).

**Group** — A WhatsApp group (`…@g.us`). Changes need this number to be an admin, as on the phone.

**Community** — A WhatsApp community: a parent that groups related groups, with an announcement group where only
admins post. Communities also have `…@g.us` ids.

**Announcement group** — The default group of a community, created with it, where only admins send messages.

**Announce / locked** — Group settings: `announce` = only admins send messages; `locked` = only admins edit the group
info.

**Invite link** — `https://chat.whatsapp.com/<code>`: joins a group. Can be previewed, revoked and reset.

**Channel / newsletter** — A WhatsApp Channel (`…@newsletter`), a one-way broadcast. "Newsletter" is its technical name.
Owners and admins can post to it.

**Status** — WhatsApp's 24-hour stories. Status posts arrive as `message.received` with `chatType: status`.

**Push name** — The name a person set in their own WhatsApp (`pushName`). Not the name in your contacts.

**Presence** — The "typing…" or "recording audio…" indicator in a chat.

**Receipt** — The confirmation that a message was delivered, read or played (`message.status`).

**Revoke** — Deleting a message for everyone. Arrives as `type: revoke` with the deleted message's id in
`target`.

**MCP** — Model Context Protocol, the standard AI assistants use to call tools. The API's MCP server is at
`POST /mcp`.
