# Erros

Todo erro responde com um corpo JSON e um status HTTP que diz o tipo do problema:

```json
{ "error": "instance is not connected" }
```

A mensagem vem em inglês, pensada para desenvolvedores e logs. Decida o que fazer pelo **status**;
mostre ou registre a mensagem.

A única exceção é a recusa pelos limites de envio, que traz também `retryAfter`:

```json
{ "error": "the sending limit of this instance was reached", "retryAfter": 12 }
```

## Códigos de status

| Status | Significado | O que fazer |
|---|---|---|
| `400 Bad Request` | A requisição não tem como funcionar: JSON inválido, campo desconhecido, valor faltando ou inválido (destinatário, tipo de mídia, emoji, id de grupo, referência de mensagem, menções…), ou uma requisição maior do que os limites de envio jamais permitiriam. | Corrija a requisição; a mensagem diz qual campo. Não repita do mesmo jeito. |
| `401 Unauthorized` | Sem chave, chave errada, ou chave de outra instância. | Confira o cabeçalho `Authorization` e qual chave a rota aceita. |
| `403 Forbidden` | O WhatsApp recusou: este número não tem permissão (geralmente: não é admin do grupo); foto de perfil escondida pela privacidade; uma [chave limitada](03-authentication.md) numa rota ou chat que ela não alcança; ou requisição MCP vinda de outra origem. | Não repita; confira as permissões ou use uma chave com mais acesso. |
| `404 Not Found` | A instância não existe; grupo não encontrado (ou o número não participa dele); sem foto de perfil. | Confira o id. |
| `405 Method Not Allowed` | `GET /mcp`. | Use `POST /mcp`. |
| `409 Conflict` | A instância não está conectada; a instância já está conectada a um aparelho (no `pair`); já existe uma instância com esse id; o WhatsApp acusou conflito com o estado atual; o contato está na lista de descadastro (nada foi enviado); o registro de envios está desligado (`SEND_LOG_DAYS=0`). | Conecte a instância antes, ou escolha outro id. |
| `410 Gone` | A mídia não está mais nos servidores do WhatsApp; o link de convite foi revogado. | Não tem volta: o arquivo ou o link não existe mais. |
| `413 Payload Too Large` | O corpo da requisição passa de 1 MB, ou o arquivo passa de `MEDIA_MAX_MB`. | Mande um arquivo menor. |
| `422 Unprocessable Entity` | O número não está no WhatsApp (testado com e sem o nono dígito). | Tire da sua lista. Vários seguidos pausam o envio (veja [Limites de envio](06-sending-limits.md)). |
| `429 Too Many Requests` | Um limite de envio segurou a requisição (fila cheia, ritmo, limite diário, pausa depois de falhas) e **nada foi enviado**. Também quando o próprio WhatsApp limita uma ação de grupo (aí `retryAfter` é 60). | Espere `Retry-After` segundos (cabeçalho) / `retryAfter` (corpo) e mande de novo. |
| `429 Too Many Requests` (outros) | 10 chaves erradas do endereço em 10 minutos (bloqueado por 15, veja [Autenticação](03-authentication.md)); ou a chave já tem 10 fluxos de eventos abertos (200 no servidor). | Corrija a chave e espere o `Retry-After`; feche um fluxo de eventos. |
| `500 Internal Server Error` | Erro inesperado. Os detalhes vão para o log do servidor, não para a resposta. | Tente mais tarde; confira o log do servidor. |
| `502 Bad Gateway` | O WhatsApp não aceitou a mensagem (`WhatsApp did not accept the message: …`). | Ela pode ter chegado ou não; confira antes de reenviar. Vários seguidos pausam o envio. |
| `503 Service Unavailable` | O servidor está ocupado com arquivos grandes (`MEDIA_MEMORY_MB` em uso) e a requisição esperou um minuto. Nada foi feito. | Tente de novo depois do `Retry-After`. |
| `504 Gateway Timeout` | A operação passou do tempo (o WhatsApp não respondeu a tempo). | Tente mais tarde. |

## Erros que não são erros

- **Resultado por item.** Algumas rotas dão certo (`200`) e informam item a item: as mudanças de
  participantes de grupo (`error` em cada participante, por exemplo `403` quando a privacidade da
  pessoa não permite que ela seja adicionada) e vincular/desvincular grupos de comunidade (`ok` e
  `error` por grupo). Confira cada item.
- **`exists: false`** em `contacts/check` é uma resposta, não um erro.
- **`marked: 0`** em `chats/read` quer dizer que não havia nada para marcar.
- O **MCP** devolve os erros da rota dentro de uma resposta JSON-RPC de sucesso, como resultado da
  ferramenta com `isError: true` (veja [MCP](07-mcp.md)).

## Repetindo com segurança

- `429` dos limites de envio: sempre é seguro repetir depois do tempo indicado.
- `502` e `504` num envio: a mensagem pode ter chegado ao WhatsApp. Se duplicata for um problema,
  espere um `message.status` ou confirme com o usuário antes de mandar de novo.
- As entregas de webhook são repetidas pelo próprio servidor; o seu receptor só precisa responder
  `2xx` (veja [Webhooks e eventos](04-webhooks-and-events.md)).
