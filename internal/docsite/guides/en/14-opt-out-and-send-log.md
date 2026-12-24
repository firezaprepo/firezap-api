# Opt-out and send log

Two features to keep a record of consent and of what was sent, for your own control and for
privacy laws such as the LGPD and the GDPR. Both work the same way in Web mode and in Cloud API
mode.

## Opt-out list

Each instance has a list of contacts who asked not to receive messages. While a contact is on it,
**every new message to them is refused**: text, media, contact cards, templates, buttons and
lists answer `409` and nothing is sent, even when it is a reply to something they wrote.
Reactions, edits and deletions of messages already sent still go through, and groups are never
affected.

Brazilian mobile numbers are matched with and without the ninth digit, and in Web mode the
contact's phone number and LID count as the same person.

### Stop words

With the `optOut` setting on, a contact who sends a **stop word** alone in a private chat joins
the list, and one who sends an **opt-in word** leaves it:

```bash
curl -X PUT https://api.example.com/instances/store/settings \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"optOut": true, "optOutReply": "Done: you will not receive more messages. Send VOLTAR to change your mind.", "optInReply": "Welcome back!"}'
```

| Setting | Default | What it does |
|---|---|---|
| `optOut` | `false` | Listen for the words. The list itself always applies, on or off. |
| `optOutWords` | `parar`, `pare`, `sair`, `stop`, `descadastrar`, `unsubscribe` | Words that put the contact on the list (up to 20, 40 characters each). |
| `optOutReply` | empty | Sent once, right after the contact joins the list. Empty sends nothing. |
| `optInWords` | `voltar`, `start` | Words that take the contact off the list. |
| `optInReply` | empty | Sent once, right after the contact leaves the list. |

The whole message must be the word: case, accents, punctuation and extra spaces are ignored, so
`Parar!` counts and `please stop sending` does not. An empty list of words uses the defaults; a
word cannot be in both lists. The confirmations are automatic replies: they go through the sending
limits like any message and appear in the send log as `auto`. A contact gets at most 3
confirmations an hour: one who keeps switching between the words is still put on and taken off the
list each time, but no longer answered.

### Managing the list

| Method | Route | What it does |
|---|---|---|
| `GET` | `/instances/{id}/optouts` | The list, newest first: `{"optOuts": […], "total": 2}` |
| `POST` | `/instances/{id}/optouts` | Add a contact: `{"chat": "5511900000001"}` (for example someone who asked by phone or e-mail) |
| `DELETE` | `/instances/{id}/optouts/{chat}` | Take a contact off the list (`404` if they are not on it) |

Each entry tells how it got there:

```json
{ "chat": "5511900000001@s.whatsapp.net", "alt": "100000000000001@lid", "source": "keyword", "word": "parar", "createdAt": "2026-12-23T14:03:10Z" }
```

`source` is `keyword` (the contact sent `word`) or `api` (added by request). In Cloud API mode
`chat` is the phone number in digits. The list is kept until you remove an entry or delete the
instance.

Every change sends an `optout.update` event:

```json
{ "chat": "5511900000001@s.whatsapp.net", "chatPn": "5511900000001@s.whatsapp.net", "alt": "100000000000001@lid", "optedOut": true, "source": "keyword", "word": "parar" }
```

Use it to mark the contact in your own system, so your campaigns skip them before they reach the
API.

## Send log

The API keeps a record of every message it sends: when, to whom, what kind, and what became of it.
**The content is not kept**, only the facts.

```bash
curl "https://api.example.com/instances/store/sends?status=failed&limit=50" \
  -H "Authorization: Bearer $KEY"
```

```json
{
  "sends": [
    { "id": 812, "messageId": "3EB0C767D26A1D8E2F9B", "chat": "5511900000001@s.whatsapp.net", "kind": "text", "source": "api", "status": "read", "createdAt": "2026-12-23T14:03:10Z", "updatedAt": "2026-12-23T14:05:42Z" }
  ],
  "next": "811"
}
```

| Field | Meaning |
|---|---|
| `status` | `sent`, then `delivered`, `read` and `played` (voice notes and videos) as the receipts arrive; `failed` when WhatsApp or Meta refused it (`error` says why); `blocked` when the contact is on the opt-out list. |
| `source` | `api` for messages you asked for, `auto` for automatic replies of the API (opt-out confirmations, the message after rejecting a call). |
| `kind` | `text`, `image`, `video`, `audio`, `document`, `sticker`, `contact` or `contacts`, `reaction`, `edit`, `revoke` (deleted), `template`, `buttons`, `list`… |

Filters: `status`, `chat` (a phone number, matched with and without the ninth digit, or a JID),
`limit` (1 to 200, default 50) and `before` (pass the `next` of the previous page to read older
entries; there are no more when `next` is absent).

The log keeps `SEND_LOG_DAYS` days (default `30`, up to `365`). `SEND_LOG_DAYS=0` turns it off:
nothing is written and `GET /sends` answers `409`.

## Access

The opt-out list and the send log need the instance key or the admin key: a limited key cannot
read or change them. In the dashboard, open an instance: the **Opt-out** section configures the
words and shows the list, and **Send log** is in the **Sent** section.
