# Event monitor

The event monitor streams events **as they happen**, with Server-Sent Events. It shows exactly what
a webhook would receive, and it works even when no webhook is set, which makes it the quickest way
to see what a number is doing, to debug an integration, or to build a live screen.

| Route | Key | Streams |
|---|---|---|
| `GET /instances/{id}/events` | admin key, or that instance's key | the events of one instance |
| `GET /events` | admin key | the events of every instance |

The dashboard's **Events** page is built on the same stream.

## The stream

The answer is `Content-Type: text/event-stream` and stays open. Each event is three lines and a
blank line:

```
id: 42
event: message.received
data: {"id":"5f1c2a9e8b7d6c5b4a392817","event":"message.received","instance":"my-number","timestamp":"2026-12-22T14:03:11Z","data":{"...":"..."}}

```

- `id`: a sequence number of this server process (it starts again when the server restarts).
- `event`: the event name (see [Webhooks and events](04-webhooks-and-events.md)).
- `data`: the envelope, **the same JSON a webhook receives**, on one line.

Lines starting with `:` are comments, to be ignored: `: connected` once the recent history has been
sent, and `: ping` every 25 seconds so proxies do not close a quiet connection.

## Recent history

On connect, the server first replays the most recent events it keeps **in memory**: up to 50 per
instance (up to 200 in all on `GET /events`), then sends `: connected`, then new events. Add
`?history=0` to skip the replay. Nothing is written to disk for the monitor, and the history is
lost when the server restarts.

The server does not resume from a `Last-Event-ID`. If you reconnect, you get the recent history
again: deduplicate by the envelope `id`.

## With curl

```bash
curl -N https://api.example.com/instances/my-number/events \
  -H "Authorization: Bearer $INSTANCE_KEY"
```

`-N` turns off curl's buffering so events show as they arrive.

## In a browser or Node.js

The key goes in the `Authorization` header, never in the URL (URLs end up in logs). The browser's
`EventSource` cannot send headers, so read the stream with `fetch()`:

```js
async function watch(url, key, onEvent, signal) {
  const res = await fetch(url, { headers: { Authorization: "Bearer " + key }, signal });
  if (!res.ok) throw new Error("HTTP " + res.status);
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += value;
    let end;
    while ((end = buf.indexOf("\n\n")) >= 0) {
      const block = buf.slice(0, end);
      buf = buf.slice(end + 2);
      let name = "", data = "";
      for (const line of block.split("\n")) {
        if (line.startsWith("event: ")) name = line.slice(7);
        else if (line.startsWith("data: ")) data += line.slice(6);
      }
      if (data) onEvent(name, JSON.parse(data));
    }
  }
}

const stop = new AbortController();
watch("https://api.example.com/events", adminKey, (name, evt) => console.log(name, evt.instance, evt.data), stop.signal);
// stop.abort() to close it
```

Reconnect with a short delay when the stream ends.

## Good to know

- A viewer that falls far behind (more than a few hundred events waiting) is disconnected instead
  of slowing the server down; it can connect again.
- Deleting an instance closes its streams.
- Behind nginx, the server sends `X-Accel-Buffering: no` so the stream is not held back. Check
  that your proxy's read timeout is longer than the 25-second ping.
- The monitor is for watching. For delivery you can count on, with retries, use a
  [webhook](04-webhooks-and-events.md).
- To watch the server's health over time (instances connected, outbox size, events per type), use
  the Prometheus metrics at `GET /metrics`: see [Configuration](11-configuration.md).
