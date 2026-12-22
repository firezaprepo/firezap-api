# Primeiros passos

Do zero até uma mensagem enviada e outra recebida, com `curl`. Você precisa do servidor no ar e da
chave de admin (`FZ_ADMIN_KEY`, definida na instalação). Nos exemplos:

```bash
export API=https://api.example.com
export FZ_ADMIN_KEY=fz_admin_xxx
```

## 1. Crie uma instância

Uma instância é um número de WhatsApp. Escolha um id (de 3 a 40 letras minúsculas, dígitos ou
hífens):

```bash
curl -X POST "$API/instances" \
  -H "Authorization: Bearer $FZ_ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{"id": "meu-numero", "name": "Recepção da loja"}'
```

```json
{
  "instance": { "id": "meu-numero", "name": "Recepção da loja", "status": "disconnected", "...": "..." },
  "apiKey": "fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "note": "Save the apiKey now: it is shown only once."
}
```

Guarde a `apiKey`: é a **chave da instância**, e o servidor só guarda o hash dela. Entregue essa
chave ao sistema que usa esse número; a chave de admin fica para a administração.

```bash
export INSTANCE_KEY=fzk_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

## 2. Conecte o número

### Por QR code

Inicie a conexão e leia o QR code:

```bash
curl -X POST "$API/instances/meu-numero/connect" -H "Authorization: Bearer $INSTANCE_KEY"
curl "$API/instances/meu-numero/qr" -H "Authorization: Bearer $INSTANCE_KEY"
```

```json
{ "status": "qr", "code": "2@AbCdEf...", "expiresAt": "2026-12-22T14:03:30Z", "image": "data:image/png;base64,iVBORw0..." }
```

`image` é um PNG que vai direto num `<img src>`. No celular: **WhatsApp > Aparelhos conectados >
Conectar um aparelho**, e escaneie. O código muda depois de `expiresAt`: consulte a rota de novo.
Se o `status` vier `connecting`, espere um segundo e pergunte outra vez.

### Ou por código de pareamento

Sem câmera: peça um código para o número que vai ser conectado e digite no celular.

```bash
curl -X POST "$API/instances/meu-numero/pair" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"phone": "5511900000001"}'
```

```json
{ "code": "ABCD-EFGH", "hint": "On the phone: WhatsApp > Linked devices > Link a device > Link with phone number instead." }
```

No celular: **Aparelhos conectados > Conectar um aparelho > Conectar com número de telefone**.

### Confira o status

```bash
curl "$API/instances/meu-numero" -H "Authorization: Bearer $INSTANCE_KEY"
```

Quando o `status` for `connected`, `phone` mostra o número conectado. A partir daí a instância
reconecta sozinha, inclusive depois de reiniciar o servidor.

## 3. Configure um webhook

Diga à API para onde mandar os eventos desse número:

```bash
curl -X PUT "$API/instances/meu-numero/webhook" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"url": "https://api.example.com/whatsapp/eventos"}'
```

```json
{ "url": "https://api.example.com/whatsapp/eventos", "secretSet": true, "secret": "3f9a0c7e...", "note": "Save the secret now: it is shown only once." }
```

Guarde o `secret`: todo evento leva um cabeçalho `X-FireZAP-Signature` feito com ele, para o seu
receptor saber que a requisição veio mesmo do seu servidor. Veja
[Webhooks e eventos](04-webhooks-and-events.md).

Ainda não tem receptor? Acompanhe os eventos ao vivo:

```bash
curl -N "$API/instances/meu-numero/events" -H "Authorization: Bearer $INSTANCE_KEY"
```

## 4. Envie um texto

```bash
curl -X POST "$API/instances/meu-numero/messages/text" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511900000002", "text": "Olá, aqui é a FireZAP API!"}'
```

```json
{ "id": "3EB0A1B2C3D4E5F60718", "to": "5511900000002@s.whatsapp.net" }
```

`id` é o id da mensagem no WhatsApp: as confirmações (`message.status`) se referem a ele, e também
respostas, reações, edições e exclusões. Uma resposta `429` quer dizer que um limite de envio
segurou a mensagem e **nada foi enviado**: espere `retryAfter` segundos (veja
[Limites de envio](06-sending-limits.md)).

## 5. Receba uma mensagem

Quando alguém escreve para o número, o seu webhook recebe um `POST` assim:

```json
{
  "id": "5f1c2a9e8b7d6c5b4a392817",
  "event": "message.received",
  "instance": "meu-numero",
  "timestamp": "2026-12-22T14:03:11Z",
  "data": {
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
}
```

Responda com qualquer status `2xx`, rápido; faça o trabalho pesado depois. Repare que `chat` pode
ser um LID (que não é número de telefone): use `chatPn` / `senderPn` quando você identifica as
conversas pelo telefone.

Para responder na mesma conversa, envie para `chat` (ou `chatPn`), se quiser citando a mensagem:

```bash
curl -X POST "$API/instances/meu-numero/messages/text" \
  -H "Authorization: Bearer $INSTANCE_KEY" -H "Content-Type: application/json" \
  -d '{"to": "100000000000001@lid", "text": "Abrimos sim, das 9h às 13h!", "replyTo": {"messageId": "3EB0A1B2C3D4E5F60718", "text": "Oi! Vocês abrem no sábado?"}}'
```

## E depois?

- Mídia, cartões de contato, reações, edições e exclusões: **Messages** na referência da API.
- Grupos, comunidades e canais: as seções deles na referência.
- Um receptor só para todos os números do servidor: o webhook global, em
  [Webhooks e eventos](04-webhooks-and-events.md).
- Usar a API a partir de um assistente de IA: [MCP](07-mcp.md).
