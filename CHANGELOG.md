# Changelog

All notable changes to FireZAP API. Versions follow [Semantic Versioning](https://semver.org);
while the version is 0.x, a minor version may change the API. Each version is a git tag
(`vX.Y.Z`), a [GitHub release](https://github.com/firezaprepo/firezap-api/releases) and a Docker
image (`ghcr.io/firezaprepo/firezap-api:X.Y.Z`).

## [Unreleased]

### Documentation

- The documentation page is also online, for the latest release, at
  https://firezaprepo.github.io/firezap-api/ (published by the Pages workflow on every release
  tag). There the dashboard link is hidden and the curl examples use a placeholder address.

## [0.18.0] - 2026-12-24

### Added

- Error codes `message_not_remembered` (edit, delete or react by `messageId` alone, for a message
  this number did not send in the last days: send `chat` too) and `call_not_remembered` (reject by
  `callId` alone, for a call that did not ring in the last minutes: send `from` too). Both were
  `invalid_request`, which an integration could only tell apart by the message.

### Documentation

- Receipts may arrive more than once, one per device of the recipient: keep the furthest status.

## [0.17.0] - 2026-12-24

### Added

- Every error body carries `code`, a stable name of the error (`not_connected`, `opted_out`,
  `rate_limited`, `cloud_locked`…), next to the message. Integrations can branch on it instead of
  comparing English messages. The list is the `ErrorCode` schema of the OpenAPI reference and the
  Errors guide; new codes may be added, none is renamed.
- Guide "Versions and compatibility" (`/docs/`, English and Portuguese): what an integration can
  rely on from v1.0 on, what may change in any version, deprecation, and which versions get fixes.

### Changed

- An unknown route or a known route with another method answers the JSON error body (`not_found`,
  `method_not_allowed`, with `Allow`) instead of the router's plain text.
- A `400` for a body that is not valid says what is wrong (`unknown field "texto"`, `"to" must be
  a string`, `the body is empty`) instead of only `invalid JSON body`.

## [0.16.0] - 2026-12-24

### Security
- The Cloud API access token and app secret are stored encrypted (AES-256-GCM) when `FZ_DATA_KEY`
  is set, so a copy of the database alone, such as a leaked backup, does not reveal them. At start
  the server encrypts what was stored before. Each value is bound to its instance and column. An
  instance whose secrets the key cannot decrypt comes up offline with an error saying so, and
  works again once its access token and app secret are sent again; the server itself still
  starts. Going back to an older version needs the token and secret sent again.

### Added
- `FZ_DATA_KEY`, and `FZ_DATA_KEY_OLD` to change the key (values under the old key are encrypted
  again at start). `install.sh` generates the key on install and adds one on `--update` (it never
  replaces one).

## [0.15.0] - 2026-12-24

### Added
- Guide "Backup, restore and upgrade" (`/docs/`, English and Portuguese): what to keep, a daily
  backup script, restoring on the same or a new server, upgrading and going back. Every step was
  run on a test installation.
- `install.sh --update --version X.Y.Z` moves to that version. Before, `--update` kept the version
  written in `.env`, so an installation fixed at a version stayed on it while the installer said
  "updated". `--update` now waits for the API and prints the version that is running, and warns
  when `.env` fixes the version.

### Fixed
- Links to a heading inside the same guide (such as "Limited keys" in Authentication) opened
  "not found" on the documentation page; they now scroll to the heading.
- `install.sh` checks that piped into `grep -q` (port in use, existing containers, firewall,
  health) could, under `pipefail`, take a match for no match when the command before `grep` was
  still writing (shellcheck SC2337).

## [0.14.1] - 2026-12-24

### Fixed
- A webhook receiver that hangs or is down no longer delays everyone else's events. Before, the
  outbox delivered with four workers in batches of 20 and waited for the whole batch: in a load
  test, 119 events for a receiver that never answered held back every other instance's events for
  minutes (2 of 819 delivered in 2 minutes). Now each webhook has its own lane (4 deliveries at
  once, 16 for the global webhook), and a receiver that times out, refuses the connection or
  answers `5xx`/`429`/`408` is paused for the next retry wait (up to 5 minutes) and probed one
  event at a time. The same test now delivers the other instance's events as they arrive. Events
  of a receiver that stays down still fail after about 1 h 40 min, as before.
- Database connections are kept open between requests. Go's default kept only 2 idle, so under
  load almost every request opened a new PostgreSQL connection (1,279 in 10 seconds in the load
  test): an authenticated `GET /instances/{id}` went from about 350 to about 9,800 requests per
  second on the same hardware.
- `GET /instances/{id}` and `GET /instances/{id}/webhook` count only that instance's waiting
  events, instead of scanning the whole outbox.
- A flood of wrong keys from many addresses no longer floods the log: blocks are logged one by one
  up to 20 a minute and then as a total, and a full table of addresses is reported once an hour.

### Added
- `DB_MAX_CONNS` (default 40): database connections the server keeps open.

## [0.14.0] - 2026-12-24

### Added
- Limited keys can expire: `expiresAt` when creating one; an expired key answers `401`. The
  dashboard offers 7, 30, 90 or 365 days.
- `POST /instances/{id}/key` takes `{"revokeKeys": true}` to revoke every limited key of the
  instance in the same step (after a leak, whoever held the old key may have created some). The
  dashboard has a box for it.
- `MEDIA_MEMORY_MB` (default 512): memory that requests carrying files may hold at once.

### Security
- An address that sends 10 wrong keys within 10 minutes is answered `429` for 15 minutes, unless it
  used a right key in the last 24 hours. Behind the installer's proxy the client address comes from
  the last `X-Forwarded-For` entry; IPv6 counts by /64.
- Requests carrying files (media, status, photos, media downloads) share `MEDIA_MEMORY_MB`: many
  large files at once wait for each other (up to a minute, then `503`) instead of exhausting memory.
- At most 10 open event streams per key and 200 on the server (`429` beyond).
- A key limited to some chats sees label counts of its own chats only, and only its groups among
  a community's groups.
- Webhook and media URLs: documentation, benchmarking and reserved ranges (`192.0.0.0/24`,
  TEST-NETs, `198.18.0.0/15`, `240.0.0.0/4`, `fec0::/10`, `2001:db8::/32`, Teredo, local-use
  NAT64, IPv4-compatible) are blocked like private ones; for NAT64 (`64:ff9b::/96`) and 6to4
  (`2002::/16`) addresses the IPv4 inside is checked.
- A contact gets at most 3 opt-out/opt-in confirmations an hour; switching between the words still
  changes the list each time.
- The development `docker-compose.yml` warns that it publishes the API on every interface over
  plain HTTP.

## [0.13.2] - 2026-12-23

### Security
- Two requests creating a scoped key at the same moment could go past the limit of 20 keys per
  instance (both counted 19). The count and the insert now run in one transaction, locked per
  instance.
- `go.mod` requires Go 1.27.5, which fixes five vulnerabilities in `net/http` and `encoding/json`
  that the server reaches (GO-2026-6859, GO-2026-7038, GO-2026-7049, GO-2026-7051,
  GO-2026-7052). The published images were already built with it; this also covers builds from
  source with an older Go. `golang.org/x/net` goes to v0.65.0 and `golang.org/x/crypto` to
  v0.62.0.

### Changed
- CI runs `govulncheck` and a secret scan of the whole git history (`gitleaks`, allowlist of the
  made-up example values in `.gitleaks.toml`) on every push and every Monday; an image or a
  release is only published when both pass. The GitHub Actions are pinned by commit, kept up to
  date by Dependabot.

## [0.13.1] - 2026-12-23

### Security
- A key limited to some chats now reads each chat exactly as the routes do. Before, a JID with a
  dot (`551198765432.1@s.whatsapp.net`) passed the check as the allowed number but was sent to
  a different one, a prefix of it.
- A limited key no longer sees the webhook URL nor the settings in `GET /instances/{id}` (and
  `get_instance`): like `GET /instances/{id}/webhook`, they are for the instance key.
- `send.paused` masks the numbers in `lastError` (the server log keeps the whole text): the event
  also reaches keys limited to other chats.
- A failed webhook delivery no longer stores nor logs the webhook URL, which may carry a secret in
  its query string.

## [0.13.0] - 2026-12-23

### Added
- Organizing chats: `GET`/`PATCH /instances/{id}/chats/{jid}` reads and changes whether a chat is
  archived, pinned or muted (forever or for `muteHours`), and marks it as unread or read on the
  number's devices; `DELETE /instances/{id}/chats/{jid}` deletes it (`?media=1` deletes its files
  too). Web mode.
