# Conversas, bloqueio e privacidade

Três grupos de rotas para o próprio número, todos no modo Web (uma instância no modo Cloud API
responde `409`: a Cloud API não tem lista de conversas, de bloqueados nem configurações de
privacidade).

## Organizar conversas

`PATCH /instances/{id}/chats/{jid}` arquiva, fixa, silencia ou marca uma conversa como não lida
nos aparelhos do próprio número, como o celular faz. A outra pessoa não vê nada. Mande só o que
muda; vários campos podem ir juntos:

```bash
# fixar e silenciar por 8 horas
curl -X PATCH https://api.example.com/instances/loja/chats/5511900000002 \
  -H "Authorization: Bearer $CHAVE" -H "Content-Type: application/json" \
  -d '{"pinned": true, "muted": true, "muteHours": 8}'

# arquivar
curl -X PATCH https://api.example.com/instances/loja/chats/5511900000002 \
  -H "Authorization: Bearer $CHAVE" -H "Content-Type: application/json" \
  -d '{"archived": true}'
```

| Campo | O que faz |
|---|---|
| `archived` | `true` arquiva (e desafixa), `false` desarquiva. |
| `pinned` | `true` fixa, `false` desafixa. O WhatsApp mantém no máximo 3 conversas fixadas. |
| `muted` | `true` silencia as notificações, `false` tira o silêncio. |
| `muteHours` | Com `muted: true`: tira o silêncio depois de 1 a 8760 horas. Sem ele, silencia para sempre. |
| `unread` | `true` põe a marca de não lida na conversa, `false` tira. Nenhum dos dois manda confirmação de leitura. |

A resposta é o estado da conversa depois da mudança. `GET /instances/{id}/chats/{jid}` lê esse
estado a qualquer momento:

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "archived": false, "pinned": true, "muted": true, "mutedUntil": "2026-12-24T02:00:00Z" }
```

`chat` é a conversa como o WhatsApp a guarda — um LID depois que as conversas da conta passaram
para LIDs — e `chatPn`, o telefone. `mutedUntil` não aparece enquanto o silêncio for para sempre.

`unread` não é o `POST /chats/read`: aquele manda a confirmação de leitura (azul) para quem
enviou; `unread: false` só tira a marca nos aparelhos do número.

`DELETE /instances/{id}/chats/{jid}` apaga a conversa e as mensagens dela dos aparelhos do número
(o celular também); a outra pessoa continua com as dela. `?media=1` apaga também do celular os
arquivos recebidos nela. Uma mensagem nova traz a conversa de volta.

Nada disso é mensagem: não conta nos limites diários, mas passa pela fila da instância para não
sobrecarregar o WhatsApp.

## Bloqueio

```bash
# listar
curl https://api.example.com/instances/loja/blocklist -H "Authorization: Bearer $CHAVE"

# bloquear
curl -X PUT https://api.example.com/instances/loja/blocklist/5511900000002 -H "Authorization: Bearer $CHAVE"

# desbloquear
curl -X DELETE https://api.example.com/instances/loja/blocklist/5511900000002 -H "Authorization: Bearer $CHAVE"
```

As mensagens e ligações de quem foi bloqueado param de chegar, e a pessoa deixa de ver o visto
por último, o "online", a foto, o recado e os status do número. Só pessoas podem ser bloqueadas
(grupo responde `400`). Celulares brasileiros são achados com e sem o nono dígito. O WhatsApp
lista os bloqueados por LID; `chatPn` traz o telefone quando ele é conhecido.

## Privacidade

`GET /instances/{id}/privacy` lê as configurações de privacidade do número e `PUT` muda algumas
delas:

```bash
curl -X PUT https://api.example.com/instances/loja/privacy \
  -H "Authorization: Bearer $CHAVE" -H "Content-Type: application/json" \
  -d '{"lastSeen": "contacts", "groupAdd": "contacts"}'
```

| Configuração | Valores |
|---|---|
| `lastSeen` (visto por último) | `all`, `contacts`, `contact_blacklist`, `none` |
| `online` | `all`, `match_last_seen` (igual ao visto por último) |
| `profilePhoto` (foto) | `all`, `contacts`, `contact_blacklist`, `none` |
| `about` (recado) | `all`, `contacts`, `contact_blacklist`, `none` |
| `readReceipts` (confirmação de leitura) | `all`, `none` (o número também deixa de ver a dos outros) |
| `groupAdd` (quem põe em grupos) | `all`, `contacts`, `contact_blacklist`, `none` |
| `callAdd` (ligações) | `all`, `known` (silenciar desconhecidos) |

`all` é todos, `contacts` são meus contatos, `none` é ninguém e `contact_blacklist` é "meus
contatos, exceto…": as exceções são escolhidas no celular. Todo valor é conferido antes de
qualquer envio, e a resposta traz todas as configurações como ficaram.

## Eventos

| Evento | Quando |
|---|---|
| `chat.update` | Uma conversa foi arquivada, fixada, silenciada, marcada como lida ou não lida, limpa ou apagada — no celular, em outro aparelho ou pela API. Traz `chat`, `chatPn` e o campo que mudou. |
| `blocklist.update` | Alguém foi bloqueado ou desbloqueado no celular ou em outro aparelho: `chat`, `chatPn`, `blocked`. Um evento por pessoa. O WhatsApp muitas vezes só avisa "a lista mudou": a API então lê a lista e compara com a última que viu. `reload: true` (sem conversa) só vem quando ela não tinha com o que comparar: leia a lista de novo. |
| `privacy.update` | A privacidade mudou no celular ou em outro aparelho: `changed` (os nomes) e `settings` (todas). |

## Chaves limitadas

| Rota | Precisa de |
|---|---|
| `GET /chats/{jid}`, `GET /blocklist`, `GET /privacy` | `read` |
| `PATCH /chats/{jid}` | `send` |
| `DELETE /chats/{jid}`, bloqueio, mudar a privacidade | a chave da própria instância |

Uma chave limitada a algumas conversas só alcança essas conversas, e só vê essas na lista de
bloqueados.
