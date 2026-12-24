# Limites de envio

Um número de WhatsApp vale muito, e a reputação dele é frágil. O WhatsApp restringe primeiro o
número que acabou de ser conectado e já manda como se fosse antigo, que escreve para muitos
desconhecidos, ou que continua insistindo quando o WhatsApp começa a recusar as mensagens dele. Os
limites de envio existem para manter o tráfego de cada número dentro de um uso normal e legítimo.

Eles são uma proteção, não uma garantia. O WhatsApp decide sozinho o que considera abuso, e nenhum
limite torna seguro o envio em massa para quem não pediu. Eles também não disfarçam nada: a API não
tenta fazer tráfego automático parecer gente.

Todos os limites são **por instância**: um número ocupado nunca deixa os outros lentos. Eles são
definidos por variáveis de ambiente (veja [Configuração](11-configuration.md)) e valem para todas
as instâncias.

## O que conta

| Conta como mensagem | Não conta |
|---|---|
| Texto, mídia, cartões de contato | Indicador de "digitando" / "gravando" (`chats/presence`) |
| Reações, edições, exclusões | Confirmação de leitura (`chats/read`) |
| A mensagem enviada depois de recusar uma chamada automaticamente | Consultar grupos, links de convite, fotos, canais |
| Alterações em grupo: criar (1 + 1 por pessoa adicionada), configurações, adicionar/remover/promover/rebaixar (adicionar conta 1 por pessoa), foto, entrar, sair, trocar o link de convite, criar comunidade, vincular ou desvincular grupos | |
| Verificação de números (`contacts/check`): 1 por requisição | |

## O ritmo: uma fila por instância

Toda ação que conta passa pela fila da instância, uma de cada vez, na ordem de chegada:

| Variável | Padrão | Significado |
|---|---|---|
| `SEND_MIN_INTERVAL_MS` | `1000` | Tempo mínimo entre duas mensagens. |
| `SEND_MAX_PER_MINUTE` | `30` | Máximo de mensagens em quaisquer 60 segundos (`0` = sem limite). |
| `SEND_MAX_PER_HOUR` | `600` | Máximo de mensagens em quaisquer 60 minutos (`0` = sem limite). |
| `SEND_QUEUE_MAX` | `50` | Máximo de requisições esperando a vez; as que passarem disso são recusadas. |

Uma requisição espera a vez enquanto isso couber no próprio prazo dela (cerca de um minuto para um
envio). Quando a fila está cheia, ou o ritmo seguraria a mensagem por tempo demais, a API responde
`429 Too Many Requests` com o cabeçalho `Retry-After` e `retryAfter` (em segundos) no corpo:

```json
{ "error": "the sending limit of this instance was reached", "code": "rate_limited", "retryAfter": 12 }
```

**Nada foi enviado**, então é seguro mandar de novo depois desse tempo. Uma única requisição maior
que o limite por minuto ou por hora (adicionar 40 pessoas de uma vez com limite de 30 por minuto)
nunca vai passar e é recusada com `400`.

## Limites entre dias

Outros três limites valem de um dia para o outro. Os dois primeiros vêm **desligados**; ligue-os
nos números que mandam mensagem ativamente.

### Cota diária pela idade da conexão

`SEND_DAILY_SCHEDULE` é uma lista separada por vírgulas: o primeiro valor é o limite do dia em que
o número foi conectado, o segundo o do dia seguinte, e assim por diante; o último vale dali em
diante. Os valores não podem diminuir. Conectar o número de novo recomeça do primeiro valor.

```
SEND_DAILY_SCHEDULE=20,40,80,160,320,640,1000
```

20 mensagens no primeiro dia, 40 no segundo, … 1000 por dia a partir do sétimo.

### Conversas novas por dia

`SEND_NEW_CHAT_SCHEDULE` funciona do mesmo jeito, mas conta só texto, mídia e cartões de contato
que abrem uma **conversa privada com quem o número nunca falou**. Escrever para desconhecidos é o
sinal de spam mais forte que existe.

```
SEND_NEW_CHAT_SCHEDULE=5,10,20,40,60,80,100
```

A conversa não é nova quando a pessoa escreveu para o número, já recebeu mensagem dele antes, ou
estava no histórico de conversas que o celular mandou na hora de conectar. Grupos e canais nunca
contam. A API guarda uma lista das conversas (os ids do WhatsApp) com que cada número falou, nunca
as mensagens.

### Pausa depois de falhas

`SEND_PAUSE_AFTER_FAILURES` (padrão `5`) falhas de envio seguidas pausam o envio da instância por
`SEND_PAUSE_MINUTES` (padrão `15`). Falhas são mensagens que o WhatsApp recusou e números que não
estão no WhatsApp; um envio que dá certo zera a contagem. Uma sequência de números que não estão no
WhatsApp costuma indicar uma lista ruim, e insistir é o que faz o número ser restringido.

Durante a pausa, envios e consultas de número respondem `429`, e o evento `send.paused` avisa o
seu sistema:

```json
{ "failures": 5, "until": "2026-12-22T14:20:00Z", "lastError": "this number is not on WhatsApp: +5511900000099 (checked with and without the ninth digit)" }
```

`0` desliga a pausa.

### Quando o dia vira

O dia recomeça à meia-noite no fuso do servidor (`TZ`, UTC se não for definido; para o Brasil,
`TZ=America/Sao_Paulo`). Acima de um limite diário a API responde `429` com `Retry-After` apontando
para a meia-noite.

## Acompanhando os limites

`GET /instances/{id}` mostra a situação atual em `sending`:

```json
{
  "queued": 0,
  "lastMinute": 2,
  "lastHour": 41,
  "today": { "sent": 120, "sentLimit": 1000, "newChats": 3, "newChatLimit": 100, "linkedDays": 21, "failuresInARow": 0 }
}
```

`sentLimit` e `newChatLimit` não aparecem quando o limite está desligado; `pausedUntil` aparece
enquanto o envio está pausado. O painel mostra o mesmo, e `GET /metrics` entrega isso ao
Prometheus.

## Sugestões

- Para atendimento, mantenha o padrão: a pessoa escreve primeiro e o número responde.
- Para um número que também manda a primeira mensagem, ligue as duas cotas, começando baixo.
- Trate `429` como "tente mais tarde", nunca como "tente de novo agora, em loop".
- Limpe suas listas: verifique os números com `contacts/check` (até 20 por requisição) antes de
  uma campanha e tire os que não existem.
- Só mande mensagem para quem pediu para receber, e respeite quem pedir para parar.