- Blocking: `GET /instances/{id}/blocklist` lists blocked people,
  `PUT`/`DELETE /instances/{id}/blocklist/{jid}` blocks and unblocks.
- Privacy: `GET`/`PUT /instances/{id}/privacy` reads and changes who sees the last seen, online,
  profile photo and about, read receipts, who may add the number to groups, and the silencing of
  unknown callers.
- Events `chat.update`, `blocklist.update` and `privacy.update`, for changes made on the phone
  (and, for chats, through the API too).
- MCP tools `get_chat`, `update_chat`, `list_blocked` and `get_privacy`.
- Dashboard: Privacy and Blocked, in the Number section.
- Limited keys: `read` reads chat states, the blocklist and the privacy settings; `send` also
  archives, pins, mutes and marks chats as unread.

## [0.12.0] - 2026-12-23

### Added
- Locations: `POST /instances/{id}/messages/location` (both modes; `url` in Web mode only).
- Polls: `POST /instances/{id}/messages/poll` (Web mode). Votes on any poll the number sent or
  received are decrypted and sent as the new `poll.vote` event, with the options chosen by name
  (polls are remembered for 30 days in the new `fz_polls` table; older ones carry the option
  hashes).
- Status (24-hour stories): `POST /instances/{id}/status` posts text (background color and font),
  image or video statuses, `DELETE /instances/{id}/status/{messageId}` removes one (Web mode).
