# Webhooks e eventos

Tudo o que acontece com um número vira um **evento**: chega uma mensagem, chega uma confirmação, a
conexão cai, um grupo muda, toca uma chamada. Os eventos vão para:

- o **webhook da instância**: uma URL por instância, definida com `PUT /instances/{id}/webhook`;
- o **webhook global**: uma URL só, que recebe os eventos de todas as instâncias, definida com a
  chave de admin (`PUT /webhook`);
- o **monitor de eventos**: um stream ao vivo, que funciona mesmo sem webhook nenhum (veja
  [Monitor de eventos](05-event-monitor.md)).

O mesmo evento vai para os três, com o mesmo corpo e o mesmo `id`.

## O envelope

Todo evento é um `POST` com JSON neste envelope:

```json
{
  "id": "5f1c2a9e8b7d6c5b4a392817",
  "event": "message.received",
  "instance": "meu-numero",
  "timestamp": "2026-12-22T14:03:11Z",
  "data": { "...": "depende do evento" }
}
```

| Campo | Significado |
|---|---|
| `id` | Único por evento. Uma entrega repetida tem o mesmo `id`: use-o para descartar duplicatas. |
| `event` | O nome do evento (abaixo). |
| `instance` | A instância dona do evento (essencial no webhook global). |
| `timestamp` | Quando o servidor emitiu o evento, em UTC. |
| `data` | O conteúdo, diferente para cada evento. |

Cabeçalhos da requisição: `Content-Type: application/json`, `User-Agent: FireZAP-API-Webhook/1` e
`X-FireZAP-Signature` (abaixo).

## Eventos

| Evento | Quando |
|---|---|
| `connection.update` | O status da conexão mudou, ou o fluxo do QR terminou sem conectar. |
| `message.received` | Uma mensagem em qualquer conversa do número, inclusive as digitadas no celular. |
| `message.status` | Uma mensagem enviada pelo número foi entregue, lida ou reproduzida. |
| `group.update` | Mudou o nome, a descrição, as configurações ou os membros de um grupo, ou o número entrou num grupo. |
| `call.update` | Uma chamada tocou, foi aceita, recusada ou encerrada. |
| `send.paused` | O envio foi pausado depois de várias falhas seguidas. |
| `label.update` | Uma etiqueta do WhatsApp Business foi criada, renomeada, mudou de cor ou foi apagada. |
| `label.chat` | Uma conversa ganhou ou perdeu uma etiqueta. |
| `label.message` | Uma mensagem ganhou ou perdeu uma etiqueta. |
| `template.status` | Modo Cloud API: a Meta aprovou, recusou ou pausou um template. |
| `poll.vote` | Alguém votou numa enquete, mudou o voto ou o retirou. |
| `chat.update` | Uma conversa foi arquivada, fixada, silenciada, marcada como lida ou não lida, limpa ou apagada. |
| `blocklist.update` | Alguém foi bloqueado ou desbloqueado no celular ou em outro aparelho. |
| `privacy.update` | A privacidade mudou no celular ou em outro aparelho. |
| `optout.update` | Um contato entrou na lista de descadastro (enviou uma palavra de parada, ou foi incluído por requisição) ou saiu dela. |

O esquema completo de cada `data` está em **Eventos de webhook**, no menu. Um resumo:

### connection.update

```json
{ "status": "connected" }
```

`status` é `disconnected`, `connecting`, `qr` (um QR code novo está pronto), `connected` ou
`logged_out` (o número foi desconectado do aparelho: conecte de novo). `reason` aparece quando o
fluxo do QR acabou sem leitura (por exemplo `timeout`). Um número conectado que cai reconecta
sozinho: espere um `disconnected` seguido de `connected`.

### message.received

