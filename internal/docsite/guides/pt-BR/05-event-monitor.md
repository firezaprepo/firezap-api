# Monitor de eventos

O monitor de eventos transmite os eventos **na hora em que acontecem**, com Server-Sent Events. Ele
mostra exatamente o que um webhook receberia e funciona mesmo sem webhook configurado. É o jeito
mais rápido de ver o que um número está fazendo, de depurar uma integração ou de montar uma tela ao
vivo.

| Rota | Chave | Transmite |
|---|---|---|
| `GET /instances/{id}/events` | chave de admin, ou a chave daquela instância | os eventos de uma instância |
| `GET /events` | chave de admin | os eventos de todas as instâncias |

A página **Eventos** do painel usa esse mesmo stream.

## O stream

A resposta é `Content-Type: text/event-stream` e fica aberta. Cada evento são três linhas e uma
linha em branco:

```
id: 42
event: message.received
data: {"id":"5f1c2a9e8b7d6c5b4a392817","event":"message.received","instance":"meu-numero","timestamp":"2026-12-22T14:03:11Z","data":{"...":"..."}}

```

- `id`: um número sequencial deste processo do servidor (recomeça quando o servidor reinicia).
- `event`: o nome do evento (veja [Webhooks e eventos](04-webhooks-and-events.md)).
- `data`: o envelope, **o mesmo JSON que um webhook recebe**, numa linha só.

Linhas que começam com `:` são comentários e devem ser ignoradas: `: connected` uma vez, depois que
o histórico recente foi enviado, e `: ping` a cada 25 segundos, para proxies não fecharem uma
conexão parada.

## Histórico recente

Ao conectar, o servidor primeiro repete os eventos mais recentes que guarda **em memória**: até 50
por instância (até 200 no total em `GET /events`), depois manda `: connected` e aí os eventos
novos. Use `?history=0` para pular o histórico. Nada do monitor é gravado em disco, e o histórico
some quando o servidor reinicia.

O servidor não retoma a partir de um `Last-Event-ID`. Se você reconectar, recebe o histórico
recente de novo: descarte duplicatas pelo `id` do envelope.

## Com curl

```bash
curl -N https://api.example.com/instances/meu-numero/events \
  -H "Authorization: Bearer $INSTANCE_KEY"
```

O `-N` desliga o buffer do curl, para os eventos aparecerem assim que chegam.

## No navegador ou no Node.js

A chave vai no cabeçalho `Authorization`, nunca na URL (URL acaba em log). O `EventSource` do
navegador não manda cabeçalhos, então leia o stream com `fetch()`:

```js
async function acompanhar(url, chave, aoReceber, signal) {
  const res = await fetch(url, { headers: { Authorization: "Bearer " + chave }, signal });
  if (!res.ok) throw new Error("HTTP " + res.status);
  const leitor = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await leitor.read();
    if (done) break;
    buf += value;
    let fim;
    while ((fim = buf.indexOf("\n\n")) >= 0) {
      const bloco = buf.slice(0, fim);
      buf = buf.slice(fim + 2);
      let nome = "", dados = "";
      for (const linha of bloco.split("\n")) {
        if (linha.startsWith("event: ")) nome = linha.slice(7);
        else if (linha.startsWith("data: ")) dados += linha.slice(6);
      }
      if (dados) aoReceber(nome, JSON.parse(dados));
    }
  }
}

const parar = new AbortController();
acompanhar("https://api.example.com/events", chaveAdmin, (nome, evt) => console.log(nome, evt.instance, evt.data), parar.signal);
// parar.abort() para fechar
```

Reconecte com um pequeno intervalo quando o stream terminar.

## Bom saber

- Quem fica muito para trás (mais de algumas centenas de eventos esperando) é desconectado, em vez
  de deixar o servidor lento; dá para conectar de novo.
- Apagar uma instância fecha os streams dela.
- Atrás do nginx, o servidor manda `X-Accel-Buffering: no` para o stream não ficar retido. Confira
  se o timeout de leitura do seu proxy é maior que o ping de 25 segundos.
- O monitor é para acompanhar. Para entrega garantida, com novas tentativas, use um
  [webhook](04-webhooks-and-events.md).
- Para acompanhar a saúde do servidor ao longo do tempo (instâncias conectadas, tamanho da fila,
  eventos por tipo), use as métricas do Prometheus em `GET /metrics`: veja
  [Configuração](11-configuration.md).