- Own profile: `GET`/`PUT /instances/{id}/profile` reads and changes the name and about text (Web
  mode) or the about text and business details (Cloud API mode);
  `PUT`/`DELETE /instances/{id}/profile/photo` changes the photo (Web mode).
- MCP tools `send_location`, `send_poll` and `get_profile`.
- Dashboard: Edit profile and Post a status, in the Number section.

## [0.11.0] - 2026-12-23

### Added
- Opt-out list per instance. While a contact is on it, every new message to them (text, media,
  contact cards, templates, buttons, lists) answers `409` and nothing is sent; reactions, edits,
  deletions and groups are not affected. Brazilian mobile numbers match with and without the ninth
  digit, and a phone number and its LID count as one person. `GET`/`POST
  /instances/{id}/optouts` and `DELETE /instances/{id}/optouts/{chat}` manage it; every change
  sends an `optout.update` event.
- Stop words: with the new `optOut` setting, a contact who sends a stop word alone (`parar`,
  `sair`, `stop`… by default; `optOutWords`) joins the list and an opt-in word (`voltar`, `start`;
  `optInWords`) takes them off, with optional confirmations (`optOutReply`, `optInReply`).
- Send log: `GET /instances/{id}/sends` lists every message the API sent (who, when, kind,
  `sent`/`delivered`/`read`/`played`/`failed`/`blocked`, the error), never the content, kept
  `SEND_LOG_DAYS` days (default 30; `0` turns it off). Automatic replies are marked `auto`.
- Dashboard: an Opt-out section (stop words and the list, with add and remove) and a Send log
  with status and number filters.

## [0.10.1] - 2026-12-23

### Added
- Dashboard: a Templates section on Cloud API instances, to list the account's templates (with a
  status filter), submit a new one (header, text with variables and their examples, footer, quick
  reply buttons), send an approved one, asking for the values it needs, and delete one.

