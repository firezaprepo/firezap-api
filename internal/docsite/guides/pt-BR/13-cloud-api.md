# Modo Cloud API

Uma instância chega ao WhatsApp de um de dois jeitos:

- **Modo Web** (o padrão): o número é conectado como aparelho, como no WhatsApp Web, com QR code
  ou código de pareamento.
- **Modo Cloud API**: a instância usa um número da Plataforma WhatsApp Business oficial da Meta.
  Nada é conectado: a API chama a Graph API da Meta com o seu token de acesso, e a Meta envia as
  mensagens recebidas para um webhook da API.

A sua integração usa as mesmas rotas e recebe os mesmos eventos nos dois modos. Passar um número
para a Cloud API mantém a chave de API da instância, as chaves limitadas e o webhook.

Use a Cloud API quando precisar das garantias da Meta: sem risco de banimento por usar um cliente
não oficial, volume alto, templates para iniciar conversas e o selo verde de empresa verificada.
Em troca, a Meta cobra pelas conversas iniciadas por template e só entrega mensagens livres até
24 horas depois da última mensagem do contato.

## O que você precisa da Meta

1. Um app da Meta do tipo **Empresa** com o produto **WhatsApp** adicionado.
2. Uma **conta do WhatsApp Business** com um número registrado na Cloud API. A **identificação
   do número de telefone** (phone number ID) fica na página WhatsApp > Configuração da API do app
   e no Gerenciador do WhatsApp.
3. Um **token de acesso** de um **usuário do sistema** do seu Gerenciador de Negócios, com a
   permissão `whatsapp_business_messaging` (e `whatsapp_business_management` para gerenciar
   templates). O token temporário da página de Configuração da API serve para um primeiro teste,
   mas expira em um dia.
4. A **chave secreta do app** (Configurações do app > Básico). A API usa essa chave para conferir
   que os webhooks vêm mesmo da Meta.

## Configurando uma instância

Crie uma instância como de costume (ou use uma sem número conectado) e passe os dados da Cloud
API:

```bash
curl -X PUT https://api.example.com/instances/loja/cloud \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"phoneNumberId": "106540352242922", "accessToken": "EAAG…", "appSecret": "0123456789abcdef0123456789abcdef"}'
```

Primeiro a API pede os dados do número à Meta: um id ou token errado é recusado na hora (`400`),
e não no primeiro envio. Uma instância do modo Web com número conectado responde `409`: desconecte
antes. A resposta traz o que colar no app da Meta:

```json
{
  "phoneNumberId": "106540352242922",
  "displayPhoneNumber": "+55 11 90000-0001",
  "verifiedName": "Loja Exemplo",
  "qualityRating": "GREEN",
  "verifyToken": "q2Zx0b8N1d5mH3kT7vR9sW4yA6cE",
  "webhookUrl": "https://api.example.com/cloud/loja/webhook",
  "accessTokenSet": true,
  "appSecretSet": true
}
```

No app da Meta, abra WhatsApp > Configuração, coloque `webhookUrl` em **URL de retorno de
chamada** e `verifyToken` em **Verificar token**, salve e **assine o campo `messages`**. Sem essa
assinatura a Meta aceita a URL e não entrega nada. Para saber da análise dos templates, assine
também `message_template_status_update`.

`webhookUrl` vem de `PUBLIC_URL`; configure essa variável, ou a URL é montada a partir do endereço
em que a sua chamada chegou. A Meta só chama endereços `https`.

**Um app, vários números.** Um app tem uma URL de retorno para todos os seus números. Aponte para
qualquer uma das suas instâncias Cloud API daquele app: cada alteração vai para a instância do
seu número, entre as instâncias configuradas com a mesma chave secreta do app. Um número também
pode ter uma URL só dele (a substituição de webhook por número da Meta).

`GET /instances/{id}/cloud` mostra a configuração de novo (nunca o token nem a chave secreta).
`PUT` com só alguns campos muda só esses: mande um `accessToken` sozinho para trocar um token
vencido. `DELETE /instances/{id}/cloud`, ou `POST /instances/{id}/logout`, volta a instância para o
modo Web, sem número conectado.