```json
{
  "id": "3EB0A1B2C3D4E5F60718",
  "chat": "100000000000001@lid",
  "sender": "100000000000001@lid",
  "senderPn": "5511900000002@s.whatsapp.net",
  "chatPn": "5511900000002@s.whatsapp.net",
  "fromMe": false,
  "isGroup": false,
  "chatType": "private",
  "pushName": "Maria",
  "timestamp": "2026-12-22T14:03:10Z",
  "type": "text",
  "text": "Oi! Vocês abrem no sábado?"
}
```

- `chat` e `sender` vêm como o WhatsApp manda, muitas vezes um **LID** (`…@lid`), que não é número
  de telefone. `senderPn` e, em conversa privada, `chatPn` trazem o JID do telefone quando ele é
  conhecido.
- `fromMe: true` nas mensagens enviadas pelo número, pela API ou digitadas no celular.
- `chatType`: `private`, `group`, `status` (o Status do WhatsApp), `broadcast` ou `newsletter`
  (um Canal). Filtre o que você não trata: provavelmente você não quer abrir atendimento para o
  Status de alguém.
- `type`: `text`, `image`, `video`, `audio`, `document`, `sticker`, `location`, `contact`,
  `contacts`, `poll`, `event`, `group_invite`, `reaction`, `revoke`, `edit` ou `other`.
- `text`: o texto ou a legenda; em `edit`, o texto novo; em `reaction`, o emoji (vazio quando a
  reação foi retirada); em localização, contato, enquete, evento e convite de grupo, o nome.
- `target`: em `revoke` (apagada para todos), `edit` e `reaction`, o id da mensagem afetada.
- `media`: em imagem, vídeo, áudio, documento e figurinha. Devolva esse objeto para
  `POST /instances/{id}/media/download` para baixar o arquivo. `media.ptt` indica mensagem de voz
  e `media.videoNote` um vídeo redondo. O WhatsApp guarda a mídia por tempo limitado: baixe o que
  precisar assim que chegar.
- `contacts` (`contact`, `contacts`): uma lista de `{name, vcard}`; os números estão nas linhas
  `TEL` do vCard. `location`: `latitude`, `longitude`, `name`, `address`, `url`, e `live: true`
  para localização em tempo real (só o ponto inicial é entregue). `poll`: `name`, `options`,
  `selectable` (cada voto chega como o evento `poll.vote`).
- `replyTo`: quando a mensagem responde a outra, o `id` e o `participant` dela.
- `rawType`: em `other`, o nome do campo do WhatsApp, para nada chegar calado.

### message.status

```json
{ "ids": ["3EB0A1B2C3D4E5F60718"], "chat": "100000000000001@lid", "status": "read", "timestamp": "2026-12-22T14:05:00Z", "chatPn": "5511900000002@s.whatsapp.net" }
```

`status` é `delivered`, `read` ou `played` (mensagem de voz ou vídeo reproduzido). Uma confirmação
pode cobrir vários `ids`. Em grupo cada membro manda a própria confirmação, identificada por
`participant` e `participantPn`. Confirmação de leitura só chega de quem deixa ela ligada.

O mesmo recibo pode chegar mais de uma vez, cada um com o seu `id` de evento: o WhatsApp manda um
por aparelho da pessoa (celular, WhatsApp Web, computador). Trate o `status` como um estado que só
anda para a frente (`delivered` → `read` → `played`) e guarde o mais adiantado que você já viu.

### group.update

Só vêm os campos que mudaram:

```json
{ "chat": "120363000000000001@g.us", "sender": "100000000000009@lid", "senderPn": "5511900000001@s.whatsapp.net", "join": ["100000000000001@lid"] }
```

Campos possíveis: `name`, `description`, `announce`, `locked`, `join`, `leave`, `promote`,
`demote`, `joinReason`, `inviteReset: true` (o link foi revogado; o link novo não é enviado) e
`joined: true` (este número entrou ou foi adicionado ao grupo).

### call.update

```json
{ "callId": "A1B2C3D4E5F60718293A4B5C6D7E8F90", "status": "offer", "from": "100000000000001@lid", "caller": "100000000000001@lid", "callerPn": "5511900000002@s.whatsapp.net", "timestamp": "2026-12-22T14:03:10Z", "video": false }
```

