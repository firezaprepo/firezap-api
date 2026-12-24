<div align="center">

# FireZAP API

**Open-source WhatsApp API with a built-in dashboard — instances, groups, webhooks and more.**

**English** · [Português (Brasil)](README.pt-BR.md) · [Documentation](https://firezaprepo.github.io/firezap-api/)

![release](https://img.shields.io/github/v/release/firezaprepo/firezap-api)
![license](https://img.shields.io/badge/license-Apache%202.0-blue)
![go](https://img.shields.io/github/go-mod/go-version/firezaprepo/firezap-api)

</div>

> [!NOTE]
> **Before v1.0.** Every feature below is released and in production use. Until v1.0, a new minor
> version (0.x) may still change a route or a field, so read the [changelog](CHANGELOG.md) before
> upgrading, and pin the version you tested with `--version X.Y.Z` (see the [roadmap](#roadmap)).
> What stays stable from v1.0 on is in [Versions and compatibility](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/en/18-versions-and-compatibility.md).

---

## Table of contents

- [What is FireZAP API](#what-is-firezap-api)
- [Features](#features)
- [Architecture](#architecture)
- [Quick start](#quick-start)
- [Configuration](#configuration)
- [API overview](#api-overview)
- [Webhooks](#webhooks)
- [Global webhook and live events](#global-webhook-and-live-events)
- [Media](#media)
- [Reactions](#reactions)
- [Replies, edits and deletes](#replies-edits-and-deletes)
- [Groups](#groups)
- [Communities and channels](#communities-and-channels)
- [Chats, contacts and calls](#chats-contacts-and-calls)
- [Sending limits](#sending-limits)
- [Dashboard](#dashboard)
- [AI agents (MCP)](#ai-agents-mcp)
- [Responsible use](#responsible-use)
- [Roadmap](#roadmap)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

---

## What is FireZAP API

FireZAP API is a self-hosted HTTP API to connect WhatsApp numbers to your own systems: CRMs,
chatbots, help desks, e-commerce and automations. You run it on your own server (VPS), keep your
data with you, and manage everything from a web dashboard.

It is built and maintained by the team behind [FireZAP](https://firezap.com.br) and released to
the community for free, under the Apache 2.0 license.

**Two connection modes, one API:**

| Mode | How it connects | Best for |
|---|---|---|
| **Web (QR code / pairing code)** | Multi-device protocol, like WhatsApp Web, powered by [whatsmeow](https://github.com/tulir/whatsmeow) | Getting started quickly, small and medium volumes |
| **Cloud API (official)** | Meta's official WhatsApp Business Platform | Guaranteed stability, high volume, compliance |

Your code talks to the same endpoints in both modes — switching a number from one mode to the other
does not require rewriting your integration.

## Features

Available in the latest release. Most of it works in both connection modes; what the Cloud API
mode does not offer is listed in its [guide](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/en/13-cloud-api.md#what-is-not-available).

**Instances**
- Unlimited instances (one per WhatsApp number), each fully isolated — a failure in one never affects the others
- Connect with QR code or pairing code (phone number)
- Session stored in the database: survives restarts without scanning the QR code again
- Automatic reconnection and health monitoring, with alerts when an instance drops

**Messages**
- Text, images, video, documents, audio (including voice notes) and stickers
- Reactions, replies (quoted messages), edit and delete
- Contact cards (vCard), locations and polls (votes arrive as events), "typing…" and "recording audio…", mark chats as read
- Mention group members — everyone, or a list — in text and media
- Edit and delete your own recent messages by id alone
- Delivery and read receipts
- Per-instance send queue with configurable rate limits

**Groups**
- Create groups, update name, description and picture
- Add, remove, promote and demote participants
- Invite links: create, revoke and join
- Read group metadata and participant lists, preview an invite link without joining
- Communities (create, list and link groups) and Channels (list, post text and media)

**Profile and status**
- Read and change the number's name, about text and photo (and the business details in Cloud API mode)
- Post text, image and video statuses (24-hour stories) and delete them

**Chats, blocking and privacy**
- Archive, pin, mute (forever or for some hours), mark as unread and delete chats, with events when it is done on the phone
- Block and unblock people, and list who is blocked
- Read and change the privacy settings (last seen, online, photo, about, read receipts, groups, calls)

**Contacts and calls**
- Profile photos of contacts, groups and channels
- Incoming call events, reject calls by request or automatically, with an optional message

**WhatsApp Business labels**
- List, create, rename, recolor and delete labels; label chats and messages; changes made on the phone arrive as events

**Cloud API (official) mode**
- Use a number of Meta's official platform behind the same routes and events: text, media, reactions, read receipts, media download
- Send and manage templates (list, submit, edit, delete, review events), reply buttons and lists
- The 24-hour window checked before sending; Meta's errors translated to HTTP status codes

**Consent and records**
- Opt-out list: contacts who send a stop word (or are added by request) are never messaged again; the API refuses with `409`
- Send log of every message sent (who, when, what kind, delivered/read/failed), without the content

**Integrations**
- Webhooks for every event, with signature verification and an outbox: nothing is lost when the server restarts or the receiver is down, and events that give up can be sent again
- A global webhook that receives the events of every instance, and a live event monitor (Server-Sent Events) that works even without a webhook
- REST API with an OpenAPI 3.1 specification and a documentation page served by the API itself at `/docs/`
- MCP server at `/mcp`: AI agents (Claude, ChatGPT, Cursor…) use the API as tools
- API keys per instance and a global admin key, plus limited keys (read only or send, optionally only some chats, optionally expiring)

**Security**
- Cloud API access token and app secret encrypted in the database (`FZ_DATA_KEY`)
- Webhook and media URLs that point to private networks are refused (unless `WEBHOOK_ALLOW_PRIVATE` is on)
- Addresses that keep sending wrong keys are blocked for a while

**Dashboard**
- Web dashboard to manage instances, scan QR codes, view logs and configure webhooks
- Available in **English** and **Portuguese (Brazil)**

## Architecture

```
┌──────────────┐     REST + API key      ┌───────────────────────────────┐
│ Your system  │ ──────────────────────▶ │          FireZAP API          │
│ (CRM, bot…)  │ ◀────────────────────── │  ┌─────────┐   ┌───────────┐  │
└──────────────┘        Webhooks         │  │ Queue   │   │ Dashboard │  │
                                         │  └────┬────┘   └───────────┘  │
                                         │       ▼                       │
                                         │  ┌──────────────────────────┐ │
                                         │  │ Providers                │ │
                                         │  │  • Web (whatsmeow)       │ │
                                         │  │  • Cloud API (Meta)      │ │
                                         │  └──────────────────────────┘ │
                                         └───────────────┬───────────────┘
                                                         ▼
                                                   PostgreSQL
                                       (sessions, instances, message log)
```

- **Language:** Go — low memory per instance and a single binary
- **Database:** PostgreSQL
- **Media:** local disk or any S3-compatible storage
- **Deploy:** Docker image and `docker compose`

## Quick start

### One-command install

**Supported systems:** Ubuntu 22.04, 24.04 and 26.04 LTS; Debian 12 and 13 — amd64 or arm64.
A clean VPS with 1 vCPU and 1 GB of RAM is enough to start.

```bash
curl -fsSL https://raw.githubusercontent.com/firezaprepo/firezap-api/main/install.sh -o install.sh
sudo bash install.sh
```

The installer sets up **everything** and leaves it ready in the browser: Docker (official
repository), PostgreSQL, the API with its web dashboard (published image
`ghcr.io/firezaprepo/firezap-api` — nothing is compiled on the server) and HTTPS. It ends with
the dashboard link and the admin key to sign in.

- **With a domain** (recommended): point one A record — e.g. `api.example.com` — to the server
  before installing; Caddy gets the Let's Encrypt certificate by itself. The dashboard is at
  `https://api.example.com/dashboard/` (`--panel-domain` adds a second address for it).
- **Without a domain**: press Enter at the address question (or `--no-domain`) and the server's
  IP is used with a self-signed certificate — the browser warns once. Run the installer again
  with `--domain` later.
- **On a server that already has a web server** on ports 80/443 (nginx, Apache, aaPanel,
  cPanel…), the installer offers `--behind-proxy`: the API stays on `127.0.0.1:8080` and it
  prints the lines to add to your site.

Messages are in Portuguese when the system is (or with `--lang pt-BR`). Without questions:

```bash
sudo bash install.sh --domain api.example.com --email you@example.com --lang en --yes
```

Update later with `sudo bash /opt/firezap-api/install.sh --update --version X.Y.Z` (keys and data
are kept). `--dry-run` checks everything and shows what would be done without changing anything.
Before updating, and every day, back up the database: see
[Backup, restore and upgrade](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/en/17-backup-restore-upgrade.md).

### Manual (Docker Compose)

```bash
git clone https://github.com/firezaprepo/firezap-api.git
cd firezap-api
cp .env.example .env        # set FZ_ADMIN_KEY and the database password
docker compose up -d
```

The API listens on `http://YOUR_SERVER:8080`; put it behind HTTPS (`deploy/docker-compose.yml` is the setup the
installer uses).

**Minimum server (VPS):** 1 vCPU, 1 GB RAM and 10 GB of disk for a few instances. Add about
50 MB of RAM per connected instance.

## Configuration

All settings come from environment variables (`.env`). The full list will live in
`.env.example`; the main ones:

| Variable | Description | Default |
|---|---|---|
| `FZ_ADMIN_KEY` | Admin key for the dashboard and admin endpoints. **Required.** | — |
| `DATABASE_URL` | PostgreSQL connection string. **Required.** | — |
| `FZ_DATA_KEY` | Encrypts the Cloud API access token and app secret in the database (32+ characters; the installer generates one). `FZ_DATA_KEY_OLD` holds the previous key while changing it | empty (unencrypted) |
| `HTTP_PORT` | Port for the API and the dashboard | `8080` |
| `PUBLIC_URL` | Public address of the API as clients reach it; reported by `GET /` and used by the dashboard for the API and MCP addresses | — |
| `PANEL_URL` | Address of the dashboard; its `/` opens the dashboard (it is also always at `/dashboard/`) | — |
| `MEDIA_MAX_MB` | Largest file sent or downloaded, in MB (1 to 100). Files are held in memory while sent | `16` |
| `MEDIA_MEMORY_MB` | Memory requests carrying files may hold at once, in MB (64 to 65536); past it they wait for each other | `512` |
| `SEND_MIN_INTERVAL_MS` | Minimum time between two messages of the same instance, in milliseconds | `1000` |
| `SEND_MAX_PER_MINUTE` | Most messages one instance sends in any 60 seconds (`0` = no limit) | `30` |
| `SEND_MAX_PER_HOUR` | Most messages one instance sends in any 60 minutes (`0` = no limit) | `600` |
| `SEND_QUEUE_MAX` | Most send requests waiting for their turn per instance; more get `429` | `50` |
| `SEND_DAILY_SCHEDULE` | Most messages per day, by days since the number was linked (e.g. `20,40,80,160,320,640,1000`: 20 on the first day, 1000 from the 7th on). Empty = no daily limit. See [Sending limits](#sending-limits) | empty |
| `SEND_NEW_CHAT_SCHEDULE` | Same, counting only first messages to private chats the number never talked to (e.g. `5,10,20,40,60,80,100`). Empty = no limit | empty |
| `SEND_PAUSE_AFTER_FAILURES` | Failed sends in a row (WhatsApp refused, or the number is not on WhatsApp) that pause the instance's sending. `0` = never pause | `5` |
| `SEND_PAUSE_MINUTES` | How long that pause lasts, in minutes | `15` |
| `SEND_LOG_DAYS` | Days the send log keeps (`0` = no log) | `30` |
| `TZ` | Time zone of the day used by the daily limits (e.g. `America/Sao_Paulo`) | `UTC` |
| `WEBHOOK_TIMEOUT` | Webhook request timeout, in seconds | `10` |
| `WEBHOOK_FAILED_RETENTION_HOURS` | How long events that could not be delivered are kept to be sent again (`0` = drop them) | `72` |
| `DB_CONNECT_TIMEOUT_SECONDS` | How long the server keeps trying to reach the database when it starts | `120` |
| `DB_MAX_CONNS` | Database connections the server keeps open (keep it below PostgreSQL's `max_connections`) | `40` |
| `WEBHOOK_ALLOW_PRIVATE` | Allow webhooks to loopback and private networks (same host or Docker network). Keep `false` if other people can set webhooks; cloud metadata stays blocked | `false` |
| `DEFAULT_LANGUAGE` | Dashboard language: `en` or `pt-BR` | `en` |
| `DEVICE_NAME` | Name the phone shows under "Linked devices" (up to 50 characters). Sent when a number is linked: numbers already linked keep their old name until linked again | `FireZAP` |
| `LOG_LEVEL` | `debug`, `info`, `warn` or `error` | `info` |

> [!IMPORTANT]
> Never commit your `.env` file. Use a long random value for `FZ_ADMIN_KEY` and serve the
> dashboard over HTTPS (a reverse proxy such as Caddy or Nginx).

## API overview

All requests use `Authorization: Bearer <key>` — the admin key for admin routes, or the
instance key for instance routes. **Limited keys** of an instance can only read, or read and send,
optionally only some chats: give one to each integration or AI agent
(`POST /instances/{id}/keys`, or the dashboard). The complete reference — every route, request, response and
event, with examples, in English and Portuguese — is served by the API at **`/docs/`**, and the
OpenAPI 3.1 file at `/docs/openapi.json`. The same page, for the latest release, is online at
**[firezaprepo.github.io/firezap-api](https://firezaprepo.github.io/firezap-api/)**.

| Method | Route | Description |
|---|---|---|
| `POST` | `/instances` | Create an instance |
| `GET` | `/instances` | List instances |
| `POST` | `/instances/{id}/connect` | Start the connection (generates the QR code when not linked) |
| `GET` | `/instances/{id}/qr` | Get the QR code to connect |
| `POST` | `/instances/{id}/pair` | Connect with a pairing code (phone number) |
| `POST` | `/instances/{id}/logout` | Disconnect the number |
| `DELETE` | `/instances/{id}` | Delete the instance |
| `POST` | `/instances/{id}/key` | Generate a new API key for the instance (admin key; the old key stops working at once; shown only once; `{"revokeKeys": true}` also revokes the limited keys) |
| `GET` `POST` | `/instances/{id}/keys` | List or create limited keys (`read` or `send`, optionally only some chats, optionally expiring) |
| `DELETE` | `/instances/{id}/keys/{keyId}` | Revoke a limited key |
| `POST` | `/instances/{id}/messages/text` | Send a text message |
| `POST` | `/instances/{id}/contacts/check` | Check which numbers are on WhatsApp (up to 20) |
| `GET` | `/instances/{id}/contacts/{jid}/photo` | Profile photo of a contact, group or channel (`?preview=1` for the thumbnail) |
| `POST` | `/instances/{id}/messages/contact` | Send one or more contact cards |
| `POST` | `/instances/{id}/messages/location` | Send a location |
| `POST` | `/instances/{id}/messages/poll` | Send a poll (votes arrive as `poll.vote`) |
| `POST` | `/instances/{id}/status` | Post a status (24-hour story) |
| `DELETE` | `/instances/{id}/status/{messageId}` | Delete a status |
| `GET` `PUT` | `/instances/{id}/profile` | Read or change the number's profile |
| `PUT` `DELETE` | `/instances/{id}/profile/photo` | Change or remove the profile photo |
| `POST` | `/instances/{id}/chats/presence` | Show "typing…" or "recording audio…" in a chat |
| `POST` | `/instances/{id}/chats/read` | Mark a chat (or some messages) as read |
| `GET` `PATCH` `DELETE` | `/instances/{id}/chats/{jid}` | Read, change (archive, pin, mute, unread) or delete a chat |
| `GET` | `/instances/{id}/blocklist` | People this number blocked |
| `PUT` `DELETE` | `/instances/{id}/blocklist/{jid}` | Block or unblock a person |
| `GET` `PUT` | `/instances/{id}/privacy` | Read or change the privacy settings |
| `POST` | `/instances/{id}/calls/reject` | Reject an incoming call |
| `GET` `PUT` | `/instances/{id}/settings` | Per-instance options (automatic call rejection, stop words) |
| `GET` `POST` | `/instances/{id}/optouts` | Opt-out list: read it or add a contact |
| `DELETE` | `/instances/{id}/optouts/{chat}` | Take a contact off the opt-out list |
| `GET` | `/instances/{id}/sends` | Send log: what was sent and what became of it |
| `GET` `POST` | `/instances/{id}/labels` | List or create WhatsApp Business labels |
| `PUT` `DELETE` | `/instances/{id}/labels/{labelId}` | Rename/recolor or delete a label |
| `GET` `POST` | `/instances/{id}/labels/{labelId}/chats` | Chats with a label; label or unlabel a chat |
| `POST` | `/instances/{id}/labels/{labelId}/messages` | Label or unlabel a message |
| `GET` | `/instances/{id}/chats/{jid}/labels` | Labels of a chat |
| `POST` | `/instances/{id}/labels/sync` | Read every label again from WhatsApp |
| `POST` | `/instances/{id}/messages/media` | Send image, video, document, audio or sticker |
| `POST` | `/instances/{id}/media/download` | Download a received file |
| `POST` | `/instances/{id}/messages/reaction` | React to a message |
| `GET` `PUT` `DELETE` | `/instances/{id}/cloud` | Cloud API mode: read, set or remove the number's settings |
| `POST` | `/instances/{id}/messages/template` | Send an approved template (Cloud API) |
| `POST` | `/instances/{id}/messages/buttons` | Send reply buttons (Cloud API) |
| `POST` | `/instances/{id}/messages/list` | Send a list (Cloud API) |
| `GET` `POST` | `/instances/{id}/templates` | List or submit templates (Cloud API) |
| `PUT` `DELETE` | `/instances/{id}/templates/{template}` | Edit or delete a template (Cloud API) |
| `GET` `POST` | `/cloud/{id}/webhook` | Where Meta's webhooks arrive (no key; signed with the app secret) |
| `POST` | `/instances/{id}/messages/edit` | Edit the text of a message you sent |
| `POST` | `/instances/{id}/messages/delete` | Delete a message for everyone |
| `GET` | `/instances/{id}/groups` | List groups |
| `POST` | `/instances/{id}/groups` | Create a group |
| `GET` | `/instances/{id}/groups/{jid}` | Group info with members |
| `PATCH` | `/instances/{id}/groups/{jid}` | Change name, description, `announce` or `locked` |
| `POST` | `/instances/{id}/groups/{jid}/participants` | Add, remove, promote or demote participants |
| `GET` | `/instances/{id}/groups/{jid}/invite` | Get the invite link |
| `POST` | `/instances/{id}/groups/{jid}/invite/reset` | Revoke the invite link and make a new one |
| `POST` | `/instances/{id}/groups/join` | Join a group with an invite link |
| `POST` | `/instances/{id}/groups/{jid}/leave` | Leave a group |
| `PUT` `DELETE` | `/instances/{id}/groups/{jid}/photo` | Change or remove the group photo |
| `POST` | `/instances/{id}/groups/invite-info` | See the group behind an invite link without joining |
| `POST` | `/instances/{id}/communities` | Create a community |
| `GET` | `/instances/{id}/communities/{jid}/groups` | Groups linked to a community |
| `POST` | `/instances/{id}/communities/{jid}/groups` | Link groups to a community or unlink them |
| `GET` | `/instances/{id}/newsletters` | Channels this number follows or owns |
| `GET` `PUT` | `/instances/{id}/webhook` | See or configure the webhook |
| `GET` | `/instances/{id}/webhook/failures` | Events that could not be delivered |
| `POST` | `/instances/{id}/webhook/failures/retry` | Send failed events again (all, or `{"ids": [...]}`) |
| `POST` | `/instances/{id}/webhook/failures/discard` | Delete failed events (all, or `{"ids": [...]}`) |

Example — send a text message:

```bash
curl -X POST https://api.example.com/instances/my-number/messages/text \
  -H "Authorization: Bearer INSTANCE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "text": "Hello from FireZAP API!"}'
```

### Phone numbers

`to` accepts the number with country code in any format (`+55 (11) 98765-4321`, `5511987654321`)
or a JID. Before sending, the API asks WhatsApp which form of the number exists and sends to it —
for Brazilian mobile numbers it tries **with and without the ninth digit**, since many accounts
still use the eight-digit form. The answer of a send has `id` and `to`, the number the message
really went to. A number that is not on WhatsApp answers `422`. Answers are cached for a day.

## Webhooks

Each instance can send events to a URL of your choice:

| Event | When |
|---|---|
| `message.received` | A new message arrives |
| `message.status` | A message you sent was `delivered`, `read` or `played` (voice notes and videos) |
| `connection.update` | The instance connected, disconnected or needs a new QR code |
| `group.update` | Group name, description, settings or members changed, or this number joined a group |
| `call.update` | A call rang (`offer`), was answered (`accept`), rejected (`reject`) or ended (`terminate`) — see [Calls](#calls) |
| `send.paused` | Sending was paused after failed sends in a row (`failures`, `until`, `lastError`) — see [Sending limits](#sending-limits) |

`message.received` carries `sender`/`chat` as WhatsApp sends them — often a LID (`…@lid`), which is not a phone number — plus `senderPn` and, in private chats, `chatPn` with the phone-number JID when it is known. `chatType` says what kind of chat it is: `private`, `group`, `status` (WhatsApp Status), `broadcast` or `newsletter` (a Channel) — filter out the ones you do not handle. Deleted and edited messages arrive with `type` `revoke` or `edit` and the affected message id in `target`; reactions arrive with `type` `reaction`, the emoji in `text` (empty when the reaction was removed) and the message reacted to in `target`. A message that answers an earlier one carries `replyTo` with that message's `id` and `participant`. Contact cards arrive with `type` `contact` (one) or `contacts` (several) and a `contacts` list of `{name, vcard}` — the phone numbers are in the vCard's `TEL` lines; a location arrives with `type` `location` and `location` (`latitude`, `longitude`, `name`, `address`, `url`; `live: true` for a live location, where only its starting point is sent). A video note (round video) arrives as `video` with `media.videoNote: true`. A poll arrives with `type` `poll` and `poll` (`name`, `options`, `selectable`) — each vote arrives as a `poll.vote` event; an event arrives as `event` and a group invite as `group_invite`, both with the name in `text`. Anything else arrives as `other` with the WhatsApp field name in `rawType`, so nothing is silently lost.

`message.status` carries the message `ids`, the `chat` and the `status`. In a group every participant sends their own receipt, identified by `participant` and `participantPn`; in a private chat, `chatPn` has the phone number when it is known.

The webhook URL must be an `http` or `https` address that does not point to loopback, private or link-local networks (see `WEBHOOK_ALLOW_PRIVATE`). The secret you send is never echoed back; if you leave it empty, one is generated and shown once.

Every request carries an `X-FireZAP-Signature` header (HMAC-SHA256 of the body with your
webhook secret), so you can confirm it came from your server.

**Delivery.** Every event is written to an outbox in the database before it is sent, and
removed as soon as your server answers `2xx`. If it does not, the event is tried again after 5 s,
30 s, 2 min, 10 min, 30 min and 1 h (about 1 h 40 min in all); a restart of the API in the middle
loses nothing. Events that still fail are kept for `WEBHOOK_FAILED_RETENTION_HOURS` (72 by
default): list them with `GET /instances/{id}/webhook/failures`, and send them again (`…/retry`)
or drop them (`…/discard`) — or do it in the dashboard. Retries go to the webhook URL configured
*now*, so fixing a wrong URL is enough. The outbox keeps an event only until it is delivered; it
is not a message history. Each webhook has its own delivery lane: a receiver that is down is
paused and probed, and never delays the events of the other instances.

Delivery is **at least once**: an event whose answer was lost may arrive twice. Every event has a
unique `id` — ignore an `id` you already processed. `GET /instances/{id}` shows `webhook.pending`
and `webhook.failed`.

## Global webhook and live events

**Global webhook.** With the admin key, `PUT /webhook` sets one URL that receives the events of
**every** instance, in addition to each instance's own webhook — the way a platform that hosts
many numbers wants it. Same envelope (the `instance` field says which instance), same outbox and
retries, its own secret (generated and shown once when you leave it empty). `GET /webhook` shows
it with the `pending` and `failed` counts; `GET /webhook/failures`, `POST /webhook/failures/retry`
and `POST /webhook/failures/discard` work like the per-instance ones. An empty `url` turns it off.

**Live events.** `GET /instances/{id}/events` (instance or admin key) and `GET /events` (admin
key, every instance) stream events as they happen with Server-Sent Events — the same JSON a
webhook receives, even when no webhook is set. The last 50 events of each instance are replayed
first (`?history=0` skips them); they are kept in memory only. The dashboard has a **Events**
page built on it.

```bash
curl -N -H "Authorization: Bearer $KEY" https://api.example.com/instances/store-1/events
```

The key goes in the `Authorization` header, never in the URL (URLs end up in logs), so in a
browser read the stream with `fetch()` instead of `EventSource`.

**Metrics.** `GET /metrics` (admin key) answers in the Prometheus text format: instances by
status, each instance connected or not, messages sent in the last hour and today, send queue,
paused sending, webhook events pending and failed, events emitted by name and whether the
database answers. No message content and no phone numbers — instances appear by id.

## Media

`message.received` for images, videos, audio, documents and stickers carries a `media` object
(mimetype, size, fileName, seconds, `ptt` for voice notes, and the keys to download the file).
The API keeps no copy of messages or files: to get the file, send that object back unchanged:

```bash
curl -X POST https://api.example.com/instances/my-number/media/download   -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json"   -d '<the "media" object from the webhook>' -o file
```

The response is the decrypted file with its `Content-Type`. WhatsApp keeps media for a limited
time: an old file answers `410 Gone`, so download what you need when it arrives.

To send, use `POST /instances/{id}/messages/media` with `to`, `type` (`image`, `video`,
`audio`, `document` or `sticker`) and the file in `url` **or** `base64` (a `data:` URL is
accepted), plus optional `caption`, `fileName`, `mimetype` and `ptt`:

```bash
curl -X POST https://api.example.com/instances/my-number/messages/media   -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json"   -d '{"to": "5511999999999", "type": "document", "url": "https://example.com/invoice.pdf", "caption": "Your invoice"}'
```

Images must be JPEG or PNG and videos MP4; voice notes (`"ptt": true`) must be OGG/Opus —
other formats are refused instead of arriving broken on the phone, so send them as a document.
Stickers must be WebP (static or animated, up to 1 MB; WhatsApp recommends 512×512 and up to
100 KB, or 500 KB animated) and have no caption; they cannot be posted to channels.
Media URLs follow the same address rules as webhooks. Files are limited by `MEDIA_MAX_MB`.

## Reactions

React with `POST /instances/{id}/messages/reaction`, using the values of the `message.received`
event: `chat`, the message `id` as `messageId`, and `fromMe` when the message was sent by your
number. In a group, reacting to someone else's message also needs their `sender` as
`participant`. An empty `emoji` removes your reaction.

```bash
curl -X POST https://api.example.com/instances/my-number/messages/reaction \
  -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"chat": "5511999999999@s.whatsapp.net", "messageId": "3EB0F1E313827D8CDEB5AE", "emoji": "👍"}'
```

## Replies, edits and deletes

**Reply** — add `replyTo` to a text or media message: the `messageId` being answered, `fromMe`
when it was sent by your number, `participant` for someone else's message in a group, and
`text` to show inside the reply bubble. The API keeps no messages, so it cannot fill the quoted
text by itself — without `text` the phone shows the reply with an empty quote.

```bash
curl -X POST https://api.example.com/instances/my-number/messages/text \
  -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "text": "Yes, it is in stock!", "replyTo": {"messageId": "3EB0F1E313827D8CDEB5AE", "text": "Do you have it in blue?"}}'
```

**Edit** — `POST /instances/{id}/messages/edit` with `chat`, `messageId` and the new `text`.
Only text messages your number sent; WhatsApp accepts edits for about 15 minutes after sending
and ignores later ones.

**Delete for everyone** — `POST /instances/{id}/messages/delete` with `chat`, `messageId` and
`fromMe: true` for your own messages. In a group where your number is an admin, you can also
delete someone else's message by sending `participant`. WhatsApp limits how old a message can be.

**By id alone** — for messages your number sent in the last 3 days (through the API or typed on
the phone), `chat` can be left out of edit, delete and reaction: the API remembers which chat
each of its messages went to — only the id and the chat, never the content — and forgets it
after 3 days.

Replies, edits and deletes go through the same queue and limits as any other message.

## Groups

`{jid}` is the group id (`120363…@g.us`, or just the digits). Changes need this number to be
a group admin, as on the phone.

- **Create** — `POST /instances/{id}/groups` with `name` (up to 100 characters) and, optionally,
  `participants` (phone numbers or user ids). Without participants the group starts with your
  number only: share the invite link instead.
- **Members** — `POST /instances/{id}/groups/{jid}/participants` with `action` (`add`, `remove`,
  `promote` or `demote`) and up to 50 `participants`. WhatsApp answers per person: check
  `error` in each item — `403` usually means their privacy settings do not allow being added,
  so send them the invite link.
- **Settings** — `PATCH /instances/{id}/groups/{jid}` with any of `name`, `description`,
  `announce` (only admins send messages) and `locked` (only admins edit the group info).
- **Invite links** — `GET …/invite` returns the link; `POST …/invite/reset` revokes it and
  returns a new one. `POST /instances/{id}/groups/join` with `link` joins a group, and
  `POST /instances/{id}/groups/invite-info` with `link` shows the group (name, description, size)
  without joining.
- **Photo** — `PUT /instances/{id}/groups/{jid}/photo` with the image in `url` or `base64` (JPEG
  or PNG, at least 192×192). The API crops it to a square from the center and scales it to
  640×640, as WhatsApp shows it. `DELETE` removes the photo.

### Mentions

Add `mentions` to a text or media message sent to a group: `"all"` notifies every member (except
your number), or a list of phone numbers or LIDs notifies just them. The text does not need to
contain `@number` — everyone listed is notified, and the phone highlights the ones written in the
text. Numbers are matched with or without the Brazilian ninth digit; someone who is not in the
group is refused.

```bash
curl -X POST https://api.example.com/instances/my-number/messages/text \
  -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "120363000000000000@g.us", "text": "Meeting in 10 minutes!", "mentions": "all"}'
```

`group.update` reports changes with only the fields that changed: `name`, `description`,
`announce`, `locked`, `join`, `leave`, `promote`, `demote`, `inviteReset` (the link itself
is never sent), and `joined: true` when this number joins or is added to a group.

> [!WARNING]
> Adding people who did not ask to be in a group is the most reported kind of WhatsApp spam.
> **Every person added counts as one message** in the sending limits (creating a group with 20
> people counts as 21), and a request larger than `SEND_MAX_PER_MINUTE` is refused. Prefer
> invite links.

## Communities and channels

**Communities** group related groups under one name, with an announcement group where only admins
post to every member.

- **Create** — `POST /instances/{id}/communities` with `name` and an optional `description`.
  WhatsApp creates the announcement group with it.
- **Groups of a community** — `GET /instances/{id}/communities/{jid}/groups` lists them;
  `isAnnouncementGroup` marks the announcement group (post to it like to any group).
- **Link and unlink** — `POST /instances/{id}/communities/{jid}/groups` with `action` (`link` or
  `unlink`) and up to 20 `groups`. The answer is per group (`ok`, `error`).
- **New group inside a community** — `POST /instances/{id}/groups` with `community`.

Groups returned by the API carry `isCommunity`, `community` (the parent) and `isAnnouncementGroup`.

**Channels** — `GET /instances/{id}/newsletters` lists the channels this number follows or owns,
with `role` (`owner`, `admin`, `subscriber`), `invite`, `picture` and — for owners and admins only, as WhatsApp tells it — `subscribers`. To post, send a
text or media message with the channel id (`…@newsletter`) in `to` — only owners and admins can.
Channels take text and media; replies and contact cards are for chats and groups.

## Chats, contacts and calls

**Typing indicator** — `POST /instances/{id}/chats/presence` with `to` and `state`: `composing`
("typing…"), `recording` ("recording audio…") or `paused` (stop). With `durationMs` (up to 30000)
the state is cleared by itself — send it just before the message, like a person would. The number
goes online only while the state is shown, so the phone keeps getting notifications. Presence is not
a message and does not count in the sending limits.

**Mark as read** — `POST /instances/{id}/chats/read` with `chat` sends the blue ticks for every
message received in that chat since it was last read. The API keeps no messages: it remembers, in
memory, only the ids of messages received since the server started (up to 100 per chat), and forgets
a chat when it is answered or read on the phone. To mark specific messages, send `messageIds` (and,
in a group, their `participant`). The answer says how many were `marked`.

**Contact cards** — `POST /instances/{id}/messages/contact` with `to` and `contacts`, a list of 1 to
10 `{name, phone, organization?, email?}`. The card has the WhatsApp id of the number, so the phone
shows "Message" and "Add contact". `replyTo` works as in text messages.

```bash
curl -X POST https://api.example.com/instances/my-number/messages/contact \
  -H "Authorization: Bearer INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "contacts": [{"name": "Support", "phone": "5511988887777"}]}'
```

**Profile photos** — `GET /instances/{id}/contacts/{jid}/photo` for a phone number, user, group
or channel answers `{url, id, type}`; add `?preview=1` for the thumbnail. `404` means there is no
photo, `403` that the person's privacy hides it from your number. The link expires after some days:
download the file rather than storing the link. Answers are cached for an hour.

### Calls

The API cannot answer calls, but it tells you about them. `call.update` carries `callId`, `status`,
`from`, `caller` and `callerPn` (the phone number when WhatsApp tells it), `video` for an offer, and
`group` for a group call.

- **Reject one call** — `POST /instances/{id}/calls/reject` with the `callId` and `from` of the event.
  `from` can be left out for a call that rang in the last 10 minutes: the API remembers who called.
- **Reject every call** — `PUT /instances/{id}/settings` with `{"rejectCalls": true,
  "rejectCallMessage": "We do not take calls here — please send a message."}`. Each private call is
  declined as soon as it rings and the message, if set, is sent to the caller through the normal
  queue and limits. The event then has `autoRejected: true`. Group calls are never rejected
  automatically.

## Sending limits

Every message an instance sends — text, media, reaction, or a group change — goes through one queue per
instance: one at a time, in arrival order, respecting `SEND_MIN_INTERVAL_MS`,
`SEND_MAX_PER_MINUTE` and `SEND_MAX_PER_HOUR`. Each instance has its own counters, so a busy
number never slows down the others.

Three more limits work across days. They exist because a number that was just linked and sends
like an old one, or that writes to many strangers, is what WhatsApp restricts first:

- **Daily allowance by age of the link** (`SEND_DAILY_SCHEDULE`, off by default). The first value
  is the limit on the day the number was linked, the second on the next day, and so on; the last
  value holds from then on. Linking the number again starts over from the first value.
- **New chats per day** (`SEND_NEW_CHAT_SCHEDULE`, off by default). Counts only text and media
  that open a private chat the number never talked to — someone who wrote to it, received a
  message from it, or was in the chat history the phone sent when it was linked is not new.
  Groups never count. The API keeps a list of the chats (their WhatsApp ids) each number talked
  to, never the messages.
- **Pause after failures** (`SEND_PAUSE_AFTER_FAILURES`, on: 5 in a row). Numbers that are not
  on WhatsApp and messages WhatsApp refused count; a successful send resets the count. While
  paused, sends and number lookups answer `429`, and a `send.paused` webhook event tells your
  system. A run of numbers that are not on WhatsApp usually means a bad list.

The day restarts at midnight in the server's time zone (`TZ`, UTC unless set). Over a daily
limit the API answers `429` with `Retry-After` pointing to midnight. `GET /instances/{id}` shows
the day in `sending.today`: `sent`, `newChats`, the limits that apply (`sentLimit`,
`newChatLimit`), `linkedDays`, `failuresInARow` and `pausedUntil`. Suggested values for a new
number: `SEND_DAILY_SCHEDULE=20,40,80,160,320,640,1000` and
`SEND_NEW_CHAT_SCHEDULE=5,10,20,40,60,80,100`.

A request waits for its turn while that fits in its time limit. When the queue is full
(`SEND_QUEUE_MAX`) or the limits would hold the message too long, the API answers
`429 Too Many Requests` with a `Retry-After` header and `retryAfter` (seconds) in the body —
**nothing was sent**, so it is safe to try again later. `GET /instances/{id}` shows the current
activity in `sending`: `queued`, `lastMinute` and `lastHour`.

The defaults suit customer service. They are a protection, not a guarantee: WhatsApp decides
on its own what it considers abuse, and no limit makes unsolicited bulk messages safe.

## Dashboard

The dashboard is built into the API binary (no separate service) and opens at
`https://YOUR_API/dashboard/` — or at the root of the dashboard address (`PANEL_URL`, set by
the installer). Sign in with the admin key. It lets you:

- **Instances** — a list with the connected count, today's sends and the webhook queue at the
  top; search by name, ID, profile name or number; filter by status or by webhook trouble;
  sort by name or status; select several to unlink or delete them at once. Each row shows the
  profile photo, the account type (WhatsApp or WhatsApp Business) and the number — masked by
  default (`5511****21`), with a button to show it.
- **One instance** — connect by QR code or pairing code, send a test, unlink; the number,
  profile name and account; generate a new API key; webhook URL, secret and failed events
  (send them again or discard them); automatic rejection of calls; the number's profile (name, about, photo), statuses, privacy settings and blocked people; stop words and the opt-out list; the send log; sending activity, including
  today's count against the daily limits and a pause after failures.
- **Administration** — the server address and the admin key (masked, with copy), the API
  version and what changed. No billing: the API is free.

Everything refreshes every 5 seconds. The admin key stays only in that browser tab
(`sessionStorage`) and is forgotten when the tab closes. The pages load nothing from other
sites except the profile photos, straight from WhatsApp's picture server and only while the
numbers are shown, and run under a strict Content-Security-Policy.

The interface is available in **English** and **Portuguese (Brazil)** — choose it in the
dashboard or set `DEFAULT_LANGUAGE`.

## AI agents (MCP)

`POST /mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server (Streamable
HTTP). Add it to an MCP client with an API key:

```json
{
  "mcpServers": {
    "firezap": {
      "type": "http",
      "url": "https://api.example.com/mcp",
      "headers": { "Authorization": "Bearer <instance API key>" }
    }
  }
}
```

Tools: `send_text`, `send_media`, `send_reaction`, `edit_message`, `delete_message`,
`check_numbers`, `mark_read`, `send_presence`, `list_groups`, `get_group`, `list_labels`,
`get_chat_labels`, `label_chat`, `send_template`, `send_buttons`, `send_list`, `list_templates`, `send_location`, `send_poll`, `get_profile`,
`get_chat`, `update_chat`, `list_blocked`, `get_privacy`,
`get_instance` and,
with the admin key, `list_instances` (every other tool then takes an `instance` argument). Each
tool runs the same REST route, so the same validation and sending limits apply. Prefer an
instance key, or better a limited key: the agent then reaches only that number, and with a limited
key only the tools (and chats) the key allows.

## Responsible use

> [!CAUTION]
> **FireZAP API is not affiliated with, endorsed by or connected to WhatsApp or Meta.**
> "WhatsApp" is a trademark of its owners.

The **Web mode** connects as a linked device, like WhatsApp Web, which is **not an official
WhatsApp product**. WhatsApp may restrict or ban numbers that break its
[Terms of Service](https://www.whatsapp.com/legal/terms-of-service), especially for unsolicited
bulk messages. If you need guaranteed stability and scale, use the **Cloud API mode**
(official).

This project is meant for legitimate customer communication. It **does not** and **will not**
include features to evade WhatsApp's anti-abuse systems (device spoofing, fake activity,
emulator farms). What it includes, to protect you and your contacts:

- Sending limits per instance: minimum interval, per minute and per hour (see [Sending limits](#sending-limits))
- Daily limits that grow with the age of the link, a daily limit of first messages to strangers, and a pause after failed sends in a row
- An opt-out list: contacts who reply with a stop word are not messaged again (see [Opt-out and send log](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/en/14-opt-out-and-send-log.md))
- A log of everything that was sent, kept `SEND_LOG_DAYS` days

**Only message people who asked to hear from you.** You are responsible for how you use this
software and for complying with WhatsApp's terms and with privacy laws such as the LGPD (Brazil)
and the GDPR (EU).

## Roadmap

Every version is a git tag `vX.Y.Z`, a [release](https://github.com/firezaprepo/firezap-api/releases)
with its notes and a Docker image `ghcr.io/firezaprepo/firezap-api:X.Y.Z` (from 0.4.0 on); what
changed in each one is in [CHANGELOG.md](CHANGELOG.md). `latest` follows `main`; to stay on a
version, install with `--version X.Y.Z` (or set `FZ_VERSION` in `.env`).

- [x] **v0.1** — Instances (QR and pairing code), text messages, receiving messages, webhooks, persistent sessions
- [x] **v0.2** — Media, audio, reactions, receipts, send queue with rate limits
- [x] **v0.3** — Groups (create, manage participants, invite links)
- [x] **v0.4** — Dashboard (English and Portuguese), installer, daily limits and webhook outbox
- [x] **v0.5** — Typing indicator, mark as read, calls (events and rejection), contact cards, profile and group photos, invite preview, communities and channels
- [x] **v0.5.1** — Mentions (everyone or a list), stickers, edit/delete/react by message id alone, reject a call by its id
- [x] **v0.5.2** — Received contact cards carry the vCard (and lists of contacts are delivered), locations carry coordinates and address
- [x] **v0.6** — New dashboard, device name on the phone, video notes, live locations, polls, events and group invites
- [x] **v0.7** — Documentation page at `/docs/` with the OpenAPI 3.1 reference, global webhook, live event monitor, MCP server, waiting for the database at start
- [x] **v0.8** — Limited keys (read or send, optionally some chats), `GET /instances/{id}/webhook`, partial settings updates, `PUBLIC_URL` in use
- [x] **v0.9** — WhatsApp Business labels (list, create, edit, delete, label chats and messages, events)
- [x] **v0.10** — Cloud API (official) mode behind the same endpoints, with templates, reply buttons and lists
- [x] **v0.11** — Opt-out list with stop words, and a send log
- [x] **v0.12** — Locations, polls with vote events, status and the number's own profile
- [x] **v0.13** — Organize chats (archive, pin, mute, unread, delete), block people, privacy settings
- [x] **v0.14** — Limits on wrong keys, file memory and event streams; expiring limited keys; revoking them on key rotation
- [x] **v0.15** — Backup, restore and upgrade guide; `install.sh --update --version`
- [x] **v0.16** — Cloud API token and app secret encrypted in the database (`FZ_DATA_KEY`)
- [x] **v0.17** — Stable error codes (`code` in every error) and the versions and compatibility guide
- [x] **v0.18** — Error codes for a message or call the server does not remember; receipts per device documented
- [ ] **v1.0** — Production hardening

Ideas and priorities are discussed in [Issues](https://github.com/firezaprepo/firezap-api/issues).

## Contributing

Contributions are welcome! Before opening a pull request:

1. Open an issue describing the bug or the feature
2. Fork the repository and create a branch from `main`
3. Run `go test ./...` and `go vet ./...` before committing
4. Keep code, comments and commit messages in English

Issues and discussions can be written in English or Portuguese.

## Security

Found a security issue? **Please do not open a public issue.** Report it privately through
[GitHub Security Advisories](https://github.com/firezaprepo/firezap-api/security/advisories/new).

## License

Released under the [Apache License 2.0](LICENSE).

Built on top of [whatsmeow](https://github.com/tulir/whatsmeow) (MPL-2.0) — thank you to its
maintainers and contributors.
