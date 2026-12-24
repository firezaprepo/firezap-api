# Autenticação

Toda requisição (menos `GET /`, `GET /health` e esta documentação) leva uma chave no cabeçalho
`Authorization`:

```
Authorization: Bearer <chave>
```

Chave nunca vai na URL: URLs acabam nos logs de proxy e de servidor.

## Três tipos de chave

| Chave | De onde vem | O que pode fazer |
|---|---|---|
| **Chave de admin** | A variável de ambiente `FZ_ADMIN_KEY` (no mínimo 24 caracteres) | Tudo: criar e apagar instâncias, gerar chaves novas, o webhook global, as rotas de qualquer instância, o monitor de eventos de todas, o painel. |
| **Chave da instância** (`fzk_…`) | Devolvida uma única vez por `POST /instances` (ou pela troca de chave) | Só as rotas da **própria** instância: `/instances/{id}/…` com o id dela. |
| **Chave limitada** (`fzk_…`) | Devolvida uma única vez por `POST /instances/{id}/keys` | Parte das rotas de uma instância: só leitura, ou leitura e envio; se quiser, só alguns chats. Veja [Chaves limitadas](#chaves-limitadas). |

Cada rota da referência mostra qual chave aceita:

- **Chave de admin**: administração (`POST /instances`, `GET /instances`, `DELETE /instances/{id}`,
  `POST /instances/{id}/key`), o webhook global (`/webhook…`) e `GET /events`.
- **Chave de admin ou da instância**: todas as rotas `/instances/{id}/…`. A chave da instância
  precisa ser da instância do caminho. As rotas marcadas **Chaves limitadas: leitura** ou
  **Chaves limitadas: envio** aceitam também uma chave limitada daquela instância.
- **Chave de admin ou de qualquer instância**: `POST /mcp` (a chave decide o que as ferramentas
  alcançam, veja [MCP](07-mcp.md)).

Entregue a cada sistema a chave do número que ele usa, e deixe a chave de admin no servidor e com
quem administra. Uma chave de instância que vaza expõe um número, não todos.

## Chaves limitadas

Uma chave limitada é uma chave extra de uma instância, com menos poder que a chave da instância.
Crie uma para cada integração ou agente de IA: se vazar, ela faz menos, e revogá-la não mexe nas
outras.

```bash
curl -X POST https://api.example.com/instances/meu-numero/keys \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Chat do site", "access": "send", "chats": ["5511900000001"]}'
```

```json
{
  "key": { "id": "k_3f9a0c7e1b2d", "instance": "meu-numero", "name": "Chat do site", "access": "send", "chats": ["5511900000001"], "createdAt": "2026-12-22T12:00:00Z", "lastUsedAt": null },
  "apiKey": "fzk_zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
  "note": "Save the apiKey now: it is shown only once."
}
```

| Acesso | O que a chave pode fazer |
|---|---|
| `read` | Ler a instância (`GET /instances/{id}`), os grupos e comunidades, fotos de perfil, dados de link de convite, canais, o perfil do próprio número, o estado de uma conversa, a lista de bloqueados e a privacidade; consultar números; baixar mídia; acompanhar os eventos ao vivo. |
| `send` | Tudo o que `read` faz, mais enviar texto, mídia, cartões de contato, localizações e enquetes, reagir, editar, apagar, "digitando…", marcar como lida, e arquivar, fixar, silenciar ou marcar uma conversa como não lida. |

Seja qual for o acesso, uma chave limitada **nunca** conecta ou desvincula o número, muda o
webhook ou as configurações, altera grupos (criar, renomear, membros, links de convite), recusa
ligações, apaga conversas, bloqueia pessoas, muda a privacidade, gerencia chaves, nem lê ou altera a lista de descadastro e o registro de envios. Isso exige a chave da instância ou a de admin.

**Só alguns chats.** Com `chats` (até 100 números de telefone ou JIDs de grupo), a chave só alcança
esses chats:

- envio, reação, edição, exclusão, "digitando…" ou confirmação de leitura para outro chat responde
  `403`;
- `contacts/check` só aceita números da lista;
- `GET /instances/{id}/groups` e os grupos de uma comunidade listam só os grupos permitidos, e uma
  rota de grupo sobre outro grupo responde `403`;
- `GET /instances/{id}/labels` conta, em cada etiqueta, só os chats da chave;
- os eventos ao vivo de outros chats ficam fora do fluxo (eventos que não citam chat, como mudanças
  de conexão, continuam chegando);
- `GET /instances/{id}/newsletters` é recusada, porque não dá para restringi-la a alguns chats.

Os números batem em qualquer formato e com ou sem o nono dígito. Sem `chats`, a chave alcança todos
os chats.

**Validade.** `expiresAt` (RFC 3339, até 10 anos à frente) faz a chave parar de funcionar sozinha:
daí em diante ela responde `401`, como uma chave desconhecida. Serve para dar a um prestador ou a um
teste sem precisar lembrar de revogar. Sem `expiresAt` a chave não vence.

```json
{ "name": "Agência da campanha", "access": "send", "expiresAt": "2027-03-31T23:59:59Z" }
```

Até 20 chaves limitadas por instância, contando as vencidas até serem revogadas.
`GET /instances/{id}/keys` lista as chaves (nunca a chave em si, com a última vez que cada uma foi
usada e o `expiresAt`) e `DELETE /instances/{id}/keys/{keyId}` revoga uma na hora. O painel tem as
mesmas ações na página da instância, em **Chaves limitadas**. Apagar a instância apaga as chaves
dela; trocar a chave da instância as mantém, a menos que você peça o contrário (abaixo).

## A chave aparece uma vez só

O servidor guarda só um hash SHA-256 de cada chave de instância, então uma cópia do banco não
entrega chaves que funcionam. A consequência: a chave está na resposta de `POST /instances` e **em
nenhum outro lugar**. Se perder, gere outra.

## Trocando a chave de uma instância

```bash
curl -X POST https://api.example.com/instances/meu-numero/key \
  -H "Authorization: Bearer $FZ_ADMIN_KEY"
```

```json
{ "apiKey": "fzk_yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy", "note": "Save the apiKey now: it is shown only once. The previous key no longer works." }
```

A chave anterior para de funcionar na hora. As chaves limitadas continuam valendo. **Depois de um
vazamento**, revogue-as no mesmo passo: quem tinha a chave antiga pode ter criado chaves limitadas
próprias.

```bash
curl -X POST https://api.example.com/instances/meu-numero/key \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" \
  -H "Content-Type: application/json" -d '{"revokeKeys": true}'
```

A resposta traz então `revokedKeys`, quantas foram revogadas. O segredo do webhook não muda: defina
um novo com `PUT /instances/{id}/webhook` também. O painel tem a mesma ação na página da instância,
com uma caixa para revogar as chaves limitadas.

A chave de admin se troca mudando `FZ_ADMIN_KEY` e reiniciando o servidor.

## Erros

| Status | Resposta | Quando |
|---|---|---|
| `401` | `{"error": "invalid or missing admin key", "code": "unauthorized"}` | Rota de admin sem a chave de admin. |
| `401` | `{"error": "missing API key", "code": "unauthorized"}` | Sem o cabeçalho `Authorization: Bearer`. |
| `401` | `{"error": "invalid API key for this instance", "code": "unauthorized"}` | Chave desconhecida, ou chave de **outra** instância. |
| `403` | `{"error": "this key can only read", "code": "key_scope"}` (ou `… read and send messages`) | Chave limitada numa rota que exige mais acesso. |
| `403` | `{"error": "this key cannot reach this chat", "code": "key_scope"}` | Chave limitada num chat que não está nos `chats` dela. |
| `429` | `{"error": "too many wrong API keys from this address: try again in 15 minutes", "code": "too_many_wrong_keys"}` | O endereço mandou 10 chaves erradas em 10 minutos (abaixo). |

**Chaves erradas.** Um endereço que manda 10 chaves erradas em 10 minutos recebe `429`, com
`Retry-After`, durante 15 minutos, sem a chave ser conferida. Um endereço que usou uma chave certa
nas últimas 24 horas nunca é bloqueado: o servidor de uma integração continua funcionando mesmo que
um script esquecido ao lado dele ainda mande uma chave velha. Atrás do proxy do instalador (Caddy,
ou nginx com `$proxy_add_x_forwarded_for`) o endereço é o do cliente, lido da última entrada do
`X-Forwarded-For`; endereços IPv6 contam pelo /64. As chaves de instância são valores aleatórios
longos, impossíveis de adivinhar; isto protege sobretudo a chave de admin, que é escolhida por uma
pessoa.

A resposta é a mesma para chave desconhecida e para chave de outra instância, para quem tem uma
chave não descobrir quais outras instâncias existem. Pelo mesmo motivo, uma chave de instância num
id que não existe recebe `401`, e não `404`.

`POST /mcp` também responde `403` quando a requisição traz um cabeçalho `Origin` de outro host
(proteção contra DNS rebinding a partir do navegador).

## Segredo de webhook não é chave

O segredo de um webhook (da instância ou global) assina os eventos que o servidor **envia** para
você (`X-FireZAP-Signature`). Ele não autentica requisições à API. Veja
[Webhooks e eventos](04-webhooks-and-events.md).
