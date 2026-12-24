# Configuração

Toda configuração vem de variáveis de ambiente (o arquivo `.env` numa instalação com Docker), então
o mesmo binário roda em qualquer lugar. Um valor inválido impede o servidor de iniciar, com uma
mensagem que diz qual é a variável.

## Obrigatórias

| Variável | Descrição |
|---|---|
| `FZ_ADMIN_KEY` | A chave de admin: painel e rotas de administração. No mínimo 24 caracteres; use um valor aleatório longo. |
| `DATABASE_URL` | String de conexão do PostgreSQL (sessões, instâncias, fila de saída). |
| `FZ_DATA_KEY` | Cifra o token de acesso e a chave secreta do app do modo Cloud API no banco. No mínimo 32 caracteres; o instalador gera uma. Vazia deixa os dois sem cifra. Veja [Cifra dos segredos da Meta](#cifra-dos-segredos-da-meta). |
| `FZ_DATA_KEY_OLD` | A `FZ_DATA_KEY` anterior, só durante a troca de chave. |

## Servidor

| Variável | Padrão | Descrição |
|---|---|---|
| `HTTP_PORT` | `8080` | Porta da API, do painel e desta página. Coloque atrás de HTTPS. |
| `PANEL_URL` | — | Endereço do painel. Uma requisição para esse host que abre `/` vai para o painel (ele também fica sempre em `/dashboard/`). |
| `PUBLIC_URL` | — | Endereço público da API, como os clientes a alcançam (por exemplo atrás de um proxy). `GET /` informa esse endereço junto com o da documentação, e o painel o usa no endereço da API e nas configurações de MCP que mostra. Sem ele, vale o endereço em que o navegador está. |
| `DEFAULT_LANGUAGE` | `en` | Idioma do painel: `en` ou `pt-BR`. |
| `DEVICE_NAME` | `FireZAP` | Nome que o celular mostra em Aparelhos conectados (até 50 caracteres). É enviado na hora de conectar: números já conectados mantêm o nome antigo até serem conectados de novo. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` ou `error`. |
| `DB_CONNECT_TIMEOUT_SECONDS` | `120` | Por quanto tempo o servidor insiste em alcançar o banco ao iniciar (de 1 a 3600). Depois de um reboot, o banco pode subir depois da API. |
| `DB_MAX_CONNS` | `40` | Conexões com o banco que o servidor mantém abertas (de 4 a 1000). Deixe abaixo do `max_connections` do PostgreSQL (100 por padrão), descontado o que outros programas usam. |
| `TZ` | `UTC` | Fuso horário do dia usado pelos limites diários (por exemplo `America/Sao_Paulo`). |

## Mídia

| Variável | Padrão | Descrição |
|---|---|---|
| `MEDIA_MAX_MB` | `16` | Maior arquivo enviado ou baixado, em MB (de 1 a 100). Os arquivos ficam em memória durante o envio. |
| `MEDIA_MEMORY_MB` | `512` | Memória que as requisições com arquivo podem ocupar ao mesmo tempo, em MB (de 64 a 65536). Cada uma ocupa cerca de duas vezes o corpo, um download o maior arquivo; passando disso, elas esperam umas pelas outras (até um minuto, depois `503`). Imagens pequenas quase não contam. |

## Webhooks

| Variável | Padrão | Descrição |
|---|---|---|
| `WEBHOOK_TIMEOUT` | `10` | Segundos que o receptor tem para responder (de 1 a 120). Passou disso, conta como falha. |
| `WEBHOOK_FAILED_RETENTION_HOURS` | `72` | Por quanto tempo os eventos que não foram entregues ficam guardados para reenvio (de 0 a 720; `0` = descartar). |
| `WEBHOOK_ALLOW_PRIVATE` | `false` | Permite webhooks e URLs de mídia para loopback e redes privadas (mesmo host ou rede Docker). Deixe `false` se outras pessoas podem configurar webhooks; link-local e metadados da nuvem continuam bloqueados. |

## Limites de envio

Veja como eles funcionam em [Limites de envio](06-sending-limits.md).

| Variável | Padrão | Descrição |
|---|---|---|
| `SEND_MIN_INTERVAL_MS` | `1000` | Tempo mínimo entre duas mensagens da mesma instância (de 0 a 60000). |
| `SEND_MAX_PER_MINUTE` | `30` | Máximo de mensagens por instância em quaisquer 60 segundos (de 0 a 1000; `0` = sem limite). |
| `SEND_MAX_PER_HOUR` | `600` | Máximo de mensagens por instância em quaisquer 60 minutos (de 0 a 100000; `0` = sem limite). |
| `SEND_QUEUE_MAX` | `50` | Máximo de requisições de envio esperando, por instância (de 1 a 10000); as demais recebem `429`. |
| `SEND_DAILY_SCHEDULE` | vazio | Máximo de mensagens por dia conforme os dias desde que o número foi conectado, por exemplo `20,40,80,160,320,640,1000`. Vazio = sem limite diário. |
| `SEND_NEW_CHAT_SCHEDULE` | vazio | O mesmo, contando só as primeiras mensagens para conversas privadas com quem o número nunca falou, por exemplo `5,10,20,40,60,80,100`. Vazio = sem limite. |
| `SEND_PAUSE_AFTER_FAILURES` | `5` | Falhas de envio seguidas que pausam o envio da instância (de 0 a 1000; `0` = nunca). |
| `SEND_PAUSE_MINUTES` | `15` | Quanto tempo dura a pausa (de 1 a 1440). |
| `SEND_LOG_DAYS` | `30` | Dias que o registro de envios guarda (de 0 a 365; `0` = sem registro). Veja [Descadastro e registro de envios](14-opt-out-and-send-log.md). |

As cotas aceitam até 366 valores; cada um precisa ser um número positivo e nunca menor que o
anterior.

## Monitorando com o Prometheus

`GET /metrics` (chave de admin) responde o estado do servidor no formato de texto do Prometheus:

| Métrica | Labels | Significado |
|---|---|---|
| `firezap_build_info` | `version` | Versão do servidor em execução (sempre 1). |
| `firezap_database_up` | | 1 quando o banco responde. |
| `firezap_instances` | `status` | Instâncias por status de conexão. |
| `firezap_instance_connected` | `instance` | 1 quando a instância está conectada e online. |
| `firezap_instance_sent_last_hour` | `instance` | Mensagens enviadas nos últimos 60 minutos. |
| `firezap_instance_sent_today` | `instance` | Mensagens enviadas hoje. |
| `firezap_instance_send_queue` | `instance` | Requisições de envio esperando a vez. |
| `firezap_instance_sending_paused` | `instance` | 1 enquanto o envio está pausado depois de falhas. |
| `firezap_webhook_events` | `instance`, `state` | Eventos de webhook `pending` ou `failed`, por instância. |
| `firezap_global_webhook_events` | `state` | Eventos do webhook global `pending` ou `failed`. |
| `firezap_events_total` | `event` | Eventos emitidos desde que o servidor iniciou (contador). |
| `firezap_event_stream_viewers` | | Streams de eventos ao vivo abertos. |

As instâncias aparecem só pelo id: sem conteúdo de mensagem e sem números de telefone. Uma
configuração mínima de coleta:

```yaml
scrape_configs:
  - job_name: firezap-api
    scheme: https
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/firezap_admin_key
    static_configs:
      - targets: ["api.example.com"]
```

Alertas úteis: `firezap_instance_connected == 0` por alguns minutos (um número caiu ou foi
desconectado), `firezap_webhook_events{state="failed"} > 0` (um receptor está recusando eventos),
`firezap_database_up == 0`.

## Verificação de saúde

`GET /health` responde `{"status": "ok"}` sem chave enquanto o servidor HTTP está no ar: use para
as checagens do contêiner e do balanceador de carga.

## Cifra dos segredos da Meta

Com a `FZ_DATA_KEY` definida, o token de acesso e a chave secreta do app de cada instância no
[modo Cloud API](13-cloud-api.md) ficam cifrados no banco (AES-256-GCM). Assim, uma cópia só do
banco, como um backup vazado, não revela os dois. A chave fica no `.env`, nunca no banco. Guarde
uma cópia do `.env` junto dos backups, mas não no mesmo lugar dos dumps do banco.

- **Ligar.** Defina a `FZ_DATA_KEY` (por exemplo, `openssl rand -base64 36`) e reinicie. Ao subir,
  o servidor cifra o que estava gravado antes e registra `Cloud API secrets encrypted with
  FZ_DATA_KEY`. Sem a chave, ele registra um aviso quando há algo sem cifra para proteger. As
  instalações feitas com o `install.sh` ganham uma chave na instalação, ou no primeiro `--update`.
- **Trocar a chave.** Passe a chave atual para a `FZ_DATA_KEY_OLD`, ponha a nova na `FZ_DATA_KEY` e
  reinicie: tudo é cifrado de novo com a chave nova ao subir. Depois apague a `FZ_DATA_KEY_OLD` e
  reinicie de novo.
- **Perder a chave.** Nada decifra os segredos sem ela. O servidor sobe mesmo assim; cada instância
  do modo Cloud API fica fora do ar com um erro dizendo isso, e volta a funcionar quando o token de
  acesso e a chave secreta do app forem enviados de novo (`PUT /instances/{id}/cloud` com os dois).
  O modo Web não é afetado.
- **Voltar para uma versão anterior à 0.16.** Uma versão mais velha não conhece os valores cifrados
  e os manda para a Meta como estão, e a Meta recusa. Depois de voltar, envie de novo o token de
  acesso e a chave secreta do app de cada instância do modo Cloud API.

O que ela não cobre: as sessões do WhatsApp do modo Web e os segredos de assinatura dos webhooks
ficam gravados como estão. Proteja o banco e os backups dele como antes.

> Nunca faça commit do seu `.env`. Use uma `FZ_ADMIN_KEY` longa e aleatória e sirva tudo por HTTPS.
