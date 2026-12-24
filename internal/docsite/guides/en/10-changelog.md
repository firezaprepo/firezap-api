# Changelog

Versions follow [Semantic Versioning](https://semver.org); while the version is 0.x, a minor
version may change the API. The source of truth is `CHANGELOG.md` at the root of the repository.

Each version is published three ways:

- a git tag `vX.Y.Z`;
- a GitHub release, with these notes: [github.com/firezaprepo/firezap-api/releases](https://github.com/firezaprepo/firezap-api/releases);
- a Docker image `ghcr.io/firezaprepo/firezap-api:X.Y.Z` (images exist from 0.4.0 on).

`GET /` reports the version the server is running.

## 0.18.0 — 2026-12-24

### Added

- Error codes `message_not_remembered` (edit, delete or react by `messageId` alone, for a message
  this number did not send in the last days: send `chat` too) and `call_not_remembered` (reject by
  `callId` alone, for a call that did not ring in the last minutes: send `from` too). Both were
  `invalid_request`. See [Errors](08-errors.md#error-codes).

### Documentation

- Receipts may arrive more than once, one per device of the recipient: keep the furthest status
  (see [Webhooks and events](04-webhooks-and-events.md)).

## 0.17.0 — 2026-12-24

### Added

- Every error body carries `code`, a stable name of the error (`not_connected`, `opted_out`,
  `rate_limited`, `cloud_locked`…), next to the message. Branch on the code, not on the message.
  The list is in [Errors](08-errors.md#error-codes).
- Guide [Versions and compatibility](18-versions-and-compatibility.md): what stays stable from
  v1.0 on.

### Changed

- An unknown route, or a known route with another method, answers the JSON error body
  (`not_found`, `method_not_allowed` with `Allow`) instead of plain text.
- A `400` for a body that is not valid says what is wrong (`unknown field "texto"`, `"to" must be
  a string`, `the body is empty`).

## 0.16.0 — 2026-12-24

### Security

- The Cloud API access token and app secret are stored encrypted (AES-256-GCM) when `FZ_DATA_KEY`
  is set; at start the server encrypts what was stored before. An instance whose secrets the key
  cannot decrypt comes up offline with an error saying so, until both are sent again. See
  [Encrypting the Meta secrets](11-configuration.md).
- Going back to an older version needs the Cloud API token and secret sent again.

### Added

- `FZ_DATA_KEY`, and `FZ_DATA_KEY_OLD` to change the key. `install.sh` generates the key on install
  and adds one on `--update`.

## 0.15.0 — 2026-12-24

### Added

- Guide [Backup, restore and upgrade](17-backup-restore-upgrade.md): what to keep, a daily backup
  script, restoring on the same or a new server, upgrading and going back.
- `install.sh --update --version X.Y.Z` moves to that version, prints the version that is running,
  and warns when `.env` fixes the version (before, a fixed version stayed while the installer said
  "updated").

### Fixed

- Links to a heading inside the same guide opened "not found"; they now scroll to the heading.
- Four `install.sh` checks could take a match for no match under `pipefail` (shellcheck SC2337).

## 0.14.1 — 2026-12-24

### Fixed

- A webhook receiver that hangs or is down no longer delays everyone else's events. Each webhook
  has its own lane (4 deliveries at once, 16 for the global webhook); a receiver that times out or
  answers `5xx`/`429`/`408` is paused for the next retry wait (up to 5 minutes) and probed one
  event at a time. Its events still fail after about 1 h 40 min, as before.
- Database connections are kept open between requests (`DB_MAX_CONNS`, default 40). Under load
  almost every request used to open a new connection; an authenticated `GET /instances/{id}` went
  from about 350 to about 9,800 requests per second on the same hardware.
- `GET /instances/{id}` and `GET /instances/{id}/webhook` count only that instance's waiting events.
- A flood of wrong keys from many addresses no longer floods the log (up to 20 lines a minute, then
  a total).

## 0.14.0 — 2026-12-24

### Added

- Limited keys can expire (`expiresAt`); an expired key answers `401`. The dashboard offers 7, 30,
  90 or 365 days.
- `POST /instances/{id}/key` takes `{"revokeKeys": true}` to revoke every limited key in the same
  step, for after a leak. The dashboard has a box for it.
- `MEDIA_MEMORY_MB` (default 512): memory that requests carrying files may hold at once.

### Security

- 10 wrong keys from one address within 10 minutes block it for 15 minutes (`429`), unless it used
  a right key in the last 24 hours.
- Requests carrying files share `MEDIA_MEMORY_MB`: many large files wait for each other (up to a
  minute, then `503`).
- At most 10 open event streams per key and 200 on the server.
- A key limited to some chats counts labels over its own chats and sees only its groups in a
  community.
- Webhook and media URLs: documentation, benchmarking and reserved ranges are blocked, and the IPv4
  inside NAT64 and 6to4 addresses is checked.
- At most 3 opt-out/opt-in confirmations per contact an hour.

## 0.13.2 — 2026-12-23

### Security

- Two requests creating a scoped key at the same moment could go past the limit of 20 keys per
  instance. The count and the insert now run in one transaction, locked per instance.
- `go.mod` requires Go 1.27.5, which fixes five vulnerabilities in `net/http` and
  `encoding/json`. The published images were already built with it; this covers builds from
  source. `golang.org/x/net` v0.65.0 and `golang.org/x/crypto` v0.62.0.

### Changed

- CI runs `govulncheck` and a secret scan of the whole git history on every push and every
  Monday; no image or release is published unless both pass. GitHub Actions are pinned by commit.

## 0.13.1 — 2026-12-23

### Security

- A key limited to some chats now reads each chat exactly as the routes do: a JID with a dot
  (`551198765432.1@s.whatsapp.net`) could pass the check as an allowed number and be sent to a
  different one.
- A limited key no longer sees the webhook URL nor the settings in `GET /instances/{id}`.
- `send.paused` masks the numbers in `lastError`.
- A failed webhook delivery no longer stores nor logs the webhook URL.

## 0.13.0 — 2026-12-23

### Added

- Organizing chats: `GET`/`PATCH /instances/{id}/chats/{jid}` reads and changes whether a chat is
  archived, pinned or muted (forever or for `muteHours`), and marks it as unread or read on the
  number's devices; `DELETE /instances/{id}/chats/{jid}` deletes it (Web mode).
- Blocking: `GET /instances/{id}/blocklist`, and `PUT`/`DELETE /instances/{id}/blocklist/{jid}`
  to block and unblock.
- Privacy: `GET`/`PUT /instances/{id}/privacy` (last seen, online, profile photo, about, read
  receipts, groups, unknown callers).
- Events `chat.update`, `blocklist.update` (one per person) and `privacy.update`.
- MCP tools `get_chat`, `update_chat`, `list_blocked` and `get_privacy`.
- Dashboard: Privacy and Blocked, in the Number section. See
  [Chats, blocking and privacy](16-chats-blocking-privacy.md).

## 0.12.0 — 2026-12-23

### Added

- Locations: `POST /instances/{id}/messages/location`, in both modes (`url` in Web mode only).
- Polls: `POST /instances/{id}/messages/poll` (Web mode). Votes on any poll the number sent or
  received arrive as the new `poll.vote` event, with the options chosen by name (polls are
  remembered for 30 days; older ones carry the option hashes).
- Status: `POST /instances/{id}/status` posts a text (background color and font), image or video
  status, and `DELETE /instances/{id}/status/{messageId}` removes one (Web mode).
- Own profile: `GET`/`PUT /instances/{id}/profile` reads and changes the name and about text (Web
  mode) or the about text and business details (Cloud API mode);
  `PUT`/`DELETE /instances/{id}/profile/photo` changes the photo (Web mode).
- MCP tools `send_location`, `send_poll` and `get_profile`.
- Dashboard: Edit profile and Post a status, in the Number section. See
  [Locations, polls, status and profile](15-location-polls-status-profile.md).

## 0.11.0 — 2026-12-23

### Added

- Opt-out list per instance: while a contact is on it, every new message to them answers `409`
  and nothing is sent (reactions, edits, deletions and groups are not affected). Managed with
  `GET`/`POST /instances/{id}/optouts` and `DELETE /instances/{id}/optouts/{chat}`; every change
  sends `optout.update`.
- Stop words: with the `optOut` setting, a contact who sends a stop word alone joins the list and
  an opt-in word takes them off, with optional confirmations.
- Send log: `GET /instances/{id}/sends` lists what the API sent and what became of it (sent,
  delivered, read, played, failed, blocked), never the content, for `SEND_LOG_DAYS` days (default
  30; `0` turns it off).
- Dashboard: an Opt-out section and a Send log. See
  [Opt-out and send log](14-opt-out-and-send-log.md).

## 0.10.1 — 2026-12-23

### Added

- Dashboard: a Templates section on Cloud API instances, to list the account's templates (with a
  status filter), submit a new one, send an approved one (it asks for the values of the
  variables) and delete one.

## 0.10.0 — 2026-12-23

### Added

- Cloud API mode: an instance can use a phone number of Meta's official WhatsApp Business
  Platform instead of a linked device, behind the same routes and events. Configure it with
  `PUT /instances/{id}/cloud` (Meta is asked for the number first, so a wrong token is refused at
  once); Meta's webhooks arrive at `/cloud/{id}/webhook`, checked with the app secret. See
  [Cloud API mode](13-cloud-api.md).
- Templates: send them (`POST /instances/{id}/messages/template`) and manage them (list, submit,
  edit, delete); Meta's review arrives as the `template.status` event.
- Reply buttons and lists (`/messages/buttons`, `/messages/list`); the choice arrives as
  `button_reply` or `list_reply`.
- The 24-hour window: a free-form message to a contact known to have last written more than 24
  hours ago is refused with `422`.
- `message.status` gains `sent` and `failed`; Meta's errors carry `metaCode`.
- MCP tools `send_template`, `send_buttons`, `send_list` and `list_templates`.
- Dashboard: a Cloud API tab when connecting.

### Changed

- In `message.received`, `media` leaves out the fields it does not have.

## 0.9.0 — 2026-12-22

### Added

- WhatsApp Business labels: list, create, rename, recolor and delete them, and label chats and
  messages; changes appear on the phone and on the other linked devices. The API keeps a copy of
  the labels, kept up to date by every change. See [Labels](12-labels.md).
- Events `label.update`, `label.chat` and `label.message`.
- MCP tools `list_labels`, `get_chat_labels` and `label_chat`.
- Dashboard: the labels of each number on the instance page.

### Fixed

- Dashboard: the refresh button spins and confirms; before, a click showed nothing.

## 0.8.0 — 2026-12-22

### Added

- Limited keys: extra keys of an instance that can only read (`read`) or read and send (`send`),
  optionally only some chats (phone numbers or group JIDs). `GET`/`POST /instances/{id}/keys` and
  `DELETE /instances/{id}/keys/{keyId}`; up to 20 per instance, shown once, stored as a hash. A key
  limited to some chats is refused on other chats, sees only their events in the live monitor and
  only those groups in the group list. Over MCP, a limited key gets only the tools its access
  allows. The dashboard manages them on the instance page. See
  [Authentication](03-authentication.md#limited-keys).
- `GET /instances/{id}/webhook`: the webhook URL, whether it has a secret, and the pending and
  failed counts.
- `PUBLIC_URL` is used: `GET /` reports it with the docs address, and the dashboard shows it as the
  API and MCP address.

### Changed

- `PUT /instances/{id}/settings` changes only the fields sent; before, a field left out went back
  to its default.
- `POST /instances/{id}/contacts/check` no longer counts toward the daily sending limits or the
  pause after failures, and is not refused by them; it still follows the pace and the queue.

### Fixed

- WhatsApp rate limiting a group action (`429`) now carries `Retry-After: 60` and `retryAfter`.

## 0.7.0 — 2026-12-22

### Added

- Documentation page served by the API at `/docs/`: the complete reference of every route,
  request, response and webhook event, with examples, plus guides, in English and Portuguese
  (Brazil). The OpenAPI 3.1 file is at `/docs/openapi.json`.
- Global webhook (admin key): `GET`/`PUT /webhook` sets one URL that receives the events of every
  instance, in addition to each instance's own webhook, with its own secret, outbox and retries;
  `GET /webhook/failures` and `POST /webhook/failures/retry|discard` for the events that gave up.
  See [Webhooks and events](04-webhooks-and-events.md).
- Live event monitor with Server-Sent Events: `GET /instances/{id}/events` and `GET /events`
  (admin), the same JSON a webhook receives, even when no webhook is set. The last 50 events of
  each instance are kept in memory and replayed first (`?history=0` skips them). See
  [Event monitor](05-event-monitor.md).
- MCP server at `POST /mcp` (Model Context Protocol, Streamable HTTP): AI agents use the API as
  tools (send text and media, react, edit, delete, check numbers, mark as read, typing, groups).
  Every tool runs the matching REST route, so the same validation and sending limits apply. See
  [MCP](07-mcp.md).
- `GET /metrics` (admin key) in the Prometheus text format: instances by status, sending activity,
  webhook queues, events by name and database health. No message content, no phone numbers. See
  [Configuration](11-configuration.md).
- Dashboard: an **Events** page with the live monitor, a global webhook form and the MCP
  connection settings in Administration, links to the documentation page.
- `DB_CONNECT_TIMEOUT_SECONDS` (default 120): at start the server waits for the database instead
  of exiting at once.

### Fixed
- A pairing request that times out answers 504 instead of 500 "internal error".
- Retrying or discarding failed webhook events accepts an empty body sent in chunks.
- Failed webhook events carry the `instance` they came from (useful in the global webhook's list).

## 0.6.3 — 2026-12-22

### Changed

- Dashboard uses the FireZAP logo in the header and as the tab icon.

## 0.6.2 — 2026-12-21

### Added

- Video notes arrive as `video` with `media.videoNote` and can be downloaded.
- Live locations arrive as `location` with `location.live` (the starting point only).
- Polls (all versions) arrive as `poll` with `{name, options, selectable}`; events and group
  invites arrive as `event` and `group_invite` with the name in `text`.
- Anything still unknown arrives as `other` with the WhatsApp field name in `rawType`.

### Changed

- Encrypted poll votes and event answers, encrypted reactions, album headers and pin changes are
  no longer delivered as messages.

## 0.6.1 — 2026-12-21

### Added

- `DEVICE_NAME` (default "FireZAP"): the name the phone shows under Linked devices, instead of
  "Other device". Numbers already linked keep their old name until linked again.

## 0.6.0 — 2026-12-21

### Added

- New dashboard: instance list with counters, search, filters, sorting, bulk actions and profile
  photos (numbers masked by default); an instance page; an Administration page.
- `POST /instances/{id}/key` (admin) issues a new API key for an instance (shown once).
- `GET /instances` returns `profileName`, `businessName` and `business`.

## 0.5.2 — 2026-12-20

### Added

- Received contact cards carry `contacts: [{name, vcard}]`; messages with several contacts arrive
  as `contacts` instead of `other`.
- Locations carry `{latitude, longitude, name, address, url}`.

## 0.5.1 — 2026-12-20

### Added

- Mentions in text and media to groups: `"mentions": "all"` or a list of numbers.
- Stickers (WebP, static or animated).
- Edit, delete and react by message id alone for messages this number sent in the last 3 days.
- Reject a call by its id alone.

## 0.5.0 — 2026-12-20

### Added

- "Typing…" and "recording audio…" (`POST /chats/presence`) and mark as read (`POST /chats/read`).
- Calls: `call.update` webhook, `POST /calls/reject` and automatic rejection with an optional
  message (`GET`/`PUT /settings`).
- Contact cards (`POST /messages/contact`), profile photos of contacts, groups and channels, group
  photo change, group invite preview.
- Communities (create, list and link groups) and Channels (list, post text and media).

### Fixed

- The subscriber count of a channel is shown only for owners and admins.

## 0.4.0 — 2026-11-23

### Added

- Web dashboard in English and Portuguese (Brazil), built into the binary.
- One-command installer for Linux with automatic HTTPS, and a published Docker image for amd64 and
  arm64.
- Daily sending limits by the age of the link, a separate limit for first messages to new chats,
  and a pause after failed sends in a row (`send.paused` event).
- Webhook outbox: events survive restarts and receiver downtime, are retried for about 1 h 40 min,
  and the ones that give up can be listed, sent again or discarded. Every event has an `id`.
- `POST /contacts/check`; sends go to the number WhatsApp really has (Brazilian ninth digit).

## 0.3.0 — 2026-11-13

### Added

- Groups: create, read, update, participants (add, remove, promote, demote), invite links, join
  and leave; `group.update` webhook.

## 0.2.0 — 2026-11-13

### Added

- Media: receive with download, send by URL or base64 (images, video, audio, voice notes,
  documents).
- Reactions, `played` receipts, replies, edit and delete for everyone.
- Per-instance send queue with per-minute and per-hour limits (429 with `Retry-After`).

## 0.1.0 — 2026-11-10

### Added

- Instances with QR code or pairing code, sessions stored in PostgreSQL.
- Text messages, `message.received`, `message.status` and `connection.update` webhooks signed with
  HMAC-SHA256, admin key and per-instance API keys (stored as hashes).
- `chatType` in `message.received`; `senderPn`/`chatPn` with the phone number when WhatsApp uses a
  LID; webhook address policy against SSRF.
