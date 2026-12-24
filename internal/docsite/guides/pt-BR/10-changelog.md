# Histórico de versões

As versões seguem o [Versionamento Semântico](https://semver.org/lang/pt-BR/); enquanto a versão
for 0.x, uma versão menor pode mudar a API. A fonte oficial é o `CHANGELOG.md` na raiz do
repositório.

Cada versão é publicada de três formas:

- uma tag do git `vX.Y.Z`;
- uma release no GitHub, com estas notas: [github.com/firezaprepo/firezap-api/releases](https://github.com/firezaprepo/firezap-api/releases);
- uma imagem Docker `ghcr.io/firezaprepo/firezap-api:X.Y.Z` (existem imagens a partir da 0.4.0).

`GET /` informa a versão que o servidor está rodando.

## 0.18.0 — 24/12/2026

### Novo

- Códigos de erro `message_not_remembered` (editar, apagar ou reagir só pelo `messageId`, para uma
  mensagem que este número não mandou nos últimos dias: mande também o `chat`) e
  `call_not_remembered` (recusar só pelo `callId`, para uma ligação que não tocou nos últimos
  minutos: mande também o `from`). Os dois eram `invalid_request`. Veja
  [Erros](08-errors.md#codigos-de-erro).

### Documentação

- O mesmo recibo pode chegar mais de uma vez, um por aparelho do destinatário: guarde o status mais
  adiantado (veja [Webhooks e eventos](04-webhooks-and-events.md)).

## 0.17.0 — 24/12/2026

### Novo

- Todo corpo de erro traz `code`, o nome estável do erro (`not_connected`, `opted_out`,
  `rate_limited`, `cloud_locked`…), junto da mensagem. Decida pelo código, não pela mensagem. A
  lista está em [Erros](08-errors.md#codigos-de-erro).
- Guia [Versões e compatibilidade](18-versions-and-compatibility.md): o que fica estável a partir
  da v1.0.

### Mudou

- Uma rota inexistente, ou uma rota conhecida com outro método, responde com o corpo JSON de erro
  (`not_found`, `method_not_allowed` com `Allow`) em vez de texto puro.
- Um `400` de corpo inválido diz o que está errado (`unknown field "texto"`, `"to" must be a
  string`, `the body is empty`).

## 0.16.0 — 24/12/2026

### Segurança

- O token de acesso e a chave secreta do app do modo Cloud API ficam cifrados (AES-256-GCM) quando
  a `FZ_DATA_KEY` está definida; ao subir, o servidor cifra o que estava gravado antes. Uma
  instância cujos segredos a chave não decifra sobe fora do ar com um erro dizendo isso, até os
  dois serem enviados de novo. Veja [Cifra dos segredos da Meta](11-configuration.md).
- Voltar para uma versão mais velha exige enviar de novo o token e a chave secreta do modo Cloud
  API.

### Novo

- `FZ_DATA_KEY`, e `FZ_DATA_KEY_OLD` para trocar a chave. O `install.sh` gera a chave na
  instalação e acrescenta uma no `--update`.

## 0.15.0 — 24/12/2026

### Novo

- Guia [Backup, restauração e atualização](17-backup-restore-upgrade.md): o que guardar, um script
  de backup diário, restauração no mesmo servidor ou num novo, atualização e volta de versão.
- `install.sh --update --version X.Y.Z` vai para essa versão, mostra a versão que ficou rodando e
  avisa quando o `.env` fixa a versão (antes, uma versão fixa ficava onde estava e o instalador
  dizia "atualizada").

### Corrigido

- Links para um título dentro do mesmo guia abriam "não encontrado"; agora rolam até o título.
- Quatro checagens do `install.sh` podiam ler um acerto como falha com `pipefail` (SC2337 do
  shellcheck).

## 0.14.1 — 24/12/2026

### Corrigido

- Um receptor de webhook travado ou fora do ar não atrasa mais os eventos dos outros. Cada webhook
  tem a sua fila (4 entregas ao mesmo tempo, 16 para o webhook global); um receptor que estoura o
  tempo ou responde `5xx`/`429`/`408` fica pausado pela próxima espera de nova tentativa (até 5
  minutos) e é testado com um evento por vez. Os eventos dele ainda falham depois de cerca de
  1 h 40 min, como antes.
- As conexões com o banco ficam abertas entre as requisições (`DB_MAX_CONNS`, padrão 40). Sob carga,
  quase toda requisição abria uma conexão nova; um `GET /instances/{id}` autenticado passou de
  cerca de 350 para cerca de 9.800 requisições por segundo no mesmo hardware.
- `GET /instances/{id}` e `GET /instances/{id}/webhook` contam só os eventos em espera daquela
  instância.
- Uma enxurrada de chaves erradas de muitos endereços não inunda mais o log (até 20 linhas por
  minuto, depois um total).

## 0.14.0 — 24/12/2026

### Novo

- Chaves limitadas podem ter validade (`expiresAt`); a chave vencida responde `401`. O painel
  oferece 7, 30, 90 ou 365 dias.
- `POST /instances/{id}/key` aceita `{"revokeKeys": true}` para revogar todas as chaves limitadas
  no mesmo passo, para depois de um vazamento. O painel tem uma caixa para isso.
- `MEDIA_MEMORY_MB` (padrão 512): memória que as requisições com arquivo podem ocupar ao mesmo
  tempo.

### Segurança

- 10 chaves erradas do mesmo endereço em 10 minutos bloqueiam o endereço por 15 minutos (`429`), a
  menos que ele tenha usado uma chave certa nas últimas 24 horas.
- Requisições com arquivo dividem o `MEDIA_MEMORY_MB`: muitos arquivos grandes esperam uns pelos
  outros (até um minuto, depois `503`).
- No máximo 10 fluxos de eventos abertos por chave e 200 no servidor.
- Uma chave limitada a alguns chats conta as etiquetas só nos chats dela e vê só os grupos dela
  numa comunidade.
- URLs de webhook e de mídia: faixas de documentação, de benchmark e reservadas são barradas, e o
  IPv4 de dentro de endereços NAT64 e 6to4 é conferido.
- No máximo 3 confirmações de descadastro/volta por contato por hora.

## 0.13.2 — 23/12/2026

### Segurança

- Dois pedidos criando chave limitada ao mesmo tempo podiam passar do limite de 20 chaves por
  instância. A contagem e a gravação agora acontecem numa só transação, travada por instância.
- O `go.mod` exige o Go 1.27.5, que corrige cinco vulnerabilidades em `net/http` e
  `encoding/json`. As imagens publicadas já saíam com ele; isto cobre quem compila do código-fonte.
  `golang.org/x/net` v0.65.0 e `golang.org/x/crypto` v0.62.0.

### Mudou

- O CI roda `govulncheck` e uma varredura de segredos em todo o histórico do git a cada push e
  toda segunda-feira; nenhuma imagem ou release sai sem que os dois passem. As GitHub Actions
  ficam fixadas pelo commit.

## 0.13.1 — 23/12/2026

### Segurança

- Uma chave limitada a algumas conversas agora lê cada conversa exatamente como as rotas: um JID
  com ponto (`551198765432.1@s.whatsapp.net`) podia passar na conferência como um número
  permitido e ser enviado para outro.
- Uma chave limitada não vê mais a URL do webhook nem as configurações em `GET /instances/{id}`.
- `send.paused` mascara os números em `lastError`.
- Uma entrega de webhook que falha não guarda nem registra mais a URL do webhook.

## 0.13.0 — 23/12/2026

### Novidades

- Organizar conversas: `GET`/`PATCH /instances/{id}/chats/{jid}` lê e muda se a conversa está
  arquivada, fixada ou silenciada (para sempre ou por `muteHours`), e a marca como não lida ou
  lida nos aparelhos do número; `DELETE /instances/{id}/chats/{jid}` a apaga (modo Web).
- Bloqueio: `GET /instances/{id}/blocklist`, e `PUT`/`DELETE /instances/{id}/blocklist/{jid}`
  para bloquear e desbloquear.
- Privacidade: `GET`/`PUT /instances/{id}/privacy` (visto por último, online, foto, recado,
  confirmação de leitura, grupos, ligações de desconhecidos).
- Eventos `chat.update`, `blocklist.update` (um por pessoa) e `privacy.update`.
- Ferramentas MCP `get_chat`, `update_chat`, `list_blocked` e `get_privacy`.
- Painel: Privacidade e Bloqueados, na seção Número. Veja
  [Conversas, bloqueio e privacidade](16-chats-blocking-privacy.md).

## 0.12.0 — 23/12/2026

### Novidades

- Localização: `POST /instances/{id}/messages/location`, nos dois modos (`url` só no modo Web).
- Enquetes: `POST /instances/{id}/messages/poll` (modo Web). Os votos de qualquer enquete que o
  número enviou ou recebeu chegam no evento novo `poll.vote`, com as opções escolhidas pelo nome
  (as enquetes ficam guardadas por 30 dias; as mais antigas trazem o hash das opções).
- Status: `POST /instances/{id}/status` publica um status de texto (cor de fundo e fonte), imagem
  ou vídeo, e `DELETE /instances/{id}/status/{messageId}` apaga um (modo Web).
- Perfil do próprio número: `GET`/`PUT /instances/{id}/profile` lê e muda o nome e o recado (modo
  Web) ou o recado e os dados comerciais (modo Cloud API);
  `PUT`/`DELETE /instances/{id}/profile/photo` troca a foto (modo Web).
- Ferramentas MCP `send_location`, `send_poll` e `get_profile`.
- Painel: Editar perfil e Publicar status, na seção Número. Veja
  [Localização, enquetes, status e perfil](15-location-polls-status-profile.md).

## 0.11.0 — 23/12/2026

### Novidades

- Lista de descadastro por instância: enquanto o contato estiver nela, toda mensagem nova para ele
  responde `409` e nada é enviado (reação, edição, exclusão e grupo não são afetados). Gerenciada
  com `GET`/`POST /instances/{id}/optouts` e `DELETE /instances/{id}/optouts/{chat}`; toda mudança
  envia `optout.update`.
- Palavras de parada: com a configuração `optOut`, quem envia só uma palavra de parada entra na
  lista e uma palavra de volta o tira dela, com confirmações opcionais.
- Registro de envios: `GET /instances/{id}/sends` lista o que a API enviou e o que aconteceu
  (enviada, entregue, lida, reproduzida, falhou, bloqueada), nunca o conteúdo, por `SEND_LOG_DAYS`
  dias (padrão 30; `0` desliga).
- Painel: seção Descadastro e Registro de envios. Veja
  [Descadastro e registro de envios](14-opt-out-and-send-log.md).

## 0.10.1 — 23/12/2026

### Novidades

- Painel: seção Templates nas instâncias Cloud API, para listar os templates da conta (com
  filtro por status), enviar um novo para análise, enviar um aprovado (ele pede os valores das
  variáveis) e apagar.

## 0.10.0 — 23/12/2026

### Novidades

- Modo Cloud API: uma instância pode usar um número da plataforma oficial WhatsApp Business da
  Meta em vez de um aparelho conectado, nas mesmas rotas e eventos. Configure com
  `PUT /instances/{id}/cloud` (a Meta é consultada antes, então um token errado é recusado na
  hora); os webhooks da Meta chegam em `/cloud/{id}/webhook`, conferidos com a chave secreta do
  app. Ver [Modo Cloud API](13-cloud-api.md).
- Templates: enviar (`POST /instances/{id}/messages/template`) e gerenciar (listar, enviar para
  análise, editar, apagar); a análise da Meta chega como evento `template.status`.
- Botões de resposta e listas (`/messages/buttons`, `/messages/list`); a escolha chega como
  `button_reply` ou `list_reply`.
- A janela de 24 horas: mensagem livre para um contato que sabidamente escreveu pela última vez
  há mais de 24 horas é recusada com `422`.
- `message.status` ganha `sent` e `failed`; os erros da Meta trazem `metaCode`.
- Ferramentas do MCP `send_template`, `send_buttons`, `send_list` e `list_templates`.
- Painel: aba Cloud API ao conectar.

### Mudanças

- Em `message.received`, `media` deixa de fora os campos que não tem.

## 0.9.0 — 22/12/2026

### Novidades

- Etiquetas do WhatsApp Business: listar, criar, renomear, trocar a cor e apagar, e etiquetar
  conversas e mensagens; as alterações aparecem no celular e nos outros aparelhos conectados. A
  API guarda uma cópia das etiquetas, atualizada a cada alteração. Veja [Etiquetas](12-labels.md).
- Eventos `label.update`, `label.chat` e `label.message`.
- Ferramentas MCP `list_labels`, `get_chat_labels` e `label_chat`.
- Painel: as etiquetas de cada número na página da instância.

### Corrigido

- Painel: o botão de atualizar gira e confirma; antes, o clique não mostrava nada.

## 0.8.0 — 22/12/2026

### Novidades

- Chaves limitadas: chaves extras de uma instância que só leem (`read`) ou leem e enviam (`send`),
  e podem ficar presas a alguns chats (números de telefone ou JIDs de grupo).
  `GET`/`POST /instances/{id}/keys` e `DELETE /instances/{id}/keys/{keyId}`; até 20 por instância,
  aparecem uma vez só e ficam guardadas como hash. Uma chave presa a alguns chats é recusada nos
  outros, só vê os eventos deles no monitor ao vivo e só esses grupos na lista de grupos. No MCP,
  a chave limitada recebe só as ferramentas que o acesso dela permite. O painel gerencia as chaves
  na página da instância. Veja [Autenticação](03-authentication.md#chaves-limitadas).
- `GET /instances/{id}/webhook`: a URL do webhook, se tem segredo, e as contagens de pendentes e
  de falhas.
- `PUBLIC_URL` passa a ser usado: `GET /` informa esse endereço junto com o da documentação, e o
  painel o mostra como endereço da API e do MCP.

### Mudanças

- `PUT /instances/{id}/settings` muda só os campos enviados; antes, um campo omitido voltava ao
  padrão.
- `POST /instances/{id}/contacts/check` não conta mais para os limites diários nem para a pausa
  depois de falhas, e não é recusado por eles; continua seguindo o ritmo e a fila.

### Corrigido

- O WhatsApp limitando uma ação de grupo (`429`) agora traz `Retry-After: 60` e `retryAfter`.

## 0.7.0 — 22/12/2026

### Novidades

- Página de documentação servida pela própria API em `/docs/`: a referência completa de todas as
  rotas, requisições, respostas e eventos de webhook, com exemplos, mais os guias, em inglês e
  português. O arquivo OpenAPI 3.1 fica em `/docs/openapi.json`.
- Webhook global (chave de admin): `GET`/`PUT /webhook` define uma URL que recebe os eventos de
  todas as instâncias, além do webhook próprio de cada uma, com segredo, fila e novas tentativas
  próprios; `GET /webhook/failures` e `POST /webhook/failures/retry|discard` para os eventos que
  desistiram. Veja [Webhooks e eventos](04-webhooks-and-events.md).
- Monitor de eventos ao vivo com Server-Sent Events: `GET /instances/{id}/events` e `GET /events`
  (admin), o mesmo JSON que um webhook recebe, mesmo sem webhook configurado. Os últimos 50
  eventos de cada instância ficam em memória e são repetidos primeiro (`?history=0` pula). Veja
  [Monitor de eventos](05-event-monitor.md).
- Servidor MCP em `POST /mcp` (Model Context Protocol, Streamable HTTP): agentes de IA usam a API
  como ferramentas (enviar texto e mídia, reagir, editar, apagar, verificar números, marcar como
  lida, "digitando", grupos). Cada ferramenta roda a rota REST correspondente, então valem as
  mesmas validações e os mesmos limites de envio. Veja [MCP](07-mcp.md).
- `GET /metrics` (chave de admin) no formato de texto do Prometheus: instâncias por status,
  atividade de envio, filas de webhook, eventos por nome e saúde do banco. Sem conteúdo de
  mensagem, sem números de telefone. Veja [Configuração](11-configuration.md).
- Painel: página **Eventos** com o monitor ao vivo, formulário do webhook global e as
  configurações de conexão MCP em Administração, links para a documentação.
- `DB_CONNECT_TIMEOUT_SECONDS` (padrão 120): ao iniciar, o servidor espera o banco em vez de sair
  na hora.

### Corrigido
- Pareamento que estoura o tempo responde 504 em vez de 500 "internal error".
- Reenviar ou descartar eventos de webhook que falharam aceita corpo vazio enviado em partes.
- Os eventos de webhook que falharam trazem a `instance` de onde vieram (útil na lista do webhook
  global).

## 0.6.3 — 22/12/2026

### Mudanças

- O painel usa o logo da FireZAP no cabeçalho e como ícone da aba.

## 0.6.2 — 21/12/2026

### Novidades

- Vídeos redondos chegam como `video` com `media.videoNote` e podem ser baixados.
- Localização em tempo real chega como `location` com `location.live` (só o ponto inicial).
- Enquetes (todas as versões) chegam como `poll` com `{name, options, selectable}`; eventos e
  convites de grupo chegam como `event` e `group_invite`, com o nome em `text`.
- O que ainda for desconhecido chega como `other`, com o nome do campo do WhatsApp em `rawType`.

### Mudanças

- Votos de enquete e respostas de evento criptografados, reações criptografadas, cabeçalhos de
  álbum e mudanças de mensagem fixada deixaram de ser entregues como mensagens.

## 0.6.1 — 21/12/2026

### Novidades

- `DEVICE_NAME` (padrão "FireZAP"): o nome que o celular mostra em Aparelhos conectados, em vez de
  "Outro aparelho". Números já conectados mantêm o nome antigo até serem conectados de novo.

## 0.6.0 — 21/12/2026

### Novidades

- Painel novo: lista de instâncias com contadores, busca, filtros, ordenação, ações em lote e
  fotos de perfil (números mascarados por padrão); página da instância; página de Administração.
- `POST /instances/{id}/key` (admin) gera uma chave de API nova para a instância (mostrada uma
  vez).
- `GET /instances` devolve `profileName`, `businessName` e `business`.

## 0.5.2 — 20/12/2026

### Novidades

- Cartões de contato recebidos trazem `contacts: [{name, vcard}]`; mensagens com vários contatos
  chegam como `contacts` em vez de `other`.
- Localizações trazem `{latitude, longitude, name, address, url}`.

## 0.5.1 — 20/12/2026

### Novidades

- Menções em texto e mídia para grupos: `"mentions": "all"` ou uma lista de números.
- Figurinhas (WebP, estáticas ou animadas).
- Editar, apagar e reagir só com o id da mensagem, para mensagens que este número enviou nos
  últimos 3 dias.
- Recusar uma chamada só com o id dela.

## 0.5.0 — 20/12/2026

### Novidades

- "Digitando…" e "gravando áudio…" (`POST /chats/presence`) e marcar como lida
  (`POST /chats/read`).
- Chamadas: webhook `call.update`, `POST /calls/reject` e recusa automática com mensagem opcional
  (`GET`/`PUT /settings`).
- Cartões de contato (`POST /messages/contact`), fotos de perfil de contatos, grupos e canais,
  troca da foto do grupo, prévia de convite de grupo.
- Comunidades (criar, listar e vincular grupos) e Canais (listar, publicar texto e mídia).

### Correções

- O número de seguidores de um canal só aparece para donos e administradores.

## 0.4.0 — 23/11/2026

### Novidades

- Painel web em inglês e português, embutido no binário.
- Instalador de um comando para Linux com HTTPS automático, e imagem Docker publicada para amd64
  e arm64.
- Limites diários de envio pela idade da conexão, um limite separado para primeiras mensagens a
  conversas novas, e pausa depois de falhas de envio seguidas (evento `send.paused`).
- Fila de saída dos webhooks: os eventos sobrevivem a reinícios e a quedas do receptor, são
  tentados de novo por cerca de 1 h 40 min, e os que desistem podem ser listados, reenviados ou
  descartados. Todo evento tem um `id`.
- `POST /contacts/check`; os envios vão para o número que o WhatsApp realmente tem (nono dígito
  brasileiro).

## 0.3.0 — 13/11/2026

### Novidades

- Grupos: criar, consultar, alterar, participantes (adicionar, remover, promover, rebaixar), links
  de convite, entrar e sair; webhook `group.update`.

## 0.2.0 — 13/11/2026

### Novidades

- Mídia: receber com download, enviar por URL ou base64 (imagem, vídeo, áudio, mensagem de voz,
  documento).
- Reações, confirmação `played`, respostas, editar e apagar para todos.
- Fila de envio por instância com limites por minuto e por hora (429 com `Retry-After`).

## 0.1.0 — 10/11/2026

### Novidades

- Instâncias com QR code ou código de pareamento, sessões guardadas no PostgreSQL.
- Mensagens de texto, webhooks `message.received`, `message.status` e `connection.update`
  assinados com HMAC-SHA256, chave de admin e chaves de API por instância (guardadas como hash).
- `chatType` em `message.received`; `senderPn`/`chatPn` com o número de telefone quando o WhatsApp
  usa um LID; política de endereços do webhook contra SSRF.
