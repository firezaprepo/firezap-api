# Chats, blocking and privacy

Three groups of routes for the number itself, all in Web mode (an instance in Cloud API mode
answers `409`: the Cloud API has no chat list, blocklist or privacy settings).

## Organizing chats

`PATCH /instances/{id}/chats/{jid}` archives, pins, mutes or marks a chat as unread on the
number's own devices, as the phone does. The other person sees nothing. Send only what changes;
several fields may go together:

```bash
# pin and mute for 8 hours
curl -X PATCH https://api.example.com/instances/store/chats/5511900000002 \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"pinned": true, "muted": true, "muteHours": 8}'

# archive
curl -X PATCH https://api.example.com/instances/store/chats/5511900000002 \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"archived": true}'
```

| Field | What it does |
|---|---|
| `archived` | `true` archives (and unpins), `false` unarchives. |
| `pinned` | `true` pins, `false` unpins. WhatsApp keeps at most 3 pinned chats. |
| `muted` | `true` mutes notifications, `false` unmutes. |
| `muteHours` | With `muted: true`: unmute after 1 to 8760 hours. Leave it out to mute forever. |
| `unread` | `true` puts the unread badge on the chat, `false` takes it off. No read receipts either way. |

The answer is the chat's state after the change. `GET /instances/{id}/chats/{jid}` reads it at
any time:

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "archived": false, "pinned": true, "muted": true, "mutedUntil": "2026-12-24T02:00:00Z" }
```

`chat` is the chat as WhatsApp keeps it — a LID once the account's chats moved to LIDs — and
`chatPn` its phone number. `mutedUntil` is absent while muted forever.

`unread` is not `POST /chats/read`: that one sends read receipts (blue ticks) to the sender;
`unread: false` only clears the badge on the number's devices.

`DELETE /instances/{id}/chats/{jid}` deletes a chat and its messages from the number's devices
(the phone included); the other person keeps theirs. `?media=1` deletes the files received in
it from the phone too. A new message brings the chat back.

None of these are messages: they do not count in the daily limits, but they go through the
instance's queue so WhatsApp is not hammered.

## Blocking

```bash
# list
curl https://api.example.com/instances/store/blocklist -H "Authorization: Bearer $KEY"

# block
curl -X PUT https://api.example.com/instances/store/blocklist/5511900000002 -H "Authorization: Bearer $KEY"

# unblock
curl -X DELETE https://api.example.com/instances/store/blocklist/5511900000002 -H "Authorization: Bearer $KEY"
```

A blocked person's messages and calls stop arriving, and they stop seeing the number's last
seen, online, photo, about and statuses. Only people can be blocked (a group answers `400`).
Brazilian mobiles are found with and without the ninth digit. WhatsApp lists blocked people by
LID; `chatPn` carries the phone number when it is known.

## Privacy

`GET /instances/{id}/privacy` reads the number's privacy settings and `PUT` changes some of them:

```bash
curl -X PUT https://api.example.com/instances/store/privacy \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"lastSeen": "contacts", "groupAdd": "contacts"}'
```

| Setting | Values |
|---|---|
| `lastSeen` | `all`, `contacts`, `contact_blacklist`, `none` |
| `online` | `all`, `match_last_seen` (same as last seen) |
| `profilePhoto` | `all`, `contacts`, `contact_blacklist`, `none` |
| `about` | `all`, `contacts`, `contact_blacklist`, `none` |
| `readReceipts` | `all`, `none` (the number also stops seeing other people's) |
| `groupAdd` | `all`, `contacts`, `contact_blacklist`, `none` |
| `callAdd` | `all`, `known` (silence unknown callers) |

`contact_blacklist` is "my contacts except…": the exceptions are chosen on the phone. Every value
is checked before anything is sent, and the answer has all the settings as they are now.

## Events

| Event | When |
|---|---|
| `chat.update` | A chat was archived, pinned, muted, marked as read or unread, cleared or deleted — on the phone, on another device or through the API. Carries `chat`, `chatPn` and the field that changed. |
| `blocklist.update` | Someone was blocked or unblocked on the phone or another device: `chat`, `chatPn`, `blocked`. One event per person. WhatsApp often only says "the list changed": the API then reads the list and compares it with the last one it saw. `reload: true` (no chat) comes only when it had none to compare with: read the list again. |
| `privacy.update` | Privacy settings changed on the phone or another device: `changed` (the names) and `settings` (all of them). |

## Limited keys

| Route | Needs |
|---|---|
| `GET /chats/{jid}`, `GET /blocklist`, `GET /privacy` | `read` |
| `PATCH /chats/{jid}` | `send` |
| `DELETE /chats/{jid}`, blocking, changing privacy | the instance's own key |

A key limited to some chats only reaches those chats, and sees only those in the blocklist.