## Enviando

`POST /instances/{id}/messages/text`, `/messages/media` e `/messages/reaction` funcionam como no
modo Web, com duas diferenças:

- **Só números de telefone.** A Cloud API não chega a grupos, canais nem LIDs.
- **A janela de 24 horas.** Mensagens livres só chegam ao contato até 24 horas depois da última
  mensagem dele. Fora disso, a Meta aceitaria a mensagem e avisaria a falha só depois; a API
  responde `422` na hora quando sabe que o contato escreveu pela última vez há mais de 24 horas.
  Um contato que a API nunca viu escrever (por exemplo, um que escreveu antes de a instância ser
  configurada) passa, e a janela fechada aparece depois como status `failed` com o código
  `131047`.

Para iniciar ou retomar uma conversa, envie um **template** aprovado no Gerenciador do WhatsApp:

```bash
curl -X POST https://api.example.com/instances/loja/messages/template \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "name": "atualizacao_pedido",
    "language": "pt_BR",
    "components": [
      {"type": "body", "parameters": [{"type": "text", "text": "Ana"}, {"type": "text", "text": "#1042"}]}
    ]
  }'
```

`components` vai para a Meta do jeito que chega, no
[formato da Cloud API](https://developers.facebook.com/docs/whatsapp/cloud-api/guides/send-message-templates):
variáveis, mídia do cabeçalho e botões. Deixe de fora para um template sem variáveis.

Um `200` quer dizer que a Meta aceitou a mensagem. Se ela foi entregue chega depois, em
`message.status`.

`POST /instances/{id}/chats/read` envia uma confirmação de leitura, da mensagem mais nova: o
WhatsApp marca com ela todas as mensagens anteriores da conversa.

## Botões e listas

A Cloud API entrega mensagens interativas oficialmente (aparelhos conectados não recebem, então o
modo Web responde `409`). Como toda mensagem livre, só chegam ao contato dentro da janela de 24
horas.

**Botões de resposta**, até três:

```bash
curl -X POST https://api.example.com/instances/loja/messages/buttons \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "header": "Pedido #1042",
    "text": "Podemos entregar amanhã de manhã?",
    "footer": "Loja Exemplo",
    "buttons": [{"id": "entrega-sim", "title": "Sim"}, {"id": "entrega-outro", "title": "Outro dia"}]
  }'
```

**Lista**, um botão que abre até dez opções em seções:

```bash
curl -X POST https://api.example.com/instances/loja/messages/list \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "to": "5511900000002",
    "text": "Escolha um horário para a visita",
    "button": "Ver horários",
    "sections": [
      {"title": "Manhã", "rows": [{"id": "h09", "title": "09:00"}, {"id": "h10", "title": "10:00"}]},
      {"title": "Tarde", "rows": [{"id": "h14", "title": "14:00", "description": "Último horário do dia"}]}
    ]
  }'
```

A escolha chega como `message.received` do tipo `button_reply` ou `list_reply`, com o título da
opção em `text` e o `id` em `reply.id`. Os limites do WhatsApp são conferidos antes do envio
(`400` com o campo longo demais): título de botão até 20 caracteres, linha de lista até 24 (e 72
na descrição), texto até 1024, cabeçalho e rodapé até 60.

## Gerenciando templates

Os templates são da conta do WhatsApp Business, então a instância precisa do `wabaId` (mande em
`PUT /instances/{id}/cloud`) e o token de acesso precisa de `whatsapp_business_management`.

| Rota | O que faz |
|---|---|
| `GET /instances/{id}/templates` | Lista os templates, 100 por página (`?status=APPROVED`, `?name=`, `?after=` com o `next`). |
| `POST /instances/{id}/templates` | Envia um template novo para análise. |
| `PUT /instances/{id}/templates/{templateId}` | Muda os componentes ou a categoria. |
| `DELETE /instances/{id}/templates/{name}` | Apaga em todos os idiomas (`?id=` apaga um idioma só). |

```bash
curl -X POST https://api.example.com/instances/loja/templates \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{
    "name": "atualizacao_pedido",
    "language": "pt_BR",
    "category": "UTILITY",
    "components": [
      {"type": "BODY", "text": "Olá {{1}}, seu pedido {{2}} saiu para entrega.", "example": {"body_text": [["Ana", "#1042"]]}},
      {"type": "BUTTONS", "buttons": [{"type": "QUICK_REPLY", "text": "Acompanhar"}]}
    ]
  }'
```

`components` segue o formato da Meta (variáveis precisam de `example`). Um template novo costuma
começar `PENDING`. A decisão da Meta chega como evento `template.status`, desde que o app assine o
campo `message_template_status_update`, ao lado de `messages`. Listar pede acesso `read`; criar,
editar e apagar pedem a chave da instância ou a de administrador.

O painel faz o mesmo na página da instância, em **Templates**: listar e filtrar, enviar um template
novo para análise, enviar um aprovado (ele pede os valores das variáveis) e apagar.

## Recebendo

As mensagens chegam como `message.received` e as atualizações de entrega como `message.status`,
como no modo Web. No modo Cloud API:

- Toda conversa é individual: `chat`, `chatPn`, `sender` e `senderPn` são o JID do número do
  contato.
- `media` traz um `id` em vez de `directPath` e das chaves. Mande de volta sem mudar para
  `POST /instances/{id}/media/download`. Baixe logo: a Meta não guarda os arquivos para sempre.
- Respostas a botões e listas chegam como `button_reply`, `list_reply` e `flow_reply`, com a
  escolha em `reply`.
- `referral` traz o anúncio ou a publicação de onde a pessoa veio (anúncios de clique para o
  WhatsApp).
- `message.status` também tem `sent` e `failed`. Um status `failed` traz `errors` com o código e
  a mensagem da Meta.
- Mensagens digitadas no celular ou no app WhatsApp Business não chegam (a Cloud API não envia
  essas mensagens).

A Meta pode mandar o mesmo webhook mais de uma vez: a API entrega cada mensagem uma vez só.

## O que não está disponível

A Cloud API não tem aparelho conectado, então estas respondem `409`: QR code e código de
pareamento, grupos e comunidades, canais, etiquetas, chamadas, editar e apagar mensagens,
"digitando…", fotos de perfil, verificar números e cartões de contato. Menções são recusadas
(`400`).

## Erros da Meta

Quando a Meta recusa uma chamada, a resposta traz o código da Meta em `metaCode`:

| Status | `metaCode` | Significado |
|---|---|---|
| `502` | `190` | O token de acesso foi recusado (vencido ou revogado). A instância fica desconectada até receber um token novo. |
| `422` | `131047` | Fora da janela de 24 horas: envie um template. |
| `422` | `131026` | A mensagem não pôde ser entregue (por exemplo, o número não tem WhatsApp). |
| `400` | `132000`–`132999` | Problema no template: nome desconhecido, idioma ou parâmetros errados. |
| `429` | `130429`, `131056` | Mensagens demais: espere `retryAfter` segundos. |

A lista completa está na
[página de códigos de erro](https://developers.facebook.com/docs/whatsapp/cloud-api/support/error-codes)
da Meta.

## Limites

Os limites de envio do modo Web (ritmo, cronograma diário, primeiras mensagens, pausa depois de
falhas) não se aplicam: eles protegem um número conectado do antiabuso do WhatsApp, e um número
oficial não precisa disso. No lugar deles valem os limites de mensagens e a classificação de
qualidade da Meta (`qualityRating` na configuração). Os envios continuam aparecendo nos contadores
do painel.

## Segurança

- O token de acesso e a chave secreta do app ficam no banco da API, cifrados com a `FZ_DATA_KEY`
  quando ela está definida (veja [Cifra dos segredos da Meta](11-configuration.md)), e a API nunca
  mais mostra os dois. Proteja o banco, os backups dele e o `.env`.
- Webhooks sem um `X-Hub-Signature-256` válido são recusados.
- Só a chave de administrador e a chave da própria instância chegam a `/instances/{id}/cloud`.
  Chaves limitadas podem enviar templates (acesso `send`), mas nunca veem a configuração.
