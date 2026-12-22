# Etiquetas (WhatsApp Business)

O WhatsApp Business deixa um número organizar as conversas com etiquetas coloridas ("Novo
cliente", "Pagamento pendente", "VIP"…). A API lê as etiquetas, altera, e coloca em conversas e
mensagens, e tudo o que ela faz aparece no celular e nos outros aparelhos conectados, como se
tivesse sido feito ali.

## De onde vêm as etiquetas

O WhatsApp não tem uma chamada para "listar as etiquetas". Elas ficam no estado da conta (o mesmo
lugar das conversas fixadas, silenciadas e arquivadas) e chegam ao aparelho conectado como
alterações. A API guarda uma cópia no banco e a atualiza a cada alteração:

- **Número conectado com esta versão ou depois** recebe todas as etiquetas na primeira
  sincronização depois de conectar.
- **Número conectado antes** recebe uma leitura completa das etiquetas cerca de um minuto depois
  de se conectar.
- Daí em diante, cada alteração, no celular ou pela API, atualiza a cópia e vira evento (veja
  abaixo).

`GET /instances/{id}/labels` responde a partir dessa cópia, mesmo com o número desconectado.
`syncedAt` diz quando todas as etiquetas foram lidas do WhatsApp pela última vez; fica `null` até
a primeira leitura terminar. Enquanto estiver `null`, as rotas que alteram etiquetas respondem
`409` com `retryAfter`: uma etiqueta nova recebe o próximo id livre, e adivinhar esse id sem a
lista completa poderia sobrescrever outra etiqueta.

Se a cópia parecer errada, `POST /instances/{id}/labels/sync` lê tudo de novo. Ela lê o estado
inteiro da conta, então não use como rotina.

## Gerenciando etiquetas

```bash
# Listar
curl https://api.example.com/instances/meu-numero/labels \
  -H "Authorization: Bearer $INSTANCE_KEY"

# Criar (color: de 0 a 19, as 20 cores do WhatsApp Business, pela posição)
curl -X POST https://api.example.com/instances/meu-numero/labels \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Aguardando pagamento", "color": 3}'

# Renomear ou trocar a cor (só os campos enviados mudam)
curl -X PUT https://api.example.com/instances/meu-numero/labels/6 \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Pagamento pendente"}'

# Apagar (sai também de todas as conversas)
curl -X DELETE https://api.example.com/instances/meu-numero/labels/6 \
  -H "Authorization: Bearer $INSTANCE_KEY"
```

As etiquetas que o próprio WhatsApp Business cria vêm com `type: "predefined"` e um
`predefinedId`; renomeá-las mantém isso. Numa conta pessoal a lista pode trazer as listas de
conversas do WhatsApp (`unread`, `groups`, `favorites`…), que usam o mesmo mecanismo.

## Etiquetando conversas e mensagens

```bash
# Colocar a etiqueta 5 numa conversa
curl -X POST https://api.example.com/instances/meu-numero/labels/5/chats \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"chat": "5511900000001"}'

# Tirar
curl -X POST https://api.example.com/instances/meu-numero/labels/5/chats \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"chat": "5511900000001", "labeled": false}'

# Etiquetas de uma conversa, e conversas com uma etiqueta
curl https://api.example.com/instances/meu-numero/chats/5511900000001/labels -H "Authorization: Bearer $INSTANCE_KEY"
curl https://api.example.com/instances/meu-numero/labels/5/chats -H "Authorization: Bearer $INSTANCE_KEY"
```

`chat` aceita número de telefone (com ou sem o nono dígito), JID de grupo ou LID. O WhatsApp
guarda a conversa privada pelo LID da pessoa depois que as conversas da conta passaram para LID,
então as respostas podem trazer `chat` como LID, com o número em `chatPn`.

`POST /instances/{id}/labels/{labelId}/messages` etiqueta uma mensagem, com o `chat` e o
`messageId` do evento `message.received` dela.

Etiquetar não é mensagem: não passa pela fila de envio nem conta nos limites de envio.

## Eventos

| Evento | Quando |
|---|---|
| `label.update` | Uma etiqueta foi criada, renomeada, mudou de cor ou foi apagada (`deleted: true`). |
| `label.chat` | Uma conversa ganhou uma etiqueta (`labeled: true`) ou perdeu. |
| `label.message` | Uma mensagem ganhou ou perdeu uma etiqueta. |

Vêm de alterações no celular, em outros aparelhos conectados e pela API. A primeira leitura das
etiquetas é guardada sem gerar eventos. Veja [Webhooks e eventos](04-webhooks-and-events.md).

## Chaves

Listar etiquetas e ver quais conversas têm cada uma exige chave com acesso `read`; etiquetar
conversas e mensagens exige `send`; criar, renomear, apagar e ler tudo de novo exige a chave da
instância (ou a de admin). Uma [chave limitada](03-authentication.md#chaves-limitadas) presa a
alguns chats só etiqueta esses chats e só os vê na lista de conversas da etiqueta.
