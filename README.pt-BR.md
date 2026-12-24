<div align="center">

# FireZAP API

**API de WhatsApp open source com painel próprio — instâncias, grupos, webhooks e mais.**

[English](README.md) · **Português (Brasil)** · [Documentação](https://firezaprepo.github.io/firezap-api/)

![release](https://img.shields.io/github/v/release/firezaprepo/firezap-api)
![licença](https://img.shields.io/badge/licen%C3%A7a-Apache%202.0-blue)
![go](https://img.shields.io/github/go-mod/go-version/firezaprepo/firezap-api)

</div>

> [!NOTE]
> **Antes da v1.0.** Todos os recursos abaixo já foram publicados e estão em uso em produção. Até a
> v1.0, uma versão nova (0.x) ainda pode mudar uma rota ou um campo: leia o
> [changelog](CHANGELOG.md) antes de atualizar e fixe a versão que você testou com
> `--version X.Y.Z` (veja o [roadmap](#roadmap)). O que fica estável a partir da v1.0 está em
> [Versões e compatibilidade](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/pt-BR/18-versions-and-compatibility.md).

---

## Sumário

- [O que é a FireZAP API](#o-que-é-a-firezap-api)
- [Recursos](#recursos)
- [Arquitetura](#arquitetura)
- [Início rápido](#início-rápido)
- [Configuração](#configuração)
- [Visão geral da API](#visão-geral-da-api)
- [Webhooks](#webhooks)
- [Webhook global e eventos ao vivo](#webhook-global-e-eventos-ao-vivo)
- [Mídia](#mídia)
- [Reações](#reações)
- [Responder, editar e apagar](#responder-editar-e-apagar)
- [Grupos](#grupos)
- [Comunidades e canais](#comunidades-e-canais)
- [Conversas, contatos e ligações](#conversas-contatos-e-ligações)
- [Limites de envio](#limites-de-envio)
- [Painel](#painel)
- [Agentes de IA (MCP)](#agentes-de-ia-mcp)
- [Uso responsável](#uso-responsável)
- [Roadmap](#roadmap)
- [Como contribuir](#como-contribuir)
- [Segurança](#segurança)
- [Licença](#licença)

---

## O que é a FireZAP API

A FireZAP API é uma API HTTP que você hospeda no seu próprio servidor para ligar números de
WhatsApp aos seus sistemas: CRMs, chatbots, help desks, e-commerce e automações. Ela roda na sua
VPS, os dados ficam com você, e tudo é gerenciado por um painel web.

É criada e mantida pelo time do [FireZAP](https://firezap.com.br) e liberada gratuitamente para
a comunidade, sob a licença Apache 2.0.

**Dois modos de conexão, uma API só:**

| Modo | Como conecta | Indicado para |
|---|---|---|
| **Web (QR code / código de pareamento)** | Protocolo multi-dispositivo, como o WhatsApp Web, usando o [whatsmeow](https://github.com/tulir/whatsmeow) | Começar rápido, volumes pequenos e médios |
| **Cloud API (oficial)** | Plataforma oficial WhatsApp Business da Meta | Estabilidade garantida, volume alto, conformidade |

O seu código usa os mesmos endpoints nos dois modos — trocar um número de modo não exige
reescrever a integração.

## Recursos

Disponíveis na versão mais recente. Quase tudo funciona nos dois modos de conexão; o que o modo
Cloud API não oferece está no [guia](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/pt-BR/13-cloud-api.md) dele.

**Instâncias**
- Instâncias ilimitadas (uma por número), cada uma isolada — a falha de uma nunca afeta as outras
- Conexão por QR code ou por código de pareamento (número de telefone)
- Sessão gravada no banco: sobrevive a reinícios sem ler o QR code de novo
- Reconexão automática e monitoramento, com alerta quando uma instância cai

**Mensagens**
- Texto, imagem, vídeo, documento, áudio (inclusive mensagem de voz) e figurinhas
- Reações, respostas (mensagem citada), editar e apagar
- Cartão de contato (vCard), localização e enquete (os votos chegam como eventos), "digitando…" e "gravando áudio…", marcar conversa como lida
- Marcar membros do grupo — todos, ou uma lista — em texto e mídia
- Editar e apagar as suas mensagens recentes só pelo id
- Confirmação de entrega e de leitura
- Fila de envio por instância, com limite de envio configurável

**Grupos**
- Criar grupos, alterar nome, descrição e foto
- Adicionar, remover, promover e rebaixar participantes
- Links de convite: criar, revogar e entrar
- Ler os dados do grupo e a lista de participantes, ver um link de convite sem entrar
- Comunidades (criar, listar e vincular grupos) e Canais (listar, publicar texto e mídia)

**Perfil e status**
- Ler e mudar o nome, o recado e a foto do número (e os dados comerciais no modo Cloud API)
- Publicar status de texto, imagem e vídeo (os "stories" de 24 horas) e apagá-los

**Conversas, bloqueio e privacidade**
- Arquivar, fixar, silenciar (para sempre ou por algumas horas), marcar como não lida e apagar conversas, com eventos quando isso é feito no celular
- Bloquear e desbloquear pessoas, e listar quem está bloqueado
- Ler e mudar a privacidade (visto por último, online, foto, recado, confirmação de leitura, grupos, ligações)

**Contatos e ligações**
- Foto de perfil de contatos, grupos e canais
- Evento de ligação recebida, recusar ligação por pedido ou automaticamente, com mensagem opcional

**Etiquetas do WhatsApp Business**
- Listar, criar, renomear, trocar a cor e apagar etiquetas; etiquetar conversas e mensagens; alterações feitas no celular chegam como eventos

**Modo Cloud API (oficial)**
- Usar um número da plataforma oficial da Meta nas mesmas rotas e eventos: texto, mídia, reações, confirmação de leitura, download de mídia
- Enviar e gerenciar templates (listar, enviar para análise, editar, apagar, eventos da análise), botões de resposta e listas
- A janela de 24 horas conferida antes do envio; erros da Meta traduzidos em códigos HTTP

**Consentimento e registros**
- Lista de descadastro: quem envia uma palavra de parada (ou é incluído por requisição) nunca mais recebe mensagem; a API recusa com `409`
- Registro de todas as mensagens enviadas (para quem, quando, de que tipo, entregue/lida/falhou), sem o conteúdo

**Integrações**
- Webhooks para todos os eventos, com assinatura e caixa de saída: nada se perde se o servidor reiniciar ou o receptor cair, e o que desistiu pode ser reenviado
- Webhook global que recebe os eventos de todas as instâncias, e monitor de eventos ao vivo (Server-Sent Events) que funciona mesmo sem webhook
- API REST com especificação OpenAPI 3.1 e página de documentação servida pela própria API em `/docs/`
- Servidor MCP em `/mcp`: agentes de IA (Claude, ChatGPT, Cursor…) usam a API como ferramentas
- Chave de API por instância e uma chave geral de administrador, além de chaves limitadas (só leitura ou envio, opcionalmente só algumas conversas, opcionalmente com validade)

**Segurança**
- Token de acesso e segredo do app da Cloud API cifrados no banco (`FZ_DATA_KEY`)
- Endereços de webhook e de mídia que apontam para redes privadas são recusados (a menos que `WEBHOOK_ALLOW_PRIVATE` esteja ligado)
- Endereços que insistem em chave errada ficam bloqueados por um tempo

**Painel**
- Painel web para gerenciar instâncias, ler QR codes, ver logs e configurar webhooks
- Disponível em **inglês** e **português (Brasil)**

## Arquitetura

```
┌──────────────┐    REST + chave de API   ┌───────────────────────────────┐
│ Seu sistema  │ ───────────────────────▶ │          FireZAP API          │
│ (CRM, bot…)  │ ◀─────────────────────── │  ┌─────────┐   ┌───────────┐  │
└──────────────┘         Webhooks         │  │  Fila   │   │  Painel   │  │
                                          │  └────┬────┘   └───────────┘  │
                                          │       ▼                       │
                                          │  ┌──────────────────────────┐ │
                                          │  │ Provedores               │ │
                                          │  │  • Web (whatsmeow)       │ │
                                          │  │  • Cloud API (Meta)      │ │
                                          │  └──────────────────────────┘ │
                                          └───────────────┬───────────────┘
                                                          ▼
                                                    PostgreSQL
                                     (sessões, instâncias, histórico de envio)
```

- **Linguagem:** Go — pouca memória por instância e um binário único
- **Banco:** PostgreSQL
- **Mídia:** disco local ou qualquer armazenamento compatível com S3
- **Instalação:** imagem Docker e `docker compose`

## Início rápido

### Instalação com um comando

**Sistemas suportados:** Ubuntu 22.04, 24.04 e 26.04 LTS; Debian 12 e 13 — amd64 ou arm64. Uma
VPS limpa com 1 vCPU e 1 GB de RAM basta para começar.

```bash
curl -fsSL https://raw.githubusercontent.com/firezaprepo/firezap-api/main/install.sh -o install.sh
sudo bash install.sh
```

O instalador monta **tudo** e deixa pronto no navegador: Docker (repositório oficial),
PostgreSQL, a API com o painel web (imagem publicada `ghcr.io/firezaprepo/firezap-api` — nada é
compilado no servidor) e HTTPS. No fim mostra o link do painel e a chave de administrador para
entrar.

- **Com domínio** (recomendado): aponte um registro A — ex.: `api.exemplo.com.br` — para o
  servidor antes de instalar; o Caddy obtém sozinho o certificado do Let's Encrypt. O painel fica
  em `https://api.exemplo.com.br/dashboard/` (`--panel-domain` acrescenta um segundo endereço
  para ele).
- **Sem domínio**: tecle Enter na pergunta do endereço (ou `--no-domain`) e o IP do servidor é
  usado com certificado próprio — o navegador avisa uma vez. Rode o instalador de novo com
  `--domain` depois.
- **Em servidor que já tem servidor web** nas portas 80/443 (nginx, Apache, aaPanel, cPanel…), o
  instalador oferece `--behind-proxy`: a API fica em `127.0.0.1:8080` e ele mostra as linhas
  para pôr no seu site.

As mensagens saem em português quando o sistema está em português (ou com `--lang pt-BR`). Sem
perguntas:

```bash
sudo bash install.sh --domain api.exemplo.com.br --email voce@exemplo.com.br --lang pt-BR --yes
```

Para atualizar depois: `sudo bash /opt/firezap-api/install.sh --update --version X.Y.Z` (chaves e
dados são mantidos). `--dry-run` confere tudo e mostra o que seria feito sem mudar nada. Antes de
atualizar, e todo dia, faça backup do banco: veja
[Backup, restauração e atualização](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/pt-BR/17-backup-restore-upgrade.md).

### Manual (Docker Compose)

```bash
git clone https://github.com/firezaprepo/firezap-api.git
cd firezap-api
cp .env.example .env        # defina FZ_ADMIN_KEY e a senha do banco
docker compose up -d
```

A API responde em `http://SEU_SERVIDOR:8080`; coloque-a atrás de HTTPS (`deploy/docker-compose.yml` é a
configuração que o instalador usa).

**Servidor mínimo (VPS):** 1 vCPU, 1 GB de RAM e 10 GB de disco para algumas instâncias. Some
cerca de 50 MB de RAM por instância conectada.

## Configuração

Toda a configuração vem de variáveis de ambiente (`.env`). A lista completa vai ficar no
`.env.example`; as principais:

| Variável | Descrição | Padrão |
|---|---|---|
| `FZ_ADMIN_KEY` | Chave de administrador do painel e das rotas de admin. **Obrigatória.** | — |
| `DATABASE_URL` | Conexão com o PostgreSQL. **Obrigatória.** | — |
| `FZ_DATA_KEY` | Cifra o token de acesso e a chave secreta do app do modo Cloud API no banco (32+ caracteres; o instalador gera uma). A `FZ_DATA_KEY_OLD` guarda a chave anterior durante a troca | vazia (sem cifra) |
| `HTTP_PORT` | Porta da API e do painel | `8080` |
| `PUBLIC_URL` | Endereço público da API como os clientes a alcançam; informado por `GET /` e usado pelo painel nos endereços da API e do MCP | — |
| `PANEL_URL` | Endereço do painel; a raiz `/` dele abre o painel (que também fica sempre em `/dashboard/`) | — |
| `MEDIA_MAX_MB` | Maior arquivo enviado ou baixado, em MB (1 a 100). O arquivo fica na memória durante o envio | `16` |
| `MEDIA_MEMORY_MB` | Memória que as requisições com arquivo podem ocupar ao mesmo tempo, em MB (64 a 65536); passando disso, esperam umas pelas outras | `512` |
| `SEND_MIN_INTERVAL_MS` | Tempo mínimo entre duas mensagens da mesma instância, em milissegundos | `1000` |
| `SEND_MAX_PER_MINUTE` | Máximo de mensagens que uma instância envia em quaisquer 60 segundos (`0` = sem limite) | `30` |
| `SEND_MAX_PER_HOUR` | Máximo de mensagens que uma instância envia em quaisquer 60 minutos (`0` = sem limite) | `600` |
| `SEND_QUEUE_MAX` | Máximo de pedidos de envio esperando a vez em cada instância; os demais recebem `429` | `50` |
| `SEND_DAILY_SCHEDULE` | Máximo de mensagens por dia, pelos dias desde que o número foi vinculado (ex.: `20,40,80,160,320,640,1000`: 20 no primeiro dia, 1000 do 7º em diante). Vazio = sem limite diário. Ver [Limites de envio](#limites-de-envio) | vazio |
| `SEND_NEW_CHAT_SCHEDULE` | O mesmo, contando só a primeira mensagem para conversas privadas com quem o número nunca falou (ex.: `5,10,20,40,60,80,100`). Vazio = sem limite | vazio |
| `SEND_PAUSE_AFTER_FAILURES` | Falhas de envio seguidas (o WhatsApp recusou, ou o número não está no WhatsApp) que pausam os envios da instância. `0` = nunca pausa | `5` |
| `SEND_PAUSE_MINUTES` | Duração dessa pausa, em minutos | `15` |
| `SEND_LOG_DAYS` | Dias que o registro de envios guarda (`0` = sem registro) | `30` |
| `TZ` | Fuso do dia usado pelos limites diários (ex.: `America/Sao_Paulo`) | `UTC` |
| `WEBHOOK_TIMEOUT` | Tempo limite do webhook, em segundos | `10` |
| `WEBHOOK_FAILED_RETENTION_HOURS` | Por quanto tempo os eventos que não foram entregues ficam guardados para reenvio (`0` = descarta) | `72` |
| `DB_CONNECT_TIMEOUT_SECONDS` | Por quanto tempo o servidor insiste em alcançar o banco ao iniciar | `120` |
| `DB_MAX_CONNS` | Conexões com o banco que o servidor mantém abertas (abaixo do `max_connections` do PostgreSQL) | `40` |
| `WEBHOOK_ALLOW_PRIVATE` | Permite webhook para loopback e redes privadas (mesma máquina ou rede Docker). Deixe `false` se outras pessoas puderem configurar webhooks; os metadados da nuvem continuam bloqueados | `false` |
| `DEFAULT_LANGUAGE` | Idioma do painel: `en` ou `pt-BR` | `en` |
| `DEVICE_NAME` | Nome que o celular mostra em "Aparelhos conectados" (até 50 caracteres). Vai no momento do pareamento: números já pareados mantêm o nome antigo até serem pareados de novo | `FireZAP` |
| `LOG_LEVEL` | `debug`, `info`, `warn` ou `error` | `info` |

> [!IMPORTANT]
> Nunca suba o arquivo `.env` para o repositório. Use um valor longo e aleatório em
> `FZ_ADMIN_KEY` e sirva o painel com HTTPS (um proxy reverso como Caddy ou Nginx).

## Visão geral da API

Todas as chamadas usam `Authorization: Bearer <chave>` — a chave de administrador nas rotas de
admin, ou a chave da instância nas rotas da instância. **Chaves limitadas** de uma instância só
leem, ou leem e enviam, e podem ficar presas a alguns chats: dê uma para cada integração ou agente
de IA (`POST /instances/{id}/keys`, ou pelo painel). A referência completa — cada rota,
requisição, resposta e evento, com exemplos, em português e inglês — é servida pela própria API
em **`/docs/`**, e o arquivo OpenAPI 3.1 em `/docs/openapi.json`. A mesma página, da versão mais
recente, está na internet em **[firezaprepo.github.io/firezap-api](https://firezaprepo.github.io/firezap-api/)**.

| Método | Rota | Descrição |
|---|---|---|
| `POST` | `/instances` | Criar uma instância |
| `GET` | `/instances` | Listar instâncias |
| `POST` | `/instances/{id}/connect` | Iniciar a conexão (gera o QR code quando não está vinculada) |
| `GET` | `/instances/{id}/qr` | Obter o QR code para conectar |
| `POST` | `/instances/{id}/pair` | Conectar com código de pareamento (número de telefone) |
| `POST` | `/instances/{id}/logout` | Desconectar o número |
| `DELETE` | `/instances/{id}` | Apagar a instância |
| `POST` | `/instances/{id}/key` | Gerar uma nova chave de API para a instância (chave de admin; a antiga para de funcionar na hora; aparece uma única vez; `{"revokeKeys": true}` revoga também as chaves limitadas) |
| `GET` `POST` | `/instances/{id}/keys` | Listar ou criar chaves limitadas (`read` ou `send`, se quiser só alguns chats e com validade) |
| `DELETE` | `/instances/{id}/keys/{keyId}` | Revogar uma chave limitada |
| `POST` | `/instances/{id}/messages/text` | Enviar mensagem de texto |
| `POST` | `/instances/{id}/contacts/check` | Conferir quais números estão no WhatsApp (até 20) |
| `GET` | `/instances/{id}/contacts/{jid}/photo` | Foto de perfil de contato, grupo ou canal (`?preview=1` para a miniatura) |
| `POST` | `/instances/{id}/messages/contact` | Enviar um ou mais cartões de contato |
| `POST` | `/instances/{id}/messages/location` | Enviar uma localização |
| `POST` | `/instances/{id}/messages/poll` | Enviar uma enquete (os votos chegam como `poll.vote`) |
| `POST` | `/instances/{id}/status` | Publicar um status (story de 24 horas) |
| `DELETE` | `/instances/{id}/status/{messageId}` | Apagar um status |
| `GET` `PUT` | `/instances/{id}/profile` | Ler ou mudar o perfil do número |
| `PUT` `DELETE` | `/instances/{id}/profile/photo` | Trocar ou remover a foto do perfil |
| `POST` | `/instances/{id}/chats/presence` | Mostrar "digitando…" ou "gravando áudio…" numa conversa |
| `POST` | `/instances/{id}/chats/read` | Marcar uma conversa (ou algumas mensagens) como lida |
| `GET` `PATCH` `DELETE` | `/instances/{id}/chats/{jid}` | Ler, mudar (arquivar, fixar, silenciar, não lida) ou apagar uma conversa |
| `GET` | `/instances/{id}/blocklist` | Pessoas que este número bloqueou |
| `PUT` `DELETE` | `/instances/{id}/blocklist/{jid}` | Bloquear ou desbloquear uma pessoa |
| `GET` `PUT` | `/instances/{id}/privacy` | Ler ou mudar a privacidade |
| `POST` | `/instances/{id}/calls/reject` | Recusar uma ligação recebida |
| `GET` `PUT` | `/instances/{id}/settings` | Opções da instância (recusa automática de ligações, palavras de parada) |
| `GET` `POST` | `/instances/{id}/optouts` | Lista de descadastro: ler ou incluir um contato |
| `DELETE` | `/instances/{id}/optouts/{chat}` | Tirar um contato da lista de descadastro |
| `GET` | `/instances/{id}/sends` | Registro de envios: o que foi enviado e o que aconteceu com cada mensagem |
| `GET` `POST` | `/instances/{id}/labels` | Listar ou criar etiquetas do WhatsApp Business |
| `PUT` `DELETE` | `/instances/{id}/labels/{labelId}` | Renomear/trocar a cor ou apagar uma etiqueta |
| `GET` `POST` | `/instances/{id}/labels/{labelId}/chats` | Conversas com uma etiqueta; etiquetar ou tirar de uma conversa |
| `POST` | `/instances/{id}/labels/{labelId}/messages` | Etiquetar ou tirar a etiqueta de uma mensagem |
| `GET` | `/instances/{id}/chats/{jid}/labels` | Etiquetas de uma conversa |
| `POST` | `/instances/{id}/labels/sync` | Ler de novo todas as etiquetas do WhatsApp |
| `POST` | `/instances/{id}/messages/media` | Enviar imagem, vídeo, documento, áudio ou figurinha |
| `POST` | `/instances/{id}/media/download` | Baixar um arquivo recebido |
| `POST` | `/instances/{id}/messages/reaction` | Reagir a uma mensagem |
| `GET` `PUT` `DELETE` | `/instances/{id}/cloud` | Modo Cloud API: ler, gravar ou remover a configuração do número |
| `POST` | `/instances/{id}/messages/template` | Enviar um template aprovado (Cloud API) |
| `POST` | `/instances/{id}/messages/buttons` | Enviar botões de resposta (Cloud API) |
| `POST` | `/instances/{id}/messages/list` | Enviar uma lista (Cloud API) |
| `GET` `POST` | `/instances/{id}/templates` | Listar ou enviar templates para análise (Cloud API) |
| `PUT` `DELETE` | `/instances/{id}/templates/{template}` | Editar ou apagar um template (Cloud API) |
| `GET` `POST` | `/cloud/{id}/webhook` | Onde chegam os webhooks da Meta (sem chave; assinados com a chave secreta do app) |
| `POST` | `/instances/{id}/messages/edit` | Editar o texto de uma mensagem enviada |
| `POST` | `/instances/{id}/messages/delete` | Apagar uma mensagem para todos |
| `GET` | `/instances/{id}/groups` | Listar grupos |
| `POST` | `/instances/{id}/groups` | Criar um grupo |
| `GET` | `/instances/{id}/groups/{jid}` | Dados do grupo com os membros |
| `PATCH` | `/instances/{id}/groups/{jid}` | Mudar nome, descrição, `announce` ou `locked` |
| `POST` | `/instances/{id}/groups/{jid}/participants` | Adicionar, remover, promover ou rebaixar participantes |
| `GET` | `/instances/{id}/groups/{jid}/invite` | Obter o link de convite |
| `POST` | `/instances/{id}/groups/{jid}/invite/reset` | Revogar o link de convite e gerar outro |
| `POST` | `/instances/{id}/groups/join` | Entrar num grupo pelo link de convite |
| `POST` | `/instances/{id}/groups/{jid}/leave` | Sair de um grupo |
| `PUT` `DELETE` | `/instances/{id}/groups/{jid}/photo` | Trocar ou remover a foto do grupo |
| `POST` | `/instances/{id}/groups/invite-info` | Ver o grupo de um link de convite sem entrar |
| `POST` | `/instances/{id}/communities` | Criar uma comunidade |
| `GET` | `/instances/{id}/communities/{jid}/groups` | Grupos vinculados a uma comunidade |
| `POST` | `/instances/{id}/communities/{jid}/groups` | Vincular grupos a uma comunidade ou desvincular |
| `GET` | `/instances/{id}/newsletters` | Canais que este número segue ou administra |
| `GET` `PUT` | `/instances/{id}/webhook` | Ver ou configurar o webhook |
| `GET` | `/instances/{id}/webhook/failures` | Eventos que não foram entregues |
| `POST` | `/instances/{id}/webhook/failures/retry` | Reenviar eventos que falharam (todos, ou `{"ids": [...]}`) |
| `POST` | `/instances/{id}/webhook/failures/discard` | Apagar eventos que falharam (todos, ou `{"ids": [...]}`) |

Exemplo — enviar uma mensagem de texto:

```bash
curl -X POST https://api.exemplo.com/instances/meu-numero/messages/text \
  -H "Authorization: Bearer CHAVE_DA_INSTANCIA" \
  -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "text": "Olá pela FireZAP API!"}'
```

### Números de telefone

`to` aceita o número com DDI em qualquer formato (`+55 (11) 98765-4321`, `5511987654321`) ou um
JID. Antes de enviar, a API pergunta ao WhatsApp qual forma do número existe e envia para ela —
em celular brasileiro ela tenta **com e sem o nono dígito**, porque muitas contas ainda usam a
forma de oito dígitos. A resposta de um envio traz `id` e `to`, o número para onde a mensagem foi
de fato. Número que não está no WhatsApp responde `422`. As respostas ficam guardadas por um dia.

## Webhooks

Cada instância pode enviar os eventos para um endereço da sua escolha:

| Evento | Quando |
|---|---|
| `message.received` | Chega uma mensagem nova |
| `message.status` | Uma mensagem enviada foi entregue (`delivered`), lida (`read`) ou ouvida/assistida (`played`, em mensagem de voz e vídeo) |
| `connection.update` | A instância conectou, desconectou ou precisa de um QR code novo |
| `group.update` | Mudou o nome, a descrição, as configurações ou os membros de um grupo, ou este número entrou num grupo |
| `call.update` | Uma ligação tocou (`offer`), foi atendida (`accept`), recusada (`reject`) ou encerrada (`terminate`) — veja [Ligações](#ligações) |
| `send.paused` | Os envios foram pausados depois de falhas seguidas (`failures`, `until`, `lastError`) — ver [Limites de envio](#limites-de-envio) |

`message.received` traz `sender`/`chat` como o WhatsApp manda — muitas vezes um LID (`…@lid`), que não é número de telefone — e também `senderPn` e, em conversa privada, `chatPn` com o JID do telefone quando ele é conhecido. `chatType` diz o tipo de conversa: `private`, `group`, `status` (Status do WhatsApp), `broadcast` ou `newsletter` (Canal) — filtre os que você não trata. Mensagens apagadas e editadas chegam com `type` `revoke` ou `edit` e o id da mensagem afetada em `target`; reações chegam com `type` `reaction`, o emoji em `text` (vazio quando a reação foi retirada) e a mensagem reagida em `target`. Uma mensagem que responde a outra traz `replyTo` com o `id` e o `participant` da mensagem respondida. Cartões de contato chegam com `type` `contact` (um) ou `contacts` (vários) e uma lista `contacts` de `{name, vcard}` — os telefones estão nas linhas `TEL` do vCard; localização chega com `type` `location` e `location` (`latitude`, `longitude`, `name`, `address`, `url`; `live: true` para localização em tempo real, da qual só o ponto de partida é enviado). Vídeo-recado (vídeo redondo) chega como `video` com `media.videoNote: true`. Enquete chega com `type` `poll` e `poll` (`name`, `options`, `selectable`) — cada voto chega como o evento `poll.vote`; evento chega como `event` e convite de grupo como `group_invite`, os dois com o nome em `text`. Qualquer outro tipo chega como `other` com o nome do campo do WhatsApp em `rawType`, para nada sumir sem aviso.

`message.status` traz os `ids` das mensagens, o `chat` e o `status`. Em grupo cada participante manda a sua própria confirmação, identificada por `participant` e `participantPn`; em conversa privada, `chatPn` traz o telefone quando ele é conhecido.

O endereço do webhook precisa ser `http` ou `https` e não pode apontar para loopback, redes privadas ou link-local (ver `WEBHOOK_ALLOW_PRIVATE`). O segredo que você envia nunca é devolvido; se você deixar em branco, um é gerado e mostrado uma única vez.

Toda chamada leva o cabeçalho `X-FireZAP-Signature` (HMAC-SHA256 do corpo com o segredo do seu
webhook), para você confirmar que ela veio do seu servidor.

**Entrega.** Todo evento é gravado numa caixa de saída no banco antes de sair, e apagado assim que
o seu servidor responde `2xx`. Se não responder, o evento é tentado de novo depois de 5 s, 30 s,
2 min, 10 min, 30 min e 1 h (cerca de 1 h 40 min no total); reiniciar a API no meio não perde
nada. O que ainda falhar fica guardado por `WEBHOOK_FAILED_RETENTION_HOURS` (72 por padrão):
liste com `GET /instances/{id}/webhook/failures` e reenvie (`…/retry`) ou descarte (`…/discard`) —
ou faça isso pelo painel. O reenvio vai para a URL configurada *agora*, então basta corrigir uma
URL errada. A caixa de saída guarda o evento só até ele ser entregue; não é histórico de mensagens.
Cada webhook tem a sua própria pista de entrega: um receptor fora do ar é pausado e sondado, e nunca
atrasa os eventos das outras instâncias.

A entrega é **pelo menos uma vez**: um evento cuja resposta se perdeu pode chegar duas vezes. Todo
evento tem um `id` único — ignore um `id` que você já processou. `GET /instances/{id}` mostra
`webhook.pending` e `webhook.failed`.

## Webhook global e eventos ao vivo

**Webhook global.** Com a chave de admin, `PUT /webhook` define uma URL que recebe os eventos de
**todas** as instâncias, além do webhook próprio de cada uma — do jeito que uma plataforma com
muitos números precisa. Mesmo envelope (o campo `instance` diz de qual instância veio), mesma
caixa de saída e tentativas, segredo próprio (gerado e mostrado uma vez se você deixar vazio).
`GET /webhook` mostra a configuração com as contagens `pending` e `failed`;
`GET /webhook/failures`, `POST /webhook/failures/retry` e `POST /webhook/failures/discard`
funcionam como os da instância. `url` vazia desliga.

**Eventos ao vivo.** `GET /instances/{id}/events` (chave da instância ou de admin) e
`GET /events` (chave de admin, todas as instâncias) transmitem os eventos na hora em que
acontecem, com Server-Sent Events — o mesmo JSON que o webhook recebe, mesmo sem webhook
configurado. Os últimos 50 eventos de cada instância vêm primeiro (`?history=0` pula); eles ficam
só na memória. O painel tem a página **Eventos** feita com isso.

```bash
curl -N -H "Authorization: Bearer $CHAVE" https://api.exemplo.com.br/instances/loja-1/events
```

A chave vai no cabeçalho `Authorization`, nunca na URL (URLs acabam em logs); no navegador, leia
o fluxo com `fetch()` em vez de `EventSource`.

**Métricas.** `GET /metrics` (chave de admin) responde no formato de texto do Prometheus:
instâncias por status, cada instância conectada ou não, mensagens enviadas na última hora e no
dia, fila de envio, envio pausado, eventos de webhook pendentes e com falha, eventos emitidos por
nome e se o banco responde. Sem conteúdo de mensagem e sem número de telefone — as instâncias
aparecem pelo id.

## Mídia

O `message.received` de imagem, vídeo, áudio, documento e figurinha traz um objeto `media`
(mimetype, tamanho, fileName, segundos, `ptt` para mensagem de voz e as chaves para baixar o
arquivo). A API não guarda cópia de mensagens nem de arquivos: para obter o arquivo, devolva esse
objeto sem alterar:

```bash
curl -X POST https://api.exemplo.com.br/instances/meu-numero/media/download   -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json"   -d '<o objeto "media" do webhook>' -o arquivo
```

A resposta é o arquivo já decifrado, com o `Content-Type` dele. O WhatsApp guarda a mídia por
tempo limitado: arquivo antigo responde `410 Gone`, então baixe o que precisar quando chegar.

Para enviar, use `POST /instances/{id}/messages/media` com `to`, `type` (`image`, `video`,
`audio`, `document` ou `sticker`) e o arquivo em `url` **ou** `base64` (aceita `data:` URL), além de
`caption`, `fileName`, `mimetype` e `ptt`, opcionais:

```bash
curl -X POST https://api.exemplo.com.br/instances/meu-numero/messages/media   -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json"   -d '{"to": "5511999999999", "type": "document", "url": "https://exemplo.com.br/boleto.pdf", "caption": "Seu boleto"}'
```

Imagem precisa ser JPEG ou PNG e vídeo MP4; mensagem de voz (`"ptt": true`) precisa ser
OGG/Opus — outros formatos são recusados em vez de chegarem quebrados no celular; mande-os como
documento. URLs de mídia seguem as mesmas regras de endereço do webhook. O tamanho é limitado por
`MEDIA_MAX_MB`. Figurinha precisa ser WebP (estática ou animada, até 1 MB; o WhatsApp recomenda
512×512 e até 100 KB, ou 500 KB animada), não tem legenda e não pode ser publicada em canal.

## Reações

Reaja com `POST /instances/{id}/messages/reaction`, usando os valores do evento
`message.received`: `chat`, o `id` da mensagem em `messageId` e `fromMe` quando a mensagem foi
enviada pelo seu número. Em grupo, reagir à mensagem de outra pessoa também exige o `sender`
dela em `participant`. `emoji` vazio retira a sua reação.

```bash
curl -X POST https://api.exemplo.com.br/instances/meu-numero/messages/reaction \
  -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json" \
  -d '{"chat": "5511999999999@s.whatsapp.net", "messageId": "3EB0F1E313827D8CDEB5AE", "emoji": "👍"}'
```

## Responder, editar e apagar

**Responder** — acrescente `replyTo` a uma mensagem de texto ou mídia: o `messageId` que está
sendo respondido, `fromMe` quando ele foi enviado pelo seu número, `participant` para a mensagem
de outra pessoa em grupo, e `text` para aparecer dentro do balão da citação. A API não guarda
mensagens, então não consegue preencher o texto citado sozinha — sem `text` o celular mostra a
resposta com a citação vazia.

```bash
curl -X POST https://api.exemplo.com.br/instances/meu-numero/messages/text \
  -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "text": "Temos sim!", "replyTo": {"messageId": "3EB0F1E313827D8CDEB5AE", "text": "Tem na cor azul?"}}'
```

**Editar** — `POST /instances/{id}/messages/edit` com `chat`, `messageId` e o novo `text`. Só
mensagens de texto enviadas pelo seu número; o WhatsApp aceita edição por cerca de 15 minutos
depois do envio e ignora as posteriores.

**Apagar para todos** — `POST /instances/{id}/messages/delete` com `chat`, `messageId` e
`fromMe: true` para as suas mensagens. Em grupo em que o seu número é administrador, também dá
para apagar a mensagem de outra pessoa informando `participant`. O WhatsApp limita a idade da
mensagem que pode ser apagada.

**Só pelo id** — para mensagens que o seu número enviou nos últimos 3 dias (pela API ou digitadas
no celular), o `chat` pode ficar de fora de editar, apagar e reagir: a API lembra para qual
conversa foi cada mensagem — só o id e a conversa, nunca o conteúdo — e esquece depois de 3 dias.

Respostas, edições e exclusões passam pela mesma fila e pelos mesmos limites das outras mensagens.

## Grupos

`{jid}` é o id do grupo (`120363…@g.us`, ou só os dígitos). Alterações exigem que este número
seja administrador do grupo, como no celular.

- **Criar** — `POST /instances/{id}/groups` com `name` (até 100 caracteres) e, opcionalmente,
  `participants` (telefones ou ids). Sem participantes o grupo começa só com o seu número:
  compartilhe o link de convite.
- **Membros** — `POST /instances/{id}/groups/{jid}/participants` com `action` (`add`, `remove`,
  `promote` ou `demote`) e até 50 `participants`. O WhatsApp responde pessoa por pessoa:
  confira `error` em cada item — `403` costuma ser a privacidade da pessoa, que não permite
  ser adicionada; mande o link de convite.
- **Configurações** — `PATCH /instances/{id}/groups/{jid}` com `name`, `description`,
  `announce` (só administradores enviam mensagens) e/ou `locked` (só administradores editam
  os dados do grupo).
- **Links de convite** — `GET …/invite` devolve o link; `POST …/invite/reset` revoga e
  devolve um novo. `POST /instances/{id}/groups/join` com `link` entra num grupo, e
  `POST /instances/{id}/groups/invite-info` com `link` mostra o grupo (nome, descrição, tamanho)
  sem entrar.
- **Foto** — `PUT /instances/{id}/groups/{jid}/photo` com a imagem em `url` ou `base64` (JPEG
  ou PNG, no mínimo 192×192). A API recorta um quadrado a partir do centro e reduz para 640×640,
  como o WhatsApp mostra. `DELETE` remove a foto.

### Menções

Acrescente `mentions` a uma mensagem de texto ou mídia enviada a um grupo: `"all"` notifica todos
os membros (menos o seu número), ou uma lista de telefones ou LIDs notifica só esses. O texto não
precisa ter `@número` — todos da lista são notificados, e o celular destaca os que estiverem
escritos no texto. O número é encontrado com ou sem o nono dígito; quem não está no grupo é
recusado.

```bash
curl -X POST https://api.exemplo.com.br/instances/meu-numero/messages/text \
  -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json" \
  -d '{"to": "120363000000000000@g.us", "text": "Reunião em 10 minutos!", "mentions": "all"}'
```

`group.update` informa só os campos que mudaram: `name`, `description`, `announce`, `locked`,
`join`, `leave`, `promote`, `demote`, `inviteReset` (o link em si nunca é enviado) e
`joined: true` quando este número entra ou é adicionado a um grupo.

> [!WARNING]
> Adicionar pessoas que não pediram para estar num grupo é o tipo de spam mais denunciado no
> WhatsApp. **Cada pessoa adicionada conta como uma mensagem** nos limites de envio (criar um
> grupo com 20 pessoas conta 21), e um pedido maior que `SEND_MAX_PER_MINUTE` é recusado.
> Prefira links de convite.

## Comunidades e canais

**Comunidades** reúnem grupos relacionados sob um nome, com um grupo de avisos em que só
administradores publicam para todos os membros.

- **Criar** — `POST /instances/{id}/communities` com `name` e, opcionalmente, `description`.
  O WhatsApp cria o grupo de avisos junto.
- **Grupos da comunidade** — `GET /instances/{id}/communities/{jid}/groups` lista;
  `isAnnouncementGroup` marca o grupo de avisos (publique nele como em qualquer grupo).
- **Vincular e desvincular** — `POST /instances/{id}/communities/{jid}/groups` com `action`
  (`link` ou `unlink`) e até 20 `groups`. A resposta é grupo a grupo (`ok`, `error`).
- **Grupo novo dentro da comunidade** — `POST /instances/{id}/groups` com `community`.

Os grupos devolvidos pela API trazem `isCommunity`, `community` (a comunidade-mãe) e
`isAnnouncementGroup`.

**Canais** — `GET /instances/{id}/newsletters` lista os canais que este número segue ou
administra, com `role` (`owner`, `admin`, `subscriber`), `invite`, `picture` e — só para donos e administradores, como o WhatsApp informa — `subscribers`. Para
publicar, envie texto ou mídia com o id do canal (`…@newsletter`) em `to` — só donos e
administradores conseguem. Canais aceitam texto e mídia; resposta e cartão de contato são para
conversas e grupos.

## Conversas, contatos e ligações

**Digitando** — `POST /instances/{id}/chats/presence` com `to` e `state`: `composing`
("digitando…"), `recording` ("gravando áudio…") ou `paused` (parar). Com `durationMs` (até 30000)
o estado some sozinho — mande logo antes da mensagem, como uma pessoa faria. O número só fica
"online" enquanto o estado aparece, para o celular continuar recebendo notificações. Presença não é
mensagem e não conta nos limites de envio.

**Marcar como lida** — `POST /instances/{id}/chats/read` com `chat` manda o "visto" (azul) de toda
mensagem recebida naquela conversa desde a última leitura. A API não guarda mensagens: ela lembra,
em memória, só os ids das mensagens recebidas desde que o servidor subiu (até 100 por conversa), e
esquece a conversa quando ela é respondida ou lida no celular. Para marcar mensagens específicas,
mande `messageIds` (e, em grupo, o `participant` delas). A resposta diz quantas foram marcadas
(`marked`).

**Cartão de contato** — `POST /instances/{id}/messages/contact` com `to` e `contacts`, uma lista de
1 a 10 `{name, phone, organization?, email?}`. O cartão leva o id de WhatsApp do número, então o
celular mostra "Conversar" e "Adicionar contato". `replyTo` funciona como na mensagem de texto.

```bash
curl -X POST https://api.example.com/instances/meu-numero/messages/contact \
  -H "Authorization: Bearer CHAVE_DA_INSTANCIA" -H "Content-Type: application/json" \
  -d '{"to": "5511999999999", "contacts": [{"name": "Suporte", "phone": "5511988887777"}]}'
```

**Foto de perfil** — `GET /instances/{id}/contacts/{jid}/photo` para telefone, usuário, grupo ou
canal responde `{url, id, type}`; acrescente `?preview=1` para a miniatura. `404` quer dizer que não
há foto; `403`, que a privacidade da pessoa a esconde do seu número. O link expira em alguns dias:
baixe o arquivo em vez de guardar o link. As respostas ficam em cache por uma hora.

### Ligações

A API não atende ligações, mas avisa delas. `call.update` traz `callId`, `status`, `from`, `caller`
e `callerPn` (o telefone, quando o WhatsApp informa), `video` na oferta e `group` em ligação de
grupo.

- **Recusar uma ligação** — `POST /instances/{id}/calls/reject` com o `callId` e o `from` do evento.
  O `from` pode ficar de fora para uma ligação que tocou nos últimos 10 minutos: a API lembra quem ligou.
- **Recusar todas** — `PUT /instances/{id}/settings` com `{"rejectCalls": true,
  "rejectCallMessage": "Não atendemos ligações por aqui — mande uma mensagem."}`. Cada ligação
  privada é recusada assim que toca e a mensagem, se houver, vai para quem ligou pela fila e pelos
  limites normais. O evento passa a ter `autoRejected: true`. Ligação de grupo nunca é recusada
  automaticamente.

## Limites de envio

Toda mensagem que uma instância envia — texto, mídia, reação ou alteração de grupo — passa por uma fila da própria
instância: uma por vez, na ordem de chegada, respeitando `SEND_MIN_INTERVAL_MS`,
`SEND_MAX_PER_MINUTE` e `SEND_MAX_PER_HOUR`. Cada instância tem os seus contadores, então um
número movimentado nunca atrasa os outros.

Outros três limites valem de um dia para o outro. Eles existem porque um número recém-vinculado
que envia como um antigo, ou que escreve para muitos desconhecidos, é o primeiro que o WhatsApp
restringe:

- **Cota diária pela idade do vínculo** (`SEND_DAILY_SCHEDULE`, desligado por padrão). O primeiro
  valor é o limite no dia em que o número foi vinculado, o segundo no dia seguinte, e assim por
  diante; o último vale dali em diante. Vincular o número de novo recomeça do primeiro valor.
- **Conversas novas por dia** (`SEND_NEW_CHAT_SCHEDULE`, desligado por padrão). Conta só texto e
  mídia que abrem uma conversa privada com quem o número nunca falou — quem escreveu para ele,
  recebeu mensagem dele ou estava no histórico que o celular mandou ao vincular não é novo. Grupos
  nunca contam. A API guarda a lista das conversas (o identificador do WhatsApp) com quem cada
  número falou, nunca as mensagens.
- **Pausa depois de falhas** (`SEND_PAUSE_AFTER_FAILURES`, ligado: 5 seguidas). Contam número fora
  do WhatsApp e mensagem que o WhatsApp recusou; um envio que dá certo zera a contagem. Durante a
  pausa, envios e consultas de número respondem `429`, e o evento de webhook `send.paused` avisa o
  seu sistema. Uma sequência de números fora do WhatsApp quase sempre é lista ruim.

O dia recomeça à meia-noite no fuso do servidor (`TZ`, UTC se não for definido). Acima de um
limite diário a API responde `429` com `Retry-After` apontando para a meia-noite.
`GET /instances/{id}` mostra o dia em `sending.today`: `sent`, `newChats`, os limites que valem
(`sentLimit`, `newChatLimit`), `linkedDays`, `failuresInARow` e `pausedUntil`. Valores sugeridos
para um número novo: `SEND_DAILY_SCHEDULE=20,40,80,160,320,640,1000` e
`SEND_NEW_CHAT_SCHEDULE=5,10,20,40,60,80,100`.

O pedido espera a vez enquanto isso cabe no tempo limite dele. Quando a fila está cheia
(`SEND_QUEUE_MAX`) ou os limites segurariam a mensagem por tempo demais, a API responde
`429 Too Many Requests` com o cabeçalho `Retry-After` e `retryAfter` (segundos) no corpo —
**nada foi enviado**, então é seguro tentar de novo depois. `GET /instances/{id}` mostra a
atividade atual em `sending`: `queued`, `lastMinute` e `lastHour`.

Os padrões servem para atendimento. São uma proteção, não uma garantia: o WhatsApp decide
sozinho o que considera abuso, e nenhum limite torna seguro o envio em massa não solicitado.

## Painel

O painel vem dentro do próprio binário da API (sem serviço separado) e abre em
`https://SUA_API/dashboard/` — ou na raiz do endereço do painel (`PANEL_URL`, gravado pelo
instalador). Entre com a chave de administrador. Ele permite:

- **Instâncias** — uma lista com o total de conectadas, os envios do dia e a fila do webhook no
  topo; busca por nome, ID, nome do perfil ou número; filtro por estado ou por problema no
  webhook; ordenação por nome ou estado; seleção de várias para desvincular ou apagar de uma
  vez. Cada linha mostra a foto do perfil, o tipo de conta (WhatsApp ou WhatsApp Business) e o
  número — mascarado por padrão (`5511****21`), com um botão para mostrar.
- **Uma instância** — conectar por QR code ou código de pareamento, enviar teste, desvincular;
  o número, o nome do perfil e a conta; gerar uma nova chave de API; URL, segredo e eventos com
  falha do webhook (reenviar ou descartar); recusa automática de ligações; o perfil do número (nome, recado, foto), status, privacidade e bloqueados; palavras de parada e a lista de descadastro; o registro de envios; os envios, inclusive
  a contagem do dia contra os limites diários e a pausa depois de falhas.
- **Administração** — o endereço do servidor e a chave de administrador (mascarada, com copiar),
  a versão da API e o que mudou. Sem cobrança: a API é gratuita.

Tudo se atualiza a cada 5 segundos. A chave de administrador fica só naquela aba do navegador
(`sessionStorage`) e é esquecida quando a aba fecha. As páginas não carregam nada de outros
sites, a não ser as fotos de perfil, direto do servidor de imagens do WhatsApp e só enquanto os
números estão à mostra, e rodam com uma Content-Security-Policy rígida.

A interface está disponível em **inglês** e **português (Brasil)** — escolha no próprio painel
ou defina `DEFAULT_LANGUAGE`.

## Agentes de IA (MCP)

`POST /mcp` é um servidor [Model Context Protocol](https://modelcontextprotocol.io) (Streamable
HTTP). Adicione-o a um cliente MCP com uma chave de API:

```json
{
  "mcpServers": {
    "firezap": {
      "type": "http",
      "url": "https://api.exemplo.com.br/mcp",
      "headers": { "Authorization": "Bearer <chave da instância>" }
    }
  }
}
```

Ferramentas: `send_text`, `send_media`, `send_reaction`, `edit_message`, `delete_message`,
`check_numbers`, `mark_read`, `send_presence`, `list_groups`, `get_group`, `list_labels`,
`get_chat_labels`, `label_chat`, `send_template`, `send_buttons`, `send_list`, `list_templates`, `send_location`, `send_poll`, `get_profile`,
`get_chat`, `update_chat`, `list_blocked`, `get_privacy`,
`get_instance` e, com a
chave de admin, `list_instances` (aí as outras ferramentas pedem o argumento `instance`). Cada
ferramenta roda a mesma rota REST, então valem as mesmas validações e limites de envio. Prefira
a chave de uma instância, ou melhor ainda uma chave limitada: assim o agente só alcança aquele
número e, com a chave limitada, só as ferramentas (e os chats) que ela permite.

## Uso responsável

> [!CAUTION]
> **A FireZAP API não tem vínculo, aprovação ou ligação com o WhatsApp ou com a Meta.**
> "WhatsApp" é marca registrada dos seus donos.

O **modo Web** conecta como um dispositivo vinculado, como o WhatsApp Web, o que **não é um
produto oficial do WhatsApp**. O WhatsApp pode restringir ou banir números que descumprem os
[Termos de Serviço](https://www.whatsapp.com/legal/terms-of-service), principalmente por envio
em massa não solicitado. Se você precisa de estabilidade garantida e escala, use o **modo
Cloud API** (oficial).

Este projeto é para comunicação legítima com clientes. Ele **não tem** e **não terá** recursos
para burlar os sistemas anti-abuso do WhatsApp (disfarce de aparelho, atividade falsa, fazendas
de emuladores). O que ele tem, para proteger você e os seus contatos:

- Limites de envio por instância: intervalo mínimo, por minuto e por hora (ver [Limites de envio](#limites-de-envio))
- Cota diária que cresce com a idade do vínculo, limite diário de primeiras mensagens para desconhecidos e pausa depois de falhas seguidas
- Lista de descadastro: quem responde com uma palavra de parada não recebe mais mensagens (ver [Descadastro e registro de envios](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/pt-BR/14-opt-out-and-send-log.md))
- Registro de tudo o que foi enviado, guardado por `SEND_LOG_DAYS` dias

**Só envie mensagem para quem pediu para receber.** Você é responsável pela forma como usa este
software e por cumprir os termos do WhatsApp e as leis de privacidade, como a LGPD.

## Roadmap

Cada versão é uma tag `vX.Y.Z`, uma [release](https://github.com/firezaprepo/firezap-api/releases)
com as notas e uma imagem Docker `ghcr.io/firezaprepo/firezap-api:X.Y.Z` (a partir da 0.4.0); o
que mudou em cada uma está no [CHANGELOG.md](CHANGELOG.md). `latest` acompanha a `main`; para
ficar numa versão, instale com `--version X.Y.Z` (ou defina `FZ_VERSION` no `.env`).

- [x] **v0.1** — Instâncias (QR e código de pareamento), envio de texto, recebimento, webhooks, sessão persistente
- [x] **v0.2** — Mídia, áudio, reações, confirmações, fila de envio com limites
- [x] **v0.3** — Grupos (criar, gerenciar participantes, links de convite)
- [x] **v0.4** — Painel (inglês e português), instalador, limites diários e caixa de saída de webhooks
- [x] **v0.5** — Digitando, marcar como lida, ligações (eventos e recusa), cartão de contato, foto de perfil e de grupo, prévia de convite, comunidades e canais
- [x] **v0.5.1** — Menções (todos ou uma lista), figurinhas, editar/apagar/reagir só pelo id da mensagem, recusar ligação pelo id
- [x] **v0.5.2** — Cartão de contato recebido traz o vCard (e lista de contatos passa a ser entregue), localização traz coordenadas e endereço
- [x] **v0.6** — Painel novo, nome do aparelho no celular, vídeo redondo, localização em tempo real, enquetes, eventos e convites de grupo
- [x] **v0.7** — Página de documentação em `/docs/` com a referência OpenAPI 3.1, webhook global, monitor de eventos ao vivo, servidor MCP, espera pelo banco ao iniciar
- [x] **v0.8** — Chaves limitadas (leitura ou envio, se quiser só alguns chats), `GET /instances/{id}/webhook`, configurações alteradas por partes, `PUBLIC_URL` em uso
- [x] **v0.9** — Etiquetas do WhatsApp Business (listar, criar, editar, apagar, etiquetar conversas e mensagens, eventos)
- [x] **v0.10** — Modo Cloud API (oficial) nos mesmos endpoints, com templates, botões de resposta e listas
- [x] **v0.11** — Lista de descadastro com palavras de parada, e registro de envios
- [x] **v0.12** — Localização, enquetes com evento de voto, status e perfil do próprio número
- [x] **v0.13** — Organizar conversas (arquivar, fixar, silenciar, não lida, apagar), bloquear pessoas, privacidade
- [x] **v0.14** — Freio para chaves erradas, limite de memória para arquivos e de fluxos de eventos; chaves limitadas com validade e revogadas junto na troca de chave
- [x] **v0.15** — Guia de backup, restauração e atualização; `install.sh --update --version`
- [x] **v0.16** — Token e chave secreta do modo Cloud API cifrados no banco (`FZ_DATA_KEY`)
- [x] **v0.17** — Códigos de erro estáveis (`code` em todo erro) e o guia de versões e compatibilidade
- [x] **v0.18** — Códigos de erro para mensagem ou ligação que o servidor não lembra; recibos por aparelho documentados
- [ ] **v1.0** — Ajustes para produção

Ideias e prioridades são discutidas nas [Issues](https://github.com/firezaprepo/firezap-api/issues).

## Como contribuir

Contribuições são bem-vindas! Antes de abrir um pull request:

1. Abra uma issue descrevendo o problema ou o recurso
2. Faça um fork e crie uma branch a partir da `main`
3. Rode `go test ./...` e `go vet ./...` antes de commitar
4. Mantenha código, comentários e mensagens de commit em inglês

Issues e discussões podem ser escritas em inglês ou em português.

## Segurança

Encontrou uma falha de segurança? **Não abra uma issue pública.** Reporte em particular pelo
[GitHub Security Advisories](https://github.com/firezaprepo/firezap-api/security/advisories/new).

## Licença

Distribuída sob a [Licença Apache 2.0](LICENSE).

Construída sobre o [whatsmeow](https://github.com/tulir/whatsmeow) (MPL-2.0) — obrigado aos
seus mantenedores e colaboradores.
