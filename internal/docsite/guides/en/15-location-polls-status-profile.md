# Locations, polls, status and profile

## Locations

`POST /instances/{id}/messages/location` sends a pin on the map. It works in both modes:

```bash
curl -X POST https://api.example.com/instances/store/messages/location \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511900000002", "latitude": -23.5613, "longitude": -46.6565, "name": "Example Store", "address": "Av. Paulista, 1000 - São Paulo"}'
```

`name` and `address` are optional. `url` (a link shown under the place) exists only in Web mode.
`replyTo` makes it a reply, as in a text. Like any new message, it goes through the sending limits
and is refused (`409`) for a contact on the opt-out list.

## Polls

`POST /instances/{id}/messages/poll` sends a poll to a person or a group (Web mode only: the
Cloud API has no polls).

```bash
curl -X POST https://api.example.com/instances/store/messages/poll \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"to": "120363000000000001@g.us", "name": "Which day suits you for the meeting?", "options": ["Monday", "Wednesday", "Friday"], "multiple": false}'
```

A poll has 2 to 12 options, each different from the others and on one line: votes are encrypted
and only carry a fingerprint (SHA-256) of each option chosen, so the text of the option is what
tells them apart. `multiple: true` lets each person pick several options.

Each vote arrives as a `poll.vote` event:

```json
{ "pollId": "3EB0A1B2C3D4E5F60718", "name": "Which day suits you for the meeting?", "chat": "120363000000000001@g.us", "voter": "100000000000002@lid", "voterPn": "5511900000002@s.whatsapp.net", "fromMe": false, "selected": ["Wednesday"], "timestamp": "2026-12-23T15:10:00Z" }
```

- A new vote from the same person **replaces** the earlier one; `selected: []` means they took
  their vote back. Keep the latest vote per `voter` to count the results.
- The API remembers each poll it sends or receives for 30 days, to turn the fingerprints back
  into option names. For a poll it does not know (older, or received before the update), the
  event carries `selectedHashes` (the SHA-256 of each option, in hex) instead of the names.
- Votes on polls created on the phone, and on polls other people send to a group, arrive too.

## Status (stories)

`POST /instances/{id}/status` posts a status (WhatsApp's 24-hour stories), in Web mode:

```bash
# text on a colored background
curl -X POST https://api.example.com/instances/store/status \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"type": "text", "text": "Open today until 10 pm!", "backgroundColor": "#1E3A5F", "font": 0}'

# image or video, with a caption
curl -X POST https://api.example.com/instances/store/status \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"type": "image", "url": "https://files.example.com/promo.jpg", "caption": "New collection"}'
```

| Field | Notes |
|---|---|
| `type` | `text` (default), `image` or `video`. |
| `text` | Text statuses: up to 700 characters. |
| `backgroundColor` | Text statuses: `#RRGGBB` (default `#1E3A5F`). |
| `font` | Text statuses: `0` default, `1` plain, `2` handwriting, `6` bold, `7` script, `8` rounded, `9` extra bold, `10` typewriter. |
| `url` / `base64`, `mimetype`, `caption` | Image (JPEG or PNG) or video (MP4 or 3GP), as in `POST /messages/media`. |

The answer carries the status `id`; `DELETE /instances/{id}/status/{id}` removes it before the 24
hours. A status counts as one message against the sending limits.

Who sees it follows the status privacy set on the phone (my contacts, my contacts except…, only
share with…). The API encrypts the status for the contacts the linked device knows: a contact
saved on the phone very recently may take a while to be included.

Posting a status needs the instance key or the admin key: a limited key cannot, since a status
reaches every contact.

## Profile

`GET /instances/{id}/profile` reads the profile of the instance's own number:

```json
{ "phone": "5511900000001", "name": "Example Store", "about": "Open 9 am to 6 pm", "photo": "https://pps.whatsapp.net/v/…", "business": { "address": "Av. Paulista, 1000", "email": "contact@example.com", "categories": ["Shopping & retail"] } }
```

`PUT /instances/{id}/profile` changes only the fields sent and answers the profile as it is now:

| Field | Web mode | Cloud API mode |
|---|---|---|
| `name` | Yes, up to 25 characters | No (`409`): changed in WhatsApp Manager, where Meta reviews it |
| `about` | Yes, up to 139 characters (WhatsApp refuses an empty one; a single space leaves it blank) | Yes |
| `description`, `address`, `email`, `websites` (up to 2), `vertical` | No (`409`): changed in the WhatsApp Business app | Yes |

`PUT /instances/{id}/profile/photo` (`url` or `base64`, a JPEG or PNG cropped to a square at the
center) and `DELETE /instances/{id}/profile/photo` change the photo in Web mode; in Cloud API
mode the photo is changed in WhatsApp Manager.

Reading the profile works with a limited key with `read` access; changing it needs the instance
key or the admin key. In the dashboard, open a connected instance: **Edit profile** and **Post a
status** are in the **Number** section.