## [0.10.0] - 2026-12-23

### Added
- Cloud API mode: an instance can use a phone number of Meta's official WhatsApp Business Platform
  instead of a linked device, behind the same routes and events. `GET`/`PUT`/`DELETE
  /instances/{id}/cloud` configure it (phone number ID, access token, app secret; Meta is asked
  for the number's details first, so a wrong token is refused at once). Meta's webhooks arrive at
  `/cloud/{id}/webhook`, checked with the app secret; one app can send all its numbers to one URL.
  Text, media, reactions, read receipts and media download work as in Web mode; groups, labels,
  calls, editing and the other device-only routes answer `409`.
- `POST /instances/{id}/messages/template`: send an approved template (Cloud API mode).
- Free-form messages to a contact known to have last written more than 24 hours ago are refused
  with `422` instead of being accepted by Meta and failing later.
- `message.received` in Cloud API mode: `button_reply`, `list_reply` and `flow_reply` with `reply`,
  `referral` for click-to-WhatsApp ads, `media.id`. `message.status` gains `sent` and `failed`
  (with Meta's `errors`).
- `POST /instances/{id}/messages/buttons` and `/messages/list`: reply buttons (up to three) and
  lists (up to ten rows in sections), checked against WhatsApp's limits before sending (Cloud API
  mode; Web mode answers `409`).
- Template management: `GET`/`POST /instances/{id}/templates`, `PUT`/`DELETE
  /instances/{id}/templates/{template}` list, submit, edit and delete the account's templates
  (needs `wabaId`). Meta's review arrives as the `template.status` event.
- Errors from Meta carry `metaCode`.
- `provider` (`web` or `cloud`) and `cloud` in the instance.
- `CLOUD_GRAPH_VERSION` (default `v23.0`).
- MCP tools `send_template`, `send_buttons`, `send_list` and `list_templates`.
- Dashboard: a Cloud API tab when connecting, and the callback URL and verify token to paste in
  the Meta app.
- Documentation: a Cloud API mode guide.

### Changed
- In `message.received`, `media` leaves out the fields it does not have (`directPath`, `mediaKey`,
  `fileSha256`, `fileEncSha256` are absent in Cloud API mode; Web mode always has them).

## [0.9.0] - 2026-12-22

### Added
- WhatsApp Business labels: `GET`/`POST /instances/{id}/labels`, `PUT`/`DELETE
  /instances/{id}/labels/{labelId}`, `GET`/`POST /instances/{id}/labels/{labelId}/chats`,
  `POST /instances/{id}/labels/{labelId}/messages`, `GET /instances/{id}/chats/{jid}/labels` and
  `POST /instances/{id}/labels/sync`. Changes appear on the phone and on the other linked devices.
  The API keeps a copy of the labels, read in full after linking (or once, about a minute after
  connecting, for numbers linked before) and kept up to date by every change.
- Events `label.update`, `label.chat` and `label.message` for changes made on the phone, on other
  devices or through the API.
- MCP tools `list_labels`, `get_chat_labels` and `label_chat`.
- Dashboard: the labels of each number on the instance page, with create, delete and read again.
- Documentation: a Labels guide.

### Fixed
- Dashboard: the refresh button spins and confirms; before, a click showed nothing (the list
  already refreshes every few seconds) and looked broken.

## [0.8.0] - 2026-12-22

### Added
- Limited keys: extra keys of an instance that can only read (`read`) or read and send (`send`),
  optionally only some chats (phone numbers or group JIDs). `GET`/`POST /instances/{id}/keys` and
  `DELETE /instances/{id}/keys/{keyId}`, with the instance key or the admin key; up to 20 per
  instance, shown once, stored as a hash, last use recorded. A key limited to some chats is refused
  on other chats, sees only their events in the live monitor and only those groups in the group
  list. Over MCP, a limited key gets only the tools its access allows. The dashboard manages them
  on the instance page.
- `GET /instances/{id}/webhook`: the webhook URL, whether it has a secret, and the pending and
  failed counts.
- `PUBLIC_URL` is used: `GET /` reports it with the docs address, and the dashboard shows it as the
  API and MCP address (behind a proxy the browser's address may not be the one clients use).

### Changed
- `PUT /instances/{id}/settings` changes only the fields sent; before, a field left out went back
  to its default.
- `POST /instances/{id}/contacts/check` no longer counts toward the daily sending limits or the
  pause after failures, and is not refused by them: it still follows the pace (interval, per
  minute and per hour) and waits its turn in the queue.

### Fixed
- WhatsApp rate limiting a group action (`429`) now carries `Retry-After: 60` and `retryAfter`,
  like a refusal by the sending limits.

## [0.7.0] - 2026-12-22

### Added
- Documentation page served by the API at `/docs/`: the complete reference of every route, request,
  response and webhook event, with examples, plus guides, in English and Portuguese (Brazil). The
  OpenAPI 3.1 file is at `/docs/openapi.json`.
- Global webhook (admin key): `GET`/`PUT /webhook` sets one URL that receives the events of every
  instance, in addition to each instance's own webhook, with its own secret, outbox and retries;
  `GET /webhook/failures` and `POST /webhook/failures/retry|discard` for the events that gave up.
- Live event monitor with Server-Sent Events: `GET /instances/{id}/events` and `GET /events`
  (admin), the same JSON a webhook receives, even when no webhook is set. The last 50 events of
  each instance are kept in memory and replayed first (`?history=0` skips them).
- MCP server at `POST /mcp` (Model Context Protocol, Streamable HTTP): AI agents use the API as
  tools — send text and media, react, edit, delete, check numbers, mark as read, typing, groups.
  Every tool runs the matching REST route, so the same validation and sending limits apply.
- `GET /metrics` (admin key) in the Prometheus text format: instances by status, sending activity,
  webhook queues, events by name and database health. No message content, no phone numbers.
- Dashboard: an **Events** page with the live monitor, a global webhook form and the MCP
  connection settings in Administration, links to the documentation page.
- `DB_CONNECT_TIMEOUT_SECONDS` (default 120): at start the server waits for the database instead of
  exiting at once.

### Fixed
- A pairing request that times out answers 504 instead of 500 "internal error".
- Retrying or discarding failed webhook events accepts an empty body sent in chunks.
- Failed webhook events carry the `instance` they came from (useful in the global webhook's list).

## [0.6.3] - 2026-12-22

### Changed
- Dashboard uses the FireZAP logo in the header and as the tab icon.

## [0.6.2] - 2026-12-21

### Added
- Video notes arrive as `video` with `media.videoNote` and can be downloaded.
- Live locations arrive as `location` with `location.live` (the starting point only).
- Polls (all versions) arrive as `poll` with `{name, options, selectable}`; events and group
  invites arrive as `event` and `group_invite` with the name in `text`.
- Anything still unknown arrives as `other` with the WhatsApp field name in `rawType`.

### Changed
- Encrypted poll votes and event answers, encrypted reactions, album headers and pin changes are no
  longer delivered as messages.

## [0.6.1] - 2026-12-21

### Added
- `DEVICE_NAME` (default "FireZAP"): the name the phone shows under Linked devices, instead of
  "Other device". Numbers already linked keep their old name until linked again.

## [0.6.0] - 2026-12-21

### Added
- New dashboard: instance list with counters, search, filters, sorting, bulk actions and profile
  photos (numbers masked by default); an instance page; an Administration page.
- `POST /instances/{id}/key` (admin) issues a new API key for an instance (shown once).
- `GET /instances` returns `profileName`, `businessName` and `business`.

## [0.5.2] - 2026-12-20

### Added
- Received contact cards carry `contacts: [{name, vcard}]`; messages with several contacts arrive
  as `contacts` instead of `other`.
- Locations carry `{latitude, longitude, name, address, url}`.

## [0.5.1] - 2026-12-20

### Added
- Mentions in text and media to groups: `"mentions": "all"` or a list of numbers.
- Stickers (WebP, static or animated).
- Edit, delete and react by message id alone for messages this number sent in the last 3 days.
- Reject a call by its id alone.

## [0.5.0] - 2026-12-20

### Added
- "Typing…" and "recording audio…" (`POST /chats/presence`) and mark as read (`POST /chats/read`).
- Calls: `call.update` webhook, `POST /calls/reject` and automatic rejection with an optional
  message (`GET`/`PUT /settings`).
- Contact cards (`POST /messages/contact`), profile photos of contacts, groups and channels, group
  photo change, group invite preview.
- Communities (create, list and link groups) and Channels (list, post text and media).

### Fixed
- The subscriber count of a channel is shown only for owners and admins.

## [0.4.0] - 2026-11-23

### Added
- Web dashboard in English and Portuguese (Brazil), built into the binary.
- One-command installer for Linux with automatic HTTPS, and a published Docker image for amd64 and
  arm64.
- Daily sending limits by the age of the link, a separate limit for first messages to new chats,
  and a pause after failed sends in a row (`send.paused` event).
- Webhook outbox: events survive restarts and receiver downtime, are retried for about 1 h 40 min,
  and the ones that give up can be listed, sent again or discarded. Every event has an `id`.
- `POST /contacts/check`; sends go to the number WhatsApp really has (Brazilian ninth digit).

## [0.3.0] - 2026-11-13

### Added
- Groups: create, read, update, participants (add, remove, promote, demote), invite links, join and
  leave; `group.update` webhook.

## [0.2.0] - 2026-11-13

### Added
- Media: receive with download, send by URL or base64 (images, video, audio, voice notes,
  documents).
- Reactions, `played` receipts, replies, edit and delete for everyone.
- Per-instance send queue with per-minute and per-hour limits (429 with `Retry-After`).

## [0.1.0] - 2026-11-10

### Added
- Instances with QR code or pairing code, sessions stored in PostgreSQL.
- Text messages, `message.received`, `message.status` and `connection.update` webhooks signed with
  HMAC-SHA256, admin key and per-instance API keys (stored as hashes).
- `chatType` in `message.received`; `senderPn`/`chatPn` with the phone number when WhatsApp uses a
  LID; webhook address policy against SSRF.

[0.18.0]: https://github.com/firezaprepo/firezap-api/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/firezaprepo/firezap-api/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/firezaprepo/firezap-api/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/firezaprepo/firezap-api/compare/v0.14.1...v0.15.0
[0.14.1]: https://github.com/firezaprepo/firezap-api/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/firezaprepo/firezap-api/compare/v0.13.2...v0.14.0
[0.13.2]: https://github.com/firezaprepo/firezap-api/compare/v0.13.1...v0.13.2
[0.13.1]: https://github.com/firezaprepo/firezap-api/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/firezaprepo/firezap-api/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/firezaprepo/firezap-api/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/firezaprepo/firezap-api/compare/v0.10.1...v0.11.0
[0.10.1]: https://github.com/firezaprepo/firezap-api/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/firezaprepo/firezap-api/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/firezaprepo/firezap-api/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/firezaprepo/firezap-api/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/firezaprepo/firezap-api/compare/v0.6.3...v0.7.0
[0.6.3]: https://github.com/firezaprepo/firezap-api/compare/v0.6.2...v0.6.3
[0.6.2]: https://github.com/firezaprepo/firezap-api/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/firezaprepo/firezap-api/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/firezaprepo/firezap-api/compare/v0.5.2...v0.6.0
[0.5.2]: https://github.com/firezaprepo/firezap-api/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/firezaprepo/firezap-api/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/firezaprepo/firezap-api/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/firezaprepo/firezap-api/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/firezaprepo/firezap-api/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/firezaprepo/firezap-api/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/firezaprepo/firezap-api/releases/tag/v0.1.0
