# FireZAP API

A FireZAP API é uma API HTTP de código aberto que liga números de WhatsApp aos seus próprios
sistemas. Você roda no seu servidor, os dados ficam com você, e o seu código conversa com ela por
HTTP e JSON, sem mistério.

Ela se conecta como um **aparelho conectado**, do mesmo jeito que o WhatsApp Web (protocolo
multi-dispositivo, pela biblioteca [whatsmeow](https://github.com/tulir/whatsmeow)). Você conecta
o número uma vez, por QR code ou código de pareamento; a sessão fica no banco de dados e sobrevive
a reinícios.

## Um processo, vários números

Cada número de WhatsApp é uma **instância**. Um servidor roda quantas instâncias você precisar,
cada uma isolada: conexão própria, fila e limites de envio próprios, chave e webhook próprios. Um
número lento, desconectado ou banido nunca atrapalha os outros.

## O que dá para fazer

- **Conectar** números por QR code ou código de pareamento, ver o status, desconectar.
- **Enviar** texto, imagem, vídeo, áudio e mensagem de voz, documento, figurinha e cartão de
  contato; responder citando, mencionar membros de grupo, reagir, editar e apagar para todos.
- **Receber** cada mensagem e confirmação de leitura por **webhooks** (por instância e um global
  para o servidor inteiro) ou acompanhar tudo ao vivo no **monitor de eventos**.
- **Grupos e comunidades**: criar, mudar configurações e foto, gerenciar membros, links de convite.
- **Canais**: listar os canais que o número segue ou administra e publicar nos que ele gerencia.
- **Chamadas**: ser avisado das chamadas e recusá-las, uma a uma ou automaticamente.
- **MCP**: deixar assistentes de IA usarem a API como ferramentas.

A API não guarda histórico de mensagens: entrega os eventos e esquece. Ela não é uma caixa de
atendimento nem um CRM; é a camada sobre a qual o seu atendimento, CRM, chatbot ou automação é
construído.

## Endereços

Tudo é servido pelo mesmo processo e porta (`HTTP_PORT`, 8080 por padrão; coloque atrás de HTTPS):

| Endereço | O quê |
|---|---|
| `https://api.example.com/` | A API. `GET /` responde nome e versão. |
| `https://api.example.com/dashboard/` | O painel web (entre com a chave de admin). |
| `https://api.example.com/docs/` | Esta página: guias e a referência completa da API. |
| `https://api.example.com/docs/openapi.json` | O documento OpenAPI 3.1, para geradores de código e ferramentas de API. |

Nos exemplos, `api.example.com` representa o seu servidor.

## Requisições e respostas

- O corpo das requisições é JSON (`Content-Type: application/json`), até 1 MB (envio de mídia pode
  ser maior, veja `MEDIA_MAX_MB`). Campos desconhecidos são recusados com `400`, para um erro de
  digitação não passar batido.
- As respostas são JSON, menos o download de arquivo (`POST /instances/{id}/media/download`) e o
  stream de eventos (`text/event-stream`).
- Erros sempre respondem `{"error": "mensagem", "code": "nome"}` com um status HTTP que diz o tipo do problema:
  veja [Erros](08-errors.md).
- Datas e horas em RFC 3339, UTC (`2026-12-22T14:03:10Z`).
- Toda requisição leva `Authorization: Bearer <chave>`: veja [Autenticação](03-authentication.md).

## Números de telefone e JIDs

Onde se espera um destinatário (`to`, `chat`), mande o número com DDI em qualquer formato
(`5511900000001`, `+55 (11) 90000-0001`) ou um JID do WhatsApp: uma pessoa
(`5511900000001@s.whatsapp.net` ou um LID como `100000000000001@lid`), um grupo
(`120363000000000001@g.us`) ou um canal (`…@newsletter`).

Antes de enviar para um número, a API pergunta ao WhatsApp em qual forma ele existe. Celulares
brasileiros são testados **com e sem o nono dígito**, porque muitas contas ainda usam a forma de
oito dígitos; o `to` da resposta diz para onde a mensagem foi de verdade. O
[Glossário](09-glossary.md) explica LID, PN e os outros termos.

## Próximos passos

1. [Primeiros passos](02-quickstart.md): criar uma instância, conectar um número, enviar e receber.
2. [Webhooks e eventos](04-webhooks-and-events.md): todos os eventos e como verificar a assinatura.
3. [Limites de envio](06-sending-limits.md): como a API protege a reputação do número.
4. A referência da API, no menu, tem todas as rotas com exemplos.

> A FireZAP API não tem vínculo, aval ou ligação com o WhatsApp ou a Meta. Um aparelho conectado
> não é um produto oficial do WhatsApp, e o WhatsApp pode restringir números que descumprem os
> termos dele, principalmente por envio em massa não solicitado. Só mande mensagem para quem pediu
> para receber.
