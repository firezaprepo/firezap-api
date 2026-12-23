# Glossário

**Instância** — Um número de WhatsApp conectado ao servidor. Tem um id que você escolhe (`meu-numero`) e chave,
webhook, configurações, fila de envio e limites próprios. Um servidor roda muitas instâncias.

**Chave de admin** — A chave do servidor inteiro, vinda de `FZ_ADMIN_KEY`. Administra as instâncias e o webhook
global, e funciona em todas as rotas de instância.

**Chave da instância** — A chave de uma instância (`fzk_…`), mostrada uma única vez na criação ou na troca. Só
funciona nas rotas daquela instância.

**Aparelho conectado** — O jeito como a API se conecta: como um dos "Aparelhos conectados" do celular, igual ao WhatsApp
Web. O celular mostra o nome definido em `DEVICE_NAME`.

**QR code** — Uma das formas de conectar um número: escanear no celular o código de `GET /instances/{id}/qr`. O
código muda depois de pouco tempo.

**Código de pareamento** — A outra forma de conectar: um código de 8 caracteres, de `POST /instances/{id}/pair`, que você
digita no celular (Conectar com número de telefone). Não precisa de câmera.

**JID** — Um endereço do WhatsApp: `usuario@servidor`. `5511900000001@s.whatsapp.net` é uma pessoa pelo
número de telefone, `…@lid` uma pessoa pelo LID, `…@g.us` um grupo, `…@newsletter` um canal,
`status@broadcast` o feed de Status.

**PN (JID do telefone)** — A forma `…@s.whatsapp.net` de uma pessoa, que contém o número de telefone dela. Campos
terminados em `Pn` (`senderPn`, `chatPn`, `callerPn`, `ownerPn`, `participantPn`) trazem essa
forma quando ela é conhecida.

**LID** — Um id do WhatsApp para uma pessoa que **não** é o número de telefone dela (`100000000000001@lid`).
O WhatsApp usa cada vez mais, principalmente em grupos e para quem não está nos contatos. A API
preenche os campos `…Pn` sempre que o WhatsApp informa o telefone correspondente.

**Nono dígito** — Os celulares brasileiros ganharam um nono dígito, mas muitas contas de WhatsApp ainda usam a forma
de oito dígitos. A API testa as duas e envia para a que existe.

**Id da mensagem** — O id que o WhatsApp dá a uma mensagem (`3EB0A1B2C3D4E5F60718`). Volta em todo envio e vem em
`message.received`; é usado por confirmações, respostas, reações, edições e exclusões.

**Conversa (chat)** — Uma conversa privada com uma pessoa, um grupo, um canal ou o feed de Status. O `chatType` de
`message.received` diz qual.

**Webhook** — Uma URL sua que recebe os eventos por `POST` HTTP. Há um por instância, mais o webhook global.

**Webhook global** — Uma URL só, definida com a chave de admin, que recebe os eventos de todas as instâncias.

**Evento** — Algo que aconteceu com um número (`message.received`, `message.status`, `connection.update`,
`group.update`, `call.update`, `send.paused`, `label.update`, `label.chat`, `label.message`, `template.status`, `optout.update`, `poll.vote`, `chat.update`, `blocklist.update`, `privacy.update`), entregue num envelope comum.

**Envelope** — O JSON em volta de todo evento: `id`, `event`, `instance`, `timestamp`, `data`.

**Assinatura** — O cabeçalho `X-FireZAP-Signature`: um HMAC-SHA256 do corpo com o segredo do webhook, para o seu
receptor conferir que a requisição veio do seu servidor.

**Fila de saída (outbox)** — A tabela onde os eventos esperam até o webhook aceitá-los. É ela que faz a entrega sobreviver a
reinícios e a quedas do receptor, e que guarda os eventos falhos para reenvio manual.

**Pelo menos uma vez** — A garantia de entrega: todo evento chega, mas alguns podem chegar duas vezes. Descarte
duplicatas pelo `id`.

**Evento falho** — Um evento que esgotou as tentativas de entrega. Fica guardado por
`WEBHOOK_FAILED_RETENTION_HOURS` para ser reenviado ou descartado.

**Monitor de eventos** — O stream ao vivo de eventos (Server-Sent Events) em `GET /instances/{id}/events` e `GET /events`.

**Fila de envio** — A fila de ações de saída de cada instância: uma de cada vez, em ordem, dentro dos limites de
envio.

**Limites de envio** — O ritmo (intervalo, por minuto, por hora), as cotas diárias opcionais e a pausa depois de falhas,
que protegem a reputação do número.

**Pausa depois de falhas** — O envio para por um tempo depois de várias falhas seguidas (`send.paused`).

**Grupo** — Um grupo do WhatsApp (`…@g.us`). Para alterar, este número precisa ser admin, como no celular.

**Comunidade** — Uma comunidade do WhatsApp: reúne grupos relacionados, com um grupo de avisos onde só os admins
publicam. Comunidades também têm id `…@g.us`.

**Grupo de avisos** — O grupo padrão de uma comunidade, criado junto com ela, onde só os admins mandam mensagem.

**Announce / locked** — Configurações de grupo: `announce` = só admins mandam mensagem; `locked` = só admins editam os
dados do grupo.

**Link de convite** — `https://chat.whatsapp.com/<código>`: entra num grupo. Dá para ver a prévia, revogar e gerar outro.

**Canal (newsletter)** — Um Canal do WhatsApp (`…@newsletter`), transmissão de mão única. "Newsletter" é o nome técnico.
Donos e admins podem publicar nele.

**Status** — Os stories de 24 horas do WhatsApp. Publicações de Status chegam como `message.received` com
`chatType: status`.

**Push name** — O nome que a pessoa colocou no próprio WhatsApp (`pushName`). Não é o nome salvo nos seus contatos.

**Presença** — O indicador de "digitando…" ou "gravando áudio…" numa conversa.

**Confirmação** — O aviso de que uma mensagem foi entregue, lida ou reproduzida (`message.status`).

**Revoke** — Apagar uma mensagem para todos. Chega como `type: revoke`, com o id da mensagem apagada em
`target`.

**MCP** — Model Context Protocol, o padrão que os assistentes de IA usam para chamar ferramentas. O servidor MCP
da API fica em `POST /mcp`.
