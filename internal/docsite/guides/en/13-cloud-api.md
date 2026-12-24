# Cloud API mode

An instance reaches WhatsApp in one of two ways:

- **Web mode** (the default): the number is linked as a device, like WhatsApp Web, with a QR code
  or a pairing code.
- **Cloud API mode**: the instance uses a phone number of Meta's official WhatsApp Business
  Platform. Nothing is linked: the API calls Meta's Graph API with your access token, and Meta
  sends the messages it receives to a webhook of the API.

Your integration uses the same routes and receives the same events in both modes. Moving a number
to the Cloud API keeps the instance's API key, limited keys and webhook.

Use the Cloud API when you need Meta's guarantees: no risk of a ban for using an unofficial
client, high volume, templates to start conversations, and a green check for verified businesses.
In exchange, Meta charges for template conversations and only delivers free-form messages within
24 hours of the contact's last message.

## What you need from Meta

1. A Meta app of type **Business** with the **WhatsApp** product added.
2. A **WhatsApp Business Account** with a phone number registered on the Cloud API. Its **phone
   number ID** is on the app's WhatsApp > API Setup page and in WhatsApp Manager.
3. An **access token** of a **system user** of your Business Manager, with the
   `whatsapp_business_messaging` permission (and `whatsapp_business_management` to manage
   templates). The temporary token of the API Setup page works for a first test but expires in a
   day.
4. The app's **app secret** (App settings > Basic). The API uses it to check that webhooks really
   come from Meta.

## Configuring an instance

Create an instance as usual (or use one that has no linked number) and give it the Cloud API
details:

```bash
curl -X PUT https://api.example.com/instances/store/cloud \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"phoneNumberId": "106540352242922", "accessToken": "EAAG…", "appSecret": "0123456789abcdef0123456789abcdef"}'
```

Meta is asked for the number's details first: a wrong id or token is refused at once (`400`),
not on the first send. An instance in Web mode with a linked number answers `409`: log it out
first. The answer carries what to paste in the Meta app:

```json
{
  "phoneNumberId": "106540352242922",
  "displayPhoneNumber": "+55 11 90000-0001",
  "verifiedName": "Example Store",
  "qualityRating": "GREEN",
  "verifyToken": "q2Zx0b8N1d5mH3kT7vR9sW4yA6cE",
  "webhookUrl": "https://api.example.com/cloud/store/webhook",
  "accessTokenSet": true,
  "appSecretSet": true
}
```

In the Meta app, open WhatsApp > Configuration, set the **callback URL** to `webhookUrl` and the
**verify token** to `verifyToken`, save, and **subscribe to the `messages` field**. Without that
subscription Meta accepts the URL and delivers nothing. To hear about template reviews, subscribe
`message_template_status_update` too.

`webhookUrl` comes from `PUBLIC_URL`; set it, or the URL is built from the address your request
came to. Meta only calls `https` addresses.