`status` é `offer` (tocando), `accept`, `reject` ou `terminate` (com `reason` quando o WhatsApp
informa). `group` aparece em chamada de grupo. A API não atende chamadas. Recuse uma com
`POST /instances/{id}/calls/reject` (`callId` e `from`), ou todas com a configuração
`rejectCalls`; aí o evento vem com `autoRejected: true`.

### send.paused

```json
{ "failures": 5, "until": "2026-12-22T14:20:00Z", "lastError": "this number is not on WhatsApp: +5511900000099 (checked with and without the ninth digit)" }
```

Veja [Limites de envio](06-sending-limits.md).

### label.update, label.chat, label.message

```json
{ "labelId": "5", "name": "VIP", "color": 7, "deleted": false }
{ "labelId": "5", "chat": "123456789012345@lid", "chatPn": "5511900000001@s.whatsapp.net", "labeled": true }
{ "labelId": "5", "chat": "5511900000001@s.whatsapp.net", "messageId": "3EB0C767D26A1D8E2F9B", "labeled": true }
```

Veja [Etiquetas](12-labels.md).

### optout.update

```json
{ "chat": "5511900000001@s.whatsapp.net", "chatPn": "5511900000001@s.whatsapp.net", "optedOut": true, "source": "keyword", "word": "parar" }
```

`source` é `keyword` (o contato enviou `word`) ou `api`. Veja [Descadastro e registro de envios](14-opt-out-and-send-log.md).

### poll.vote

```json
{ "pollId": "3EB0A1B2C3D4E5F60718", "name": "Qual dia fica melhor?", "chat": "120363000000000001@g.us", "voter": "100000000000002@lid", "voterPn": "5511900000002@s.whatsapp.net", "fromMe": false, "selected": ["Quarta"] }
```

Um voto novo substitui o anterior da mesma pessoa; `selected: []` quer dizer que o voto foi retirado. Numa enquete que a API não conhece, `selectedHashes` vem no lugar dos nomes. Veja [Localização, enquetes, status e perfil](15-location-polls-status-profile.md).

### chat.update

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "pinned": true, "timestamp": "2026-12-23T15:10:00Z" }
```

Traz o campo que mudou: `archived`, `pinned`, `muted` (com `mutedUntil` no silêncio com prazo), `unread`, `cleared` ou `deleted`. Mudanças feitas pela API também chegam. Veja [Conversas, bloqueio e privacidade](16-chats-blocking-privacy.md).

### blocklist.update

```json
{ "chat": "100000000000002@lid", "chatPn": "5511900000002@s.whatsapp.net", "blocked": true }
```

Um evento por pessoa. Quando o WhatsApp só avisa que a lista mudou, a API a lê e compara com a última que viu; `reload: true` (e sem conversa) só vem quando ela não tinha com o que comparar: leia `GET /instances/{id}/blocklist` de novo.

### privacy.update

```json
{ "changed": ["lastSeen"], "settings": { "lastSeen": "contacts", "online": "all", "profilePhoto": "all", "about": "all", "readReceipts": "all", "groupAdd": "all", "callAdd": "all" } }
```

## Conferindo a assinatura

Quando o webhook tem segredo (e sempre tem depois que uma URL é definida: se você não mandar um, o
servidor gera), toda requisição leva:

```
X-FireZAP-Signature: sha256=<HMAC-SHA256 em hexadecimal do corpo bruto, com o segredo como chave>
```

Calcule o HMAC sobre o **corpo bruto da requisição, byte a byte**, antes de interpretar o JSON, e
compare em tempo constante.

Node.js (Express):

```js
const crypto = require("crypto");
const express = require("express");
const app = express();

