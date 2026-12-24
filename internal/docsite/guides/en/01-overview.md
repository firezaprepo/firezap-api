# FireZAP API

FireZAP API is an open-source HTTP API that connects WhatsApp numbers to your own systems. You
run it on your own server, your data stays with you, and your code talks to it with plain HTTP
and JSON.

It connects as a **linked device**, the same way WhatsApp Web does (multi-device protocol,
through the [whatsmeow](https://github.com/tulir/whatsmeow) library). You link a number once with
a QR code or a pairing code; the session is stored in the database and survives restarts.

## One process, many numbers

Each WhatsApp number is an **instance**. One server runs as many instances as you need, each one
isolated: its own connection, its own send queue and limits, its own key and webhook. A number
that is slow, disconnected or banned never holds back the others.

## What you can do

- **Connect** numbers by QR code or pairing code, see their status, unlink them.
- **Send** text, images, video, audio and voice notes, documents, stickers and contact cards;
  reply, mention group members, react, edit and delete for everyone.
- **Receive** every message and receipt through **webhooks** (per instance, and a global one for
  the whole server) or watch them live in the **event monitor**.
- **Groups and communities**: create, change settings and photo, manage members, invite links.
- **Channels**: list the channels a number follows or owns, and post to the ones it manages.
- **Calls**: be told about calls and decline them, one by one or automatically.
- **MCP**: let AI assistants use the API as tools.

The API keeps no message history: it delivers events and forgets them. It is not an inbox or a
CRM; it is the layer your inbox, CRM, chatbot or automation is built on.

## Addresses

Everything is served by the same process and port (`HTTP_PORT`, 8080 by default; put it behind
HTTPS):

| Address | What |
|---|---|
| `https://api.example.com/` | The API. `GET /` answers the name and version. |
| `https://api.example.com/dashboard/` | The web dashboard (sign in with the admin key). |
| `https://api.example.com/docs/` | This page: guides and the full API reference. |
| `https://api.example.com/docs/openapi.json` | The OpenAPI 3.1 document, for code generators and API tools. |

In the examples, `api.example.com` stands for your server.

## Requests and answers

- Request bodies are JSON (`Content-Type: application/json`), up to 1 MB (media bodies may be
  larger, see `MEDIA_MAX_MB`). Unknown fields are refused with `400`, so a typo does not go
  unnoticed.
- Answers are JSON, except the file download (`POST /instances/{id}/media/download`) and the
  event stream (`text/event-stream`).
- Errors always answer `{"error": "message", "code": "name"}` with a meaningful HTTP status: see [Errors](08-errors.md).
- Times are RFC 3339 in UTC (`2026-12-22T14:03:10Z`).
- Every request carries `Authorization: Bearer <key>`: see [Authentication](03-authentication.md).

## Phone numbers and JIDs

Wherever a recipient is expected (`to`, `chat`), send the phone number with country code in any
format (`5511900000001`, `+55 (11) 90000-0001`) or a WhatsApp JID: a person
(`5511900000001@s.whatsapp.net` or a LID such as `100000000000001@lid`), a group
(`120363000000000001@g.us`) or a channel (`…@newsletter`).

Before sending to a phone number, the API asks WhatsApp which form of it exists. Brazilian
mobile numbers are tried **with and without the ninth digit**, since many accounts still use the
eight-digit form; the answer's `to` says where the message really went. See the
[Glossary](09-glossary.md) for LID, PN and the other terms.

## Next steps

1. [Quick start](02-quickstart.md): create an instance, link a number, send and receive.
2. [Webhooks and events](04-webhooks-and-events.md): every event and how to verify it.
3. [Sending limits](06-sending-limits.md): how the API protects the number's reputation.
4. The API reference, in the menu, has every route with examples.

> FireZAP API is not affiliated with, endorsed by or connected to WhatsApp or Meta. A linked
> device is not an official WhatsApp product, and WhatsApp may restrict numbers that break its
> terms, especially for unsolicited bulk messages. Only message people who asked to hear from you.