**One app, several numbers.** An app has one callback URL for all its numbers. Point it to any
of your Cloud API instances of that app: each change goes to the instance of its phone number,
among the instances configured with the same app secret. A number can also have a callback URL
of its own (Meta's per-number webhook override).

`GET /instances/{id}/cloud` shows the configuration again (never the token nor the app secret).
`PUT` with only some fields changes only those: send a new `accessToken` alone to replace an
expired token. `DELETE /instances/{id}/cloud`, or `POST /instances/{id}/logout`, takes the
instance back to Web mode, unlinked.

## Sending

`POST /instances/{id}/messages/text`, `/messages/media` and `/messages/reaction` work as in Web
mode, with two differences:

- **Phone numbers only.** The Cloud API does not reach groups, channels or LIDs.
- **The 24-hour window.** Free-form messages reach a contact only within 24 hours of their last
  message. Outside it, Meta would accept the message and report it failed later; the API answers
  `422` at once when it knows the contact last wrote more than 24 hours ago. A contact the API
  never saw writing (for example one who wrote before the instance was configured) is let through,
  and a closed window then shows up as a `failed` status with code `131047`.

To start or resume a conversation, send a **template** approved in WhatsApp Manager:

```bash
curl -X POST https://api.example.com/instances/store/messages/template \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "name": "order_update",
    "language": "pt_BR",
    "components": [
      {"type": "body", "parameters": [{"type": "text", "text": "Ana"}, {"type": "text", "text": "#1042"}]}
    ]
  }'
```

`components` is passed to Meta as it is, in the
[Cloud API format](https://developers.facebook.com/docs/whatsapp/cloud-api/guides/send-message-templates):
variables, header media and buttons. Leave it out for a template without variables.

A `200` means Meta accepted the message. Whether it was delivered arrives later in
`message.status`.

`POST /instances/{id}/chats/read` sends one read receipt, for the newest message: WhatsApp marks
every earlier message of the chat with it.

## Buttons and lists

The Cloud API delivers interactive messages officially (linked devices do not get them, so Web
mode answers `409`). Like any free-form message, they reach a contact only within the 24-hour
window.

**Reply buttons**, up to three:

```bash
curl -X POST https://api.example.com/instances/store/messages/buttons \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "header": "Order #1042",
    "text": "Can we deliver tomorrow morning?",
    "footer": "Example Store",
    "buttons": [{"id": "deliver-yes", "title": "Yes"}, {"id": "deliver-later", "title": "Another day"}]
  }'
```

**A list**, a button that opens up to ten options in sections:

```bash
curl -X POST https://api.example.com/instances/store/messages/list \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "text": "Pick a time for your visit",
    "button": "See times",
    "sections": [
      {"title": "Morning", "rows": [{"id": "t09", "title": "09:00"}, {"id": "t10", "title": "10:00"}]},
      {"title": "Afternoon", "rows": [{"id": "t14", "title": "14:00", "description": "Last slot of the day"}]}
    ]
  }'
```

The choice arrives as `message.received` with type `button_reply` or `list_reply`, the option's
title in `text` and its `id` in `reply.id`. WhatsApp's limits are checked before sending (`400`
with the field that is too long): button titles up to 20 characters, list rows up to 24 (and 72
for the description), text up to 1024, header and footer up to 60.

## Managing templates

Templates belong to the WhatsApp Business Account, so the instance needs its `wabaId` (send it
in `PUT /instances/{id}/cloud`) and the access token needs `whatsapp_business_management`.

| Route | What it does |
|---|---|
| `GET /instances/{id}/templates` | Lists the templates, 100 per page (`?status=APPROVED`, `?name=`, `?after=` with `next`). |
| `POST /instances/{id}/templates` | Submits a new template for review. |
| `PUT /instances/{id}/templates/{templateId}` | Changes its components or category. |
| `DELETE /instances/{id}/templates/{name}` | Deletes it in every language (`?id=` deletes one language). |

```bash
curl -X POST https://api.example.com/instances/store/templates \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "name": "order_update",
    "language": "pt_BR",
    "category": "UTILITY",
    "components": [
      {"type": "BODY", "text": "Hi {{1}}, your order {{2}} is on the way.", "example": {"body_text": [["Ana", "#1042"]]}},
      {"type": "BUTTONS", "buttons": [{"type": "QUICK_REPLY", "text": "Track"}]}
    ]
  }'
```

`components` follows Meta's format (variables need an `example`). A new template usually starts
`PENDING`. Meta's decision arrives as a `template.status` event, as long as the app is subscribed
to the `message_template_status_update` field, next to `messages`. Listing needs `read` access;
creating, editing and deleting need the instance key or the admin key.

The dashboard does the same on the instance page, in **Templates**: list and filter, submit a new
template, send an approved one (it asks for the values of the variables) and delete.

## Receiving

Messages arrive as `message.received` and delivery updates as `message.status`, as in Web mode.
In Cloud API mode:

- Every chat is private: `chat`, `chatPn`, `sender` and `senderPn` are the contact's
  phone-number JID.
- `media` carries an `id` instead of `directPath` and the keys. Send it back unchanged to
  `POST /instances/{id}/media/download`. Download files soon: Meta does not keep them forever.
- Replies to buttons and lists arrive as `button_reply`, `list_reply` and `flow_reply`, with the
  choice in `reply`.
- `referral` carries the ad or post the person came from (click-to-WhatsApp ads).
- `message.status` also has `sent` and `failed`. A `failed` status carries `errors` with Meta's
  code and message.
- Messages typed on the phone or in the WhatsApp Business app are not delivered (the Cloud API
  does not send them).

Meta may send the same webhook more than once: the API delivers each message once.

## What is not available

The Cloud API has no linked device, so these answer `409`: QR code and pairing code, groups and
communities, channels, labels, calls, editing and deleting messages, "typing…", profile photos,
checking numbers and contact cards. Mentions are refused (`400`).

## Errors from Meta

When Meta refuses a request, the answer carries Meta's code in `metaCode`:

| Status | `metaCode` | Meaning |
|---|---|---|
| `502` | `190` | The access token was refused (expired or revoked). The instance goes offline until a new token is given. |
| `422` | `131047` | Outside the 24-hour window: send a template. |
| `422` | `131026` | The message could not be delivered (for example the number is not on WhatsApp). |
| `400` | `132000`–`132999` | Template problem: unknown name, wrong language or wrong parameters. |
| `429` | `130429`, `131056` | Too many messages: wait `retryAfter` seconds. |

The full list is in Meta's
[error codes page](https://developers.facebook.com/docs/whatsapp/cloud-api/support/error-codes).

## Limits

The sending limits of Web mode (pace, daily schedule, first messages, pause after failures) do not
apply: they protect a linked number from WhatsApp's anti-abuse, which an official number does not
need. Meta applies its own messaging limits and quality rating instead (`qualityRating` in the
configuration). Sends still show in the dashboard's counters.

## Security

- The access token and the app secret are stored in the API's database, encrypted with
  `FZ_DATA_KEY` when it is set (see [Encrypting the Meta secrets](11-configuration.md)), and are
  never shown by the API again. Protect the database, its backups and the `.env`.
- Webhooks without a valid `X-Hub-Signature-256` are refused.
- Only the admin key and the instance's own key reach `/instances/{id}/cloud`. Limited keys
  can send templates (`send` access) but never see the configuration.