app.post("/whatsapp/eventos", express.raw({ type: "application/json" }), (req, res) => {
  const esperado = "sha256=" + crypto.createHmac("sha256", process.env.FIREZAP_SECRET).update(req.body).digest("hex");
  const recebido = req.get("X-FireZAP-Signature") || "";
  if (recebido.length !== esperado.length || !crypto.timingSafeEqual(Buffer.from(recebido), Buffer.from(esperado))) {
    return res.sendStatus(401);
  }
  const evento = JSON.parse(req.body);
  res.sendStatus(200);       // responda primeiro...
  tratar(evento);            // ...e trabalhe depois
});
```

PHP:

```php
$corpo = file_get_contents('php://input');
$esperado = 'sha256=' . hash_hmac('sha256', $corpo, getenv('FIREZAP_SECRET'));
$recebido = $_SERVER['HTTP_X_FIREZAP_SIGNATURE'] ?? '';
if (!hash_equals($esperado, $recebido)) {
    http_response_code(401);
    exit;
}
$evento = json_decode($corpo, true);
http_response_code(200);
```

Python (Flask):

```python
import hashlib, hmac, os
from flask import Flask, request, abort

app = Flask(__name__)

@app.post("/whatsapp/eventos")
def eventos():
    corpo = request.get_data()
    esperado = "sha256=" + hmac.new(os.environ["FIREZAP_SECRET"].encode(), corpo, hashlib.sha256).hexdigest()
    if not hmac.compare_digest(esperado, request.headers.get("X-FireZAP-Signature", "")):
        abort(401)
    evento = request.get_json()
    return "", 200
```

O webhook global assina com o **próprio** segredo, não com os segredos das instâncias.

## Entrega: pelo menos uma vez

Todo evento é gravado numa **fila de saída** (outbox) no banco antes de ser enviado, e sai de lá
quando o seu servidor responde `2xx`. Qualquer outra coisa (outro status, demora maior que
`WEBHOOK_TIMEOUT` segundos, erro de conexão) é falha, e o evento é tentado de novo depois de:

| Tentativa | Espera antes |
|---|---|
| 1ª | enviada na hora |
| 2ª | 5 s |
| 3ª | 30 s |
| 4ª | 2 min |
| 5ª | 10 min |
| 6ª | 30 min |
| 7ª | 1 h |

Cerca de 1 h 40 min no total, tempo para o receptor voltar de um deploy ou de uma queda curta. Se a
API reiniciar no meio, nada se perde: a fila está no banco.

**Um receptor fora do ar não segura os outros.** Cada webhook tem a sua própria pista: no máximo
quatro entregas ao mesmo tempo (dezesseis para o webhook global). Quando um receptor estoura o
tempo, recusa a conexão ou responde `5xx`, `429` ou `408`, a pista dele pausa pelo tempo da próxima
espera de tentativa (até 5 minutos) e depois tenta um evento por vez até o receptor voltar a
responder; enquanto isso, os eventos das outras instâncias seguem saindo. Outro `4xx` é uma
resposta sobre aquele evento e não pausa a pista. Com a pista pausada, os eventos dela esperam sem
ser tentados; os que passam de todas as esperas somadas (cerca de 1 h 40 min) viram eventos falhos,
como abaixo.

O que isso significa para o seu receptor:

- **Descarte duplicatas pelo `id`.** A entrega é *pelo menos uma vez*: um evento cuja resposta se
  perdeu (uma queda na hora errada, um timeout depois de você já ter processado) é enviado de novo
  com o mesmo `id`.
- **Não conte com a ordem.** Até quatro entregas ao seu webhook correm em paralelo, e um evento reenviado chega
  depois de outros mais novos. Use o `timestamp` e os ids das mensagens para ordenar.
- **Responda rápido.** Confirme com `2xx` e faça o trabalho demorado depois; um receptor que passa
  de `WEBHOOK_TIMEOUT` (10 s por padrão) conta como falha mesmo que termine.
- As novas tentativas vão para a URL configurada **agora**, então corrigir uma URL errada basta.
- Remover o webhook descarta os eventos que ainda esperavam por ele.

Se o banco estiver fora do ar na hora de um evento, o servidor manda direto da memória, com três
tentativas rápidas (2 s, 10 s, 30 s); esse evento se perde se o processo parar nesse meio-tempo.

## Eventos que falharam

Um evento que esgota as tentativas fica guardado como **falho** por
`WEBHOOK_FAILED_RETENTION_HOURS` (72 por padrão; `0` descarta na hora). O corpo continua no
servidor; a lista mostra o que era:

```bash
curl "https://api.example.com/instances/meu-numero/webhook/failures?limit=100" -H "Authorization: Bearer $INSTANCE_KEY"
```

```json
{ "failures": [ { "id": 42, "eventId": "5f1c2a9e8b7d6c5b4a392817", "event": "message.received", "attempts": 7, "lastError": "unexpected status 503", "createdAt": "2026-12-22T10:00:00Z", "failedAt": "2026-12-22T11:41:00Z" } ] }
```

Com o receptor consertado, reenvie (com uma rodada nova de tentativas) ou descarte. Sem corpo, a
ação vale para todos os eventos falhos; com `{"ids": [...]}` (até 500), só para esses:

```bash
curl -X POST "https://api.example.com/instances/meu-numero/webhook/failures/retry" -H "Authorization: Bearer $INSTANCE_KEY"
curl -X POST "https://api.example.com/instances/meu-numero/webhook/failures/discard" -H "Authorization: Bearer $INSTANCE_KEY" \
  -H "Content-Type: application/json" -d '{"ids": [42]}'
