# Erros

Todo erro responde com um corpo JSON e um status HTTP que diz o tipo do problema:

```json
{ "error": "instance is not connected", "code": "not_connected" }
```

Decida o que fazer pelo **`code`** (o nome estável do erro, na lista abaixo) ou pelo **status**. A
mensagem vem em inglês, pensada para desenvolvedores e logs: mostre ou registre, mas não compare,
porque ela pode mudar de redação em qualquer versão. Rotas e métodos inexistentes respondem do
mesmo jeito.

Um `429` (e o `labels_syncing`) traz também `retryAfter`; os erros da Meta trazem também `metaCode`:

```json
{ "error": "the sending limit of this instance was reached", "code": "rate_limited", "retryAfter": 12 }
```

## Códigos de erro

`code` dá nome ao erro. A lista faz parte do contrato da API: códigos novos podem ser
acrescentados, mas um código nunca é renomeado nem ganha outro sentido. Se aparecer um código que
você não conhece, decida pelo status HTTP.

| Código | Status | Significado |
|---|---|---|
| `invalid_request` | 400 | O pedido não pode funcionar; a mensagem diz qual campo. |
| `message_not_remembered` | 400 | Editar, apagar ou reagir só pelo `messageId`, mas este número não mandou essa mensagem nos últimos dias: mande também o `chat`. |
| `call_not_remembered` | 400 | Recusar só pelo `callId`, mas essa ligação não tocou nos últimos minutos: mande também o `from`. |
| `unauthorized` | 401 | Chave ausente ou errada, ou a chave de outra instância. |
| `key_scope` | 403 | Uma [chave limitada](03-authentication.md) numa rota ou conversa que ela não alcança. |
| `photo_hidden` | 403 | A foto de perfil está oculta para este número. |
| `whatsapp_refused` | 400, 403, 409 | O WhatsApp recusou a ação (em geral: exige ser administrador). |
| `instance_not_found` | 404 | A instância não existe. |
| `group_not_found` | 404 | O grupo não existe, ou este número não está nele. |
| `label_not_found` · `key_not_found` · `not_opted_out` · `no_photo` | 404 | A etiqueta, a chave limitada, o descadastro ou a foto não existe. |
| `not_found` | 404 | Rota inexistente, ou o WhatsApp não encontrou. |
| `method_not_allowed` | 405 | A rota não atende este método (veja o cabeçalho `Allow`). |
| `not_connected` | 409 | A instância não está conectada. |
| `already_linked` | 409 | A instância já está conectada a um aparelho (no `pair`). |
| `instance_exists` | 409 | Já existe uma instância com esse id. |
| `opted_out` | 409 | O contato está na [lista de descadastro](14-opt-out-and-send-log.md): nada foi enviado. |
| `cloud_unsupported` · `cloud_only` | 409 | Não disponível no modo [Cloud API](13-cloud-api.md) · só no modo Cloud API. |
| `cloud_locked` | 409 | Os segredos da Cloud API não abrem com a `FZ_DATA_KEY` deste servidor: envie-os de novo. |
| `send_log_off` | 409 | O registro de envios está desligado (`SEND_LOG_DAYS=0`). |
| `labels_syncing` | 409 | As etiquetas ainda estão sendo lidas do WhatsApp: tente de novo depois de `retryAfter`. |
| `too_many_keys` | 409 | A instância já tem 20 chaves limitadas. |
| `media_gone` · `invite_revoked` | 410 | A mídia ou o link de convite não existe mais. |
| `too_large` | 413 | O corpo ou o arquivo é grande demais. |
| `not_on_whatsapp` | 422 | O número não tem conta no WhatsApp. |
| `outside_window` | 422 | Fora da janela de 24 horas (Cloud API): só um template pode ser entregue. |
| `rate_limited` | 429 | Segurado pelos [limites de envio](06-sending-limits.md): nada foi enviado. |
| `whatsapp_rate_limited` | 429 | O WhatsApp ou a Meta está limitando este número. |
| `too_many_streams` · `too_many_wrong_keys` | 429 | Monitores de eventos demais · chaves erradas demais deste endereço. |
| `meta_token_invalid` | 502 | A Meta recusou o token de acesso ou as permissões dele. |
| `meta_error` | 400, 409, 422, 502 | A Meta recusou o pedido: veja `metaCode`. |
| `send_failed` | 502 | O WhatsApp não aceitou a mensagem. |
| `internal` · `busy` · `timeout` | 500 · 503 · 504 | Erro inesperado · ocupado com arquivos grandes · tempo esgotado. |

`forbidden`, `conflict`, `gone` e `unprocessable` são os códigos de um status que não tem um mais
específico.

## Códigos de status

| Status | Significado | O que fazer |
|---|---|---|
| `400 Bad Request` | A requisição não tem como funcionar: JSON inválido, campo desconhecido, valor faltando ou inválido (destinatário, tipo de mídia, emoji, id de grupo, referência de mensagem, menções…), ou uma requisição maior do que os limites de envio jamais permitiriam. | Corrija a requisição; a mensagem diz qual campo. Não repita do mesmo jeito. |
| `401 Unauthorized` | Sem chave, chave errada, ou chave de outra instância. | Confira o cabeçalho `Authorization` e qual chave a rota aceita. |
| `403 Forbidden` | O WhatsApp recusou: este número não tem permissão (geralmente: não é admin do grupo); foto de perfil escondida pela privacidade; uma [chave limitada](03-authentication.md) numa rota ou chat que ela não alcança; ou requisição MCP vinda de outra origem. | Não repita; confira as permissões ou use uma chave com mais acesso. |
| `404 Not Found` | A instância não existe; grupo não encontrado (ou o número não participa dele); sem foto de perfil. | Confira o id. |
| `405 Method Not Allowed` | A rota não atende este método, por exemplo `GET /mcp`. | Use o método do cabeçalho `Allow` (`POST /mcp`). |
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
