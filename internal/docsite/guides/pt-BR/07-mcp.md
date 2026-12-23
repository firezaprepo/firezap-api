# MCP (assistentes de IA)

A FireZAP API traz um servidor [Model Context Protocol](https://modelcontextprotocol.io), para que
assistentes e agentes de IA usem um número de WhatsApp como um conjunto de ferramentas: enviar uma
mensagem, verificar um número, listar grupos e assim por diante.

- Endereço: `POST /mcp`, transporte Streamable HTTP com respostas em JSON simples (sem stream de
  eventos; `GET /mcp` responde `405`).
- Versões do protocolo: `2025-06-18` (a preferida), `2025-03-26` e `2024-11-05`.
- Autenticação: o mesmo `Authorization: Bearer <chave>` da API REST.

## Qual chave usar

| Chave | O que o assistente pode fazer |
|---|---|
| **Chave da instância** (recomendada) | As ferramentas agem só naquela instância. O assistente não vê nem mexe nos outros números. |
| **Chave limitada** (a menor) | Como a chave da instância, mas só as ferramentas que o acesso permite: uma chave `read` recebe `get_instance`, `check_numbers`, `list_groups` e `get_group`; uma `send` recebe também as de envio. Uma chave presa a alguns chats só alcança esses chats. Veja [Chaves limitadas](03-authentication.md#chaves-limitadas). |
| **Chave de admin** | `list_instances` fica disponível, e todas as outras ferramentas exigem o argumento `instance`. O assistente alcança todos os números do servidor. |

Dê ao assistente a menor chave que resolve. Uma chave de instância que vaza por um prompt ou um
log expõe um número; a chave de admin expõe o servidor inteiro.

## Adicionando a um cliente

Clientes que falam Streamable HTTP e aceitam cabeçalhos personalizados (o Claude Code, por
exemplo) recebem a URL e o cabeçalho direto. No `.mcp.json` de um projeto:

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

Ou pela linha de comando:

```bash
claude mcp add --transport http firezap https://api.example.com/mcp \
  --header "Authorization: Bearer fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
```

Para um cliente que só inicia servidores locais (stdio), uma ponte como o `mcp-remote` liga ele ao
endereço HTTP:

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

Use HTTPS: a chave vai em toda requisição.

## Ferramentas

| Ferramenta | Argumentos | Rota REST por trás |
|---|---|---|
| `list_instances` | (só com a chave de admin) | `GET /instances` |
| `get_instance` | | `GET /instances/{id}` |
| `send_text` | `to`, `text` | `POST /instances/{id}/messages/text` |
| `send_media` | `to`, `type` (`image`, `video`, `audio`, `document`), `url`, `caption`?, `fileName`? | `POST /instances/{id}/messages/media` |
| `send_reaction` | `chat`, `messageId`, `emoji`, `fromMe`?, `participant`? | `POST /instances/{id}/messages/reaction` |
| `edit_message` | `chat`, `messageId`, `text` | `POST /instances/{id}/messages/edit` |
| `delete_message` | `chat`, `messageId`, `fromMe`?, `participant`? | `POST /instances/{id}/messages/delete` |
| `check_numbers` | `numbers` (lista) | `POST /instances/{id}/contacts/check` |
| `mark_read` | `chat`, `messageIds` (lista), `participant`? | `POST /instances/{id}/chats/read` |
| `send_presence` | `to`, `state` (`composing`, `recording`, `paused`) | `POST /instances/{id}/chats/presence` |
| `list_groups` | | `GET /instances/{id}/groups` |
| `get_group` | `jid` | `GET /instances/{id}/groups/{jid}` |
| `list_labels` | | `GET /instances/{id}/labels` |
| `get_chat_labels` | `jid` | `GET /instances/{id}/chats/{jid}/labels` |
| `label_chat` | `labelId`, `chat`, `labeled`? | `POST /instances/{id}/labels/{labelId}/chats` |
| `send_template` | `to`, `name`, `language`, `components`? | `POST /instances/{id}/messages/template` |
| `send_buttons` | `to`, `text`, `buttons` (lista de `id`, `title`), `header`?, `footer`? | `POST /instances/{id}/messages/buttons` |
| `send_list` | `to`, `text`, `button`, `sections` (lista de `title`?, `rows`), `header`?, `footer`? | `POST /instances/{id}/messages/list` |
| `list_templates` | | `GET /instances/{id}/templates` |
| `send_location` | `to`, `latitude`, `longitude`, `name`?, `address`? | `POST /instances/{id}/messages/location` |
| `send_poll` | `to`, `name`, `options`, `multiple`? | `POST /instances/{id}/messages/poll` |
| `get_profile` | | `GET /instances/{id}/profile` |
| `get_chat` | `jid` | `GET /instances/{id}/chats/{jid}` |
| `update_chat` | `jid`, `archived`?, `pinned`?, `muted`?, `muteHours`?, `unread`? | `PATCH /instances/{id}/chats/{jid}` |
| `list_blocked` | | `GET /instances/{id}/blocklist` |
| `get_privacy` | | `GET /instances/{id}/privacy` |

`?` marca argumento opcional. Com a chave de admin, acrescente `instance` (o id da instância) em
todas as ferramentas, menos `list_instances`. Os argumentos significam o mesmo que os campos da
rota REST: veja os detalhes na referência da API.

## As mesmas regras da API REST

Cada ferramenta roda a rota REST dela dentro do servidor, com a chave de quem chamou. Valem as
mesmas validações, os mesmos [limites de envio](06-sending-limits.md) e os mesmos erros: o MCP não
abre nenhum atalho.

- Um erro da rota (número que não está no WhatsApp, instância desconectada, um `429`) volta como
  **resultado da ferramenta** com `isError: true` e o JSON de erro da REST como texto, para o
  assistente ler e reagir (por exemplo, esperar `retryAfter` segundos).
- Um resultado de sucesso traz a resposta REST como texto e, quando ela é um objeto JSON, também
  como `structuredContent`.
- Erros JSON-RPC ficam só para chamadas que não dá para fazer: mensagem inválida (`-32700`), lote
  (`-32600`, lotes não são aceitos), método desconhecido (`-32601`), ferramenta desconhecida ou
  parâmetros inválidos (`-32602`).
- Notificações (mensagens sem `id`) recebem `202` sem corpo.
- Uma requisição com cabeçalho `Origin` de outro host é recusada com `403`.

## Na mão

```bash
curl -X POST https://api.example.com/mcp \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}'

curl -X POST https://api.example.com/mcp \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "send_text", "arguments": {"to": "5511900000002", "text": "Olá!"}}}'
```

```json
{ "jsonrpc": "2.0", "id": 2, "result": { "content": [ { "type": "text", "text": "{\"id\":\"3EB0A1B2C3D4E5F60718\",\"to\":\"5511900000002@s.whatsapp.net\"}" } ], "structuredContent": { "id": "3EB0A1B2C3D4E5F60718", "to": "5511900000002@s.whatsapp.net" } } }
```

## Um cuidado

Um assistente com ferramentas de envio pode mandar mensagem para pessoas de verdade. Revise o que
ele pode fazer, prefira clientes que pedem confirmação antes de rodar uma ferramenta, e mantenha os
limites de envio ligados.