```

`GET /instances/{id}` mostra os contadores em `webhook.pending` e `webhook.failed`, e o painel tem
as mesmas ações.

## O webhook global

Para uma plataforma que hospeda muitos números, um receptor só para tudo é mais simples que um
webhook por instância. O webhook global recebe os eventos de **todas** as instâncias, além do
webhook próprio de cada uma. Só com a chave de admin:

```bash
curl -X PUT https://api.example.com/webhook \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" -H "Content-Type: application/json" \
  -d '{"url": "https://api.example.com/whatsapp/todos-os-eventos"}'
```

```json
{ "url": "https://api.example.com/whatsapp/todos-os-eventos", "secretSet": true, "secret": "9b8a7c6d...", "note": "Save the secret now: it is shown only once." }
```

- Mesmo envelope; leia `instance` para saber de qual número é o evento.
- Assinado com o segredo global (gerado e mostrado uma vez quando você não manda um; um segredo
  que você manda nunca é devolvido).
- Fila, tentativas e eventos falhos próprios: `GET /webhook/failures`,
  `POST /webhook/failures/retry`, `POST /webhook/failures/discard`, com as mesmas regras acima.
- `GET /webhook` mostra a URL, se há segredo definido, e os contadores `pending` e `failed`.
- Uma `url` vazia desliga o webhook global e apaga o segredo.
- Quando uma instância é apagada, os eventos dela que ainda esperavam o webhook global também são
  descartados.

Um evento entregue aos dois webhooks leva o **mesmo `id`** nos dois. Se os dois apontam para o
mesmo sistema, descarte duplicatas pelo `id` entre eles.

## Regras de endereço

A URL do webhook (e toda URL de mídia que o servidor baixa) precisa ser `http` ou `https`, sem
usuário nem senha, e não pode resolver para endereço de loopback, privado, link-local, CGNAT, de
documentação, de benchmark ou reservado. Em endereços NAT64 (`64:ff9b::/96`) e 6to4 (`2002::/16`),
o que se confere é o IPv4 de dentro. Sem isso, quem pudesse configurar um webhook faria o servidor chamar a própria rede
interna. A checagem acontece quando a URL é salva **e** de novo a cada conexão, então uma mudança
de DNS depois não fura a regra.

Se o receptor roda no mesmo host ou na mesma rede Docker e todas as instâncias são suas, defina
`WEBHOOK_ALLOW_PRIVATE=true`. Endereços link-local (inclusive o serviço de metadados da nuvem em
`169.254.169.254`) continuam bloqueados mesmo assim.
