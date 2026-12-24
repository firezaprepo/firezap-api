# Descadastro e registro de envios

Dois recursos para guardar o registro do consentimento e do que foi enviado, para o seu controle
e para leis de privacidade como a LGPD. Os dois funcionam do mesmo jeito no modo Web e no modo
Cloud API.

## Lista de descadastro

Cada instância tem uma lista de contatos que pediram para não receber mensagens. Enquanto o
contato estiver nela, **toda mensagem nova para ele é recusada**: texto, mídia, cartão de contato,
template, botões e lista respondem `409` e nada é enviado, mesmo que seja uma resposta a algo que
ele escreveu. Reação, edição e exclusão de mensagens já enviadas continuam passando, e grupos
nunca são afetados.

Números de celular do Brasil são reconhecidos com e sem o nono dígito, e no modo Web o número de
telefone e o LID do contato contam como a mesma pessoa.

### Palavras de parada

Com a configuração `optOut` ligada, o contato que envia uma **palavra de parada** sozinha numa
conversa privada entra na lista, e quem envia uma **palavra de volta** sai dela:

```bash
curl -X PUT https://api.example.com/instances/loja/settings \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"optOut": true, "optOutReply": "Pronto: você não vai mais receber mensagens. Envie VOLTAR se mudar de ideia.", "optInReply": "Que bom ter você de volta!"}'
```

| Configuração | Padrão | O que faz |
|---|---|---|
| `optOut` | `false` | Escuta as palavras. A lista vale sempre, ligada ou não. |
| `optOutWords` | `parar`, `pare`, `sair`, `stop`, `descadastrar`, `unsubscribe` | Palavras que põem o contato na lista (até 20, com 40 caracteres cada). |
| `optOutReply` | vazio | Enviada uma vez, logo depois de o contato entrar na lista. Vazio não envia nada. |
| `optInWords` | `voltar`, `start` | Palavras que tiram o contato da lista. |
| `optInReply` | vazio | Enviada uma vez, logo depois de o contato sair da lista. |

A mensagem inteira precisa ser a palavra: maiúsculas, acentos, pontuação e espaços a mais são
ignorados, então `Parar!` conta e `por favor parem de enviar` não. Uma lista de palavras vazia usa
as padrão; a mesma palavra não pode estar nas duas listas. As confirmações são respostas
automáticas: passam pelos limites de envio como qualquer mensagem e aparecem no registro de envios
como `auto`. Um contato recebe no máximo 3 confirmações por hora: quem fica alternando as palavras
continua entrando e saindo da lista a cada vez, mas deixa de receber resposta.

### Gerenciar a lista

| Método | Rota | O que faz |
|---|---|---|
| `GET` | `/instances/{id}/optouts` | A lista, da mais nova para a mais antiga: `{"optOuts": […], "total": 2}` |
| `POST` | `/instances/{id}/optouts` | Incluir um contato: `{"chat": "5511900000001"}` (por exemplo, quem pediu por telefone ou e-mail) |
| `DELETE` | `/instances/{id}/optouts/{chat}` | Tirar um contato da lista (`404` se ele não estiver nela) |

Cada item diz como chegou lá:

```json
{ "chat": "5511900000001@s.whatsapp.net", "alt": "100000000000001@lid", "source": "keyword", "word": "parar", "createdAt": "2026-12-23T14:03:10Z" }
```

`source` é `keyword` (o contato enviou `word`) ou `api` (incluído por requisição). No modo Cloud
API, `chat` é o número de telefone só com dígitos. A lista fica guardada até você remover o item ou
apagar a instância.

Toda mudança envia o evento `optout.update`:

```json
{ "chat": "5511900000001@s.whatsapp.net", "chatPn": "5511900000001@s.whatsapp.net", "alt": "100000000000001@lid", "optedOut": true, "source": "keyword", "word": "parar" }
```

Use-o para marcar o contato no seu próprio sistema, para que as suas campanhas o pulem antes de
chegar à API.

## Registro de envios

A API guarda um registro de cada mensagem que envia: quando, para quem, de que tipo e o que
aconteceu com ela. **O conteúdo não é guardado**, só os fatos.

```bash
curl "https://api.example.com/instances/loja/sends?status=failed&limit=50" \
  -H "Authorization: Bearer $KEY"
```

```json
{
  "sends": [
    { "id": 812, "messageId": "3EB0C767D26A1D8E2F9B", "chat": "5511900000001@s.whatsapp.net", "kind": "text", "source": "api", "status": "read", "createdAt": "2026-12-23T14:03:10Z", "updatedAt": "2026-12-23T14:05:42Z" }
  ],
  "next": "811"
}
```

| Campo | Significado |
|---|---|
| `status` | `sent`, depois `delivered`, `read` e `played` (áudios de voz e vídeos) conforme chegam as confirmações; `failed` quando o WhatsApp ou a Meta recusou (`error` diz por quê); `blocked` quando o contato está na lista de descadastro. |
| `source` | `api` para as mensagens que você pediu, `auto` para as respostas automáticas da API (confirmações de descadastro, a mensagem depois de recusar uma ligação). |
| `kind` | `text`, `image`, `video`, `audio`, `document`, `sticker`, `contact` ou `contacts`, `reaction`, `edit`, `revoke` (apagada), `template`, `buttons`, `list`… |

Filtros: `status`, `chat` (um número de telefone, reconhecido com e sem o nono dígito, ou um JID),
`limit` (de 1 a 200, padrão 50) e `before` (passe o `next` da página anterior para ler os mais
antigos; quando `next` não vem, não há mais).

O registro guarda `SEND_LOG_DAYS` dias (padrão `30`, até `365`). `SEND_LOG_DAYS=0` o desliga: nada
é gravado e `GET /sends` responde `409`.

## Acesso

A lista de descadastro e o registro de envios exigem a chave da instância ou a de admin: uma chave
limitada não os lê nem os altera. No painel, abra uma instância: a seção **Descadastro** configura
as palavras e mostra a lista, e o **Registro de envios** fica na seção **Envios**.
