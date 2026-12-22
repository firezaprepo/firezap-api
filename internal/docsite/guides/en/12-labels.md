# Labels (WhatsApp Business)

WhatsApp Business lets a number sort its chats with colored labels ("New customer", "Pending
payment", "VIP"…). The API reads them, changes them and puts them on chats and messages, and
everything it does shows up on the phone and on the other linked devices, as if it had been done
there.

## Where the labels come from

WhatsApp has no "list the labels" call. Labels live in the account's app state (where pins,
mutes and archives live too) and reach a linked device as changes. The API keeps its own copy in
the database and updates it with every change:

- **A number linked with this version or later** gets every label in the first sync after
  linking.
- **A number linked before** gets a full read of its labels about a minute after it connects.
- After that, each change, on the phone or through the API, updates the copy and is sent as an
  event (see below).

`GET /instances/{id}/labels` answers from that copy, even while the number is offline.
`syncedAt` says when every label was last read from WhatsApp; it is `null` until the first read
finishes. While it is `null`, routes that change labels answer `409` with `retryAfter`: a new
label takes the next free id, and guessing it without the full list could overwrite a label.

If the copy ever looks wrong, `POST /instances/{id}/labels/sync` reads everything again. It reads
the account's whole app state, so do not call it routinely.

## Managing labels

```bash
# List
curl https://api.example.com/instances/my-number/labels \
  -H "Authorization: Bearer $INSTANCE_KEY"

# Create (color: 0 to 19, the 20 colors of WhatsApp Business, by position)
curl -X POST https://api.example.com/instances/my-number/labels \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Waiting for payment", "color": 3}'

# Rename or recolor (only the fields sent change)
curl -X PUT https://api.example.com/instances/my-number/labels/6 \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Payment pending"}'

# Delete (it also comes off every chat)
curl -X DELETE https://api.example.com/instances/my-number/labels/6 \
  -H "Authorization: Bearer $INSTANCE_KEY"
```

Labels WhatsApp Business creates by itself carry `type: "predefined"` and a `predefinedId`;
renaming them keeps that. On a personal account the list may hold WhatsApp's chat lists
(`unread`, `groups`, `favorites`…), which use the same mechanism.

## Labeling chats and messages

```bash
# Put label 5 on a chat
curl -X POST https://api.example.com/instances/my-number/labels/5/chats \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"chat": "5511900000001"}'

# Take it off
curl -X POST https://api.example.com/instances/my-number/labels/5/chats \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"chat": "5511900000001", "labeled": false}'

# Labels of one chat, and chats with one label
curl https://api.example.com/instances/my-number/chats/5511900000001/labels -H "Authorization: Bearer $INSTANCE_KEY"
curl https://api.example.com/instances/my-number/labels/5/chats -H "Authorization: Bearer $INSTANCE_KEY"
```

`chat` takes a phone number (with or without the Brazilian ninth digit), a group JID or a LID.
WhatsApp keeps a private chat under the account's LID once the account's chats moved to LIDs, so
the answers may show `chat` as a LID, with `chatPn` carrying the phone number.

`POST /instances/{id}/labels/{labelId}/messages` labels one message, with the `chat` and
`messageId` of its `message.received` event.

Labeling is not a message: it does not go through the sending queue or count toward the sending
limits.

## Events

| Event | When |
|---|---|
| `label.update` | A label was created, renamed, recolored or deleted (`deleted: true`). |
| `label.chat` | A chat got a label (`labeled: true`) or lost it. |
| `label.message` | A message got or lost a label. |

They come from changes on the phone, on other linked devices and through the API. The first read
of the labels is stored without sending events. See
[Webhooks and events](04-webhooks-and-events.md).

## Keys

Listing labels and reading which chats carry them needs a key with `read` access; labeling chats
and messages needs `send`; creating, renaming, deleting and reading everything again need the
instance key (or the admin key). A [limited key](03-authentication.md#limited-keys) restricted to
some chats only labels those chats and only sees them in the label's chat list.
