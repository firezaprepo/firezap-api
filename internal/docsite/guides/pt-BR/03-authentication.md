# Autenticação

Toda requisição (menos `GET /`, `GET /health` e esta documentação) leva uma chave no cabeçalho
`Authorization`:

```
Authorization: Bearer <chave>
```

Chave nunca vai na URL: URLs acabam nos logs de proxy e de servidor.

## Dois tipos de chave

| Chave | De onde vem | O que pode fazer |
|---|---|---|
| **Chave de admin** | A variável de ambiente `FZ_ADMIN_KEY` (no mínimo 24 caracteres) | Tudo: criar e apagar instâncias, gerar chaves novas, o webhook global, as rotas de qualquer instância, o monitor de eventos de todas, o painel. |
| **Chave da instância** (`fzk_…`) | Devolvida uma única vez por `POST /instances` (ou pela troca de chave) | Só as rotas da **própria** instância: `/instances/{id}/…` com o id dela. |

Cada rota da referência mostra qual chave aceita:

- **Chave de admin**: administração (`POST /instances`, `GET /instances`, `DELETE /instances/{id}`,
  `POST /instances/{id}/key`), o webhook global (`/webhook…`) e `GET /events`.
- **Chave de admin ou da instância**: todas as rotas `/instances/{id}/…`. A chave da instância
  precisa ser da instância do caminho.
- **Chave de admin ou de qualquer instância**: `POST /mcp` (a chave decide o que as ferramentas
  alcançam, veja [MCP](07-mcp.md)).

Entregue a cada sistema a chave do número que ele usa, e deixe a chave de admin no servidor e com
quem administra. Uma chave de instância que vaza expõe um número, não todos.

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

A chave anterior para de funcionar na hora. O painel tem a mesma ação na página da instância.

A chave de admin se troca mudando `FZ_ADMIN_KEY` e reiniciando o servidor.

## Erros

| Status | Resposta | Quando |
|---|---|---|
| `401` | `{"error": "invalid or missing admin key"}` | Rota de admin sem a chave de admin. |
| `401` | `{"error": "missing API key"}` | Sem o cabeçalho `Authorization: Bearer`. |
| `401` | `{"error": "invalid API key for this instance"}` | Chave desconhecida, ou chave de **outra** instância. |

A resposta é a mesma para chave desconhecida e para chave de outra instância, para quem tem uma
chave não descobrir quais outras instâncias existem. Pelo mesmo motivo, uma chave de instância num
id que não existe recebe `401`, e não `404`.

`POST /mcp` também responde `403` quando a requisição traz um cabeçalho `Origin` de outro host
(proteção contra DNS rebinding a partir do navegador).

## Segredo de webhook não é chave

O segredo de um webhook (da instância ou global) assina os eventos que o servidor **envia** para
você (`X-FireZAP-Signature`). Ele não autentica requisições à API. Veja
[Webhooks e eventos](04-webhooks-and-events.md).
