# MCP (AI assistants)

FireZAP API includes a [Model Context Protocol](https://modelcontextprotocol.io) server, so AI
assistants and agents can use a WhatsApp number as a set of tools: send a message, check a number,
list groups, and so on.

- Endpoint: `POST /mcp`, Streamable HTTP transport with plain JSON answers (no event stream;
  `GET /mcp` answers `405`).
- Protocol versions: `2025-06-18` (preferred), `2025-03-26` and `2024-11-05`.
- Authentication: the same `Authorization: Bearer <key>` as the REST API.

## Which key to use

| Key | What the assistant can do |
|---|---|
| **Instance key** (recommended) | The tools act on that instance only. The assistant cannot see or touch other numbers. |
| **Limited key** (smallest) | Like the instance key, but only the tools its access allows: a `read` key gets `get_instance`, `check_numbers`, `list_groups` and `get_group`; a `send` key also the sending tools. A key limited to some chats only reaches those chats. See [Limited keys](03-authentication.md#limited-keys). |
| **Admin key** | `list_instances` is available, and every other tool requires an `instance` argument. The assistant can reach every number on the server. |

Give an assistant the smallest key that does the job. An instance key that leaks through a prompt
or a log exposes one number; an admin key exposes the whole server.

## Adding it to a client

Clients that speak Streamable HTTP and accept custom headers (Claude Code, for example) take the
URL and the header directly. In a project's `.mcp.json`:

```json
{
  "mcpServers": {
    "firezap": {
      "type": "http",
      "url": "https://api.example.com/mcp",
      "headers": { "Authorization": "Bearer fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" }
    }
  }
}
```

Or from the command line:

```bash
claude mcp add --transport http firezap https://api.example.com/mcp \
  --header "Authorization: Bearer fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
```

For a client that only starts local (stdio) servers, a bridge such as `mcp-remote` can connect it
to the HTTP endpoint:

```json
{
  "mcpServers": {
    "firezap": {
      "command": "npx",
      "args": ["mcp-remote", "https://api.example.com/mcp", "--header", "Authorization: Bearer ${FIREZAP_KEY}"],
      "env": { "FIREZAP_KEY": "fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" }
    }
  }
}
```

Use HTTPS: the key travels in every request.

## Tools

| Tool | Arguments | REST route behind it |
|---|---|---|
| `list_instances` | (admin key only) | `GET /instances` |
| `get_instance` | | `GET /instances/{id}` |
| `send_text` | `to`, `text` | `POST /instances/{id}/messages/text` |
| `send_media` | `to`, `type` (`image`, `video`, `audio`, `document`), `url`, `caption`?, `fileName`? | `POST /instances/{id}/messages/media` |
| `send_reaction` | `chat`, `messageId`, `emoji`, `fromMe`?, `participant`? | `POST /instances/{id}/messages/reaction` |
| `edit_message` | `chat`, `messageId`, `text` | `POST /instances/{id}/messages/edit` |
| `delete_message` | `chat`, `messageId`, `fromMe`?, `participant`? | `POST /instances/{id}/messages/delete` |
| `check_numbers` | `numbers` (list) | `POST /instances/{id}/contacts/check` |
| `mark_read` | `chat`, `messageIds` (list), `participant`? | `POST /instances/{id}/chats/read` |
| `send_presence` | `to`, `state` (`composing`, `recording`, `paused`) | `POST /instances/{id}/chats/presence` |
| `list_groups` | | `GET /instances/{id}/groups` |
| `get_group` | `jid` | `GET /instances/{id}/groups/{jid}` |
| `list_labels` | | `GET /instances/{id}/labels` |
| `get_chat_labels` | `jid` | `GET /instances/{id}/chats/{jid}/labels` |
| `label_chat` | `labelId`, `chat`, `labeled`? | `POST /instances/{id}/labels/{labelId}/chats` |
| `send_template` | `to`, `name`, `language`, `components`? | `POST /instances/{id}/messages/template` |
| `send_buttons` | `to`, `text`, `buttons` (list of `id`, `title`), `header`?, `footer`? | `POST /instances/{id}/messages/buttons` |
| `send_list` | `to`, `text`, `button`, `sections` (list of `title`?, `rows`), `header`?, `footer`? | `POST /instances/{id}/messages/list` |
| `list_templates` | | `GET /instances/{id}/templates` |
| `send_location` | `to`, `latitude`, `longitude`, `name`?, `address`? | `POST /instances/{id}/messages/location` |
| `send_poll` | `to`, `name`, `options`, `multiple`? | `POST /instances/{id}/messages/poll` |
| `get_profile` | | `GET /instances/{id}/profile` |
| `get_chat` | `jid` | `GET /instances/{id}/chats/{jid}` |
| `update_chat` | `jid`, `archived`?, `pinned`?, `muted`?, `muteHours`?, `unread`? | `PATCH /instances/{id}/chats/{jid}` |
| `list_blocked` | | `GET /instances/{id}/blocklist` |
| `get_privacy` | | `GET /instances/{id}/privacy` |

`?` marks optional arguments. With the admin key, add `instance` (the instance id) to every tool
except `list_instances`. The arguments mean the same as the fields of the REST route: see the API
reference for details.

## Same rules as the REST API

Each tool runs its REST route inside the server, with the caller's key. The same validation, the
same [sending limits](06-sending-limits.md) and the same errors apply: MCP adds no way around them.

- A route error (a number that is not on WhatsApp, an instance that is not connected, a `429`)
  comes back as a **tool result** with `isError: true` and the REST error JSON as text, so the
  assistant can read it and react (for example, wait `retryAfter` seconds).
- A successful result carries the REST answer as text and, when it is a JSON object, as
  `structuredContent` too.
- JSON-RPC errors are only for calls that cannot be made at all: an invalid message (`-32700`), a
  batch (`-32600`, batches are not supported), an unknown method (`-32601`), an unknown tool or
  invalid params (`-32602`).
- Notifications (messages without `id`) get `202` with no body.
- A request with an `Origin` header for a different host is refused with `403`.

## By hand

```bash
curl -X POST https://api.example.com/mcp \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}'

curl -X POST https://api.example.com/mcp \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "send_text", "arguments": {"to": "5511900000002", "text": "Hello!"}}}'
```

```json
{ "jsonrpc": "2.0", "id": 2, "result": { "content": [ { "type": "text", "text": "{\"id\":\"3EB0A1B2C3D4E5F60718\",\"to\":\"5511900000002@s.whatsapp.net\"}" } ], "structuredContent": { "id": "3EB0A1B2C3D4E5F60718", "to": "5511900000002@s.whatsapp.net" } } }
```

## A word of care

An assistant with send tools can message real people. Review what it is allowed to do, prefer
clients that ask before running a tool, and keep the sending limits on.
