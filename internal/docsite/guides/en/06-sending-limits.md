# Sending limits

A WhatsApp number is valuable, and its reputation is fragile: a number that was just linked and
sends like an old one, that writes to many strangers, or that keeps insisting after WhatsApp starts
refusing its messages is what WhatsApp restricts first. The sending limits exist to keep each
number's traffic within normal, legitimate use.

They are a protection, not a guarantee. WhatsApp decides on its own what it considers abuse, and no
limit makes unsolicited bulk messages safe. They also do not disguise anything: the API does not
try to make automated traffic look like a person.

All limits are **per instance**: a busy number never slows down the others. They are set with
environment variables (see [Configuration](11-configuration.md)) and apply to every instance.

## What counts

| Counts as a message | Does not count |
|---|---|
| Text, media, contact cards | Typing / recording indicator (`chats/presence`) |
| Reactions, edits, deletions | Read receipts (`chats/read`) |
| The message sent after an automatic call rejection | Reading groups, invite links, photos, channels |
| Group changes: create (1 + 1 per person added), settings, add/remove/promote/demote (adding counts 1 per person), photo, join, leave, reset the invite link, create a community, link or unlink groups | |
| Number checks (`contacts/check`): 1 per request | |

## The pace: one queue per instance

Every counted action goes through the instance's queue, one at a time, in arrival order:

| Variable | Default | Meaning |
|---|---|---|
| `SEND_MIN_INTERVAL_MS` | `1000` | Minimum time between two messages. |
| `SEND_MAX_PER_MINUTE` | `30` | Most messages in any 60 seconds (`0` = no limit). |
| `SEND_MAX_PER_HOUR` | `600` | Most messages in any 60 minutes (`0` = no limit). |
| `SEND_QUEUE_MAX` | `50` | Most requests waiting for their turn; more are refused. |

A request waits for its turn as long as that fits in its own time limit (about a minute for a
send). When the queue is full, or the pace would hold the message too long, the API answers
`429 Too Many Requests` with a `Retry-After` header and `retryAfter` (seconds) in the body:

```json
{ "error": "the sending limit of this instance was reached", "code": "rate_limited", "retryAfter": 12 }
```

**Nothing was sent**, so it is safe to send again after that time. A single request larger than
the per-minute or per-hour limit (adding 40 people at once with a limit of 30 per minute) can
never pass and is refused with `400`.

## Limits across days

Three more limits work across days. The first two are **off by default**; turn them on for numbers
that send proactively.

### Daily allowance by age of the link

`SEND_DAILY_SCHEDULE` is a comma-separated list: the first value is the limit on the day the
number was linked, the second on the next day, and so on; the last value holds from then on.
Values cannot decrease. Linking the number again starts over from the first value.

```
SEND_DAILY_SCHEDULE=20,40,80,160,320,640,1000
```

20 messages on the first day, 40 on the second, … 1000 a day from the seventh day on.

### New chats per day

`SEND_NEW_CHAT_SCHEDULE` works the same way, counting only text, media and contact cards that open
a **private chat the number never talked to**. Messaging strangers is the strongest spam signal.

```
SEND_NEW_CHAT_SCHEDULE=5,10,20,40,60,80,100
```

A chat is not new when the person wrote to the number, received a message from it before, or was
in the chat history the phone sent when it was linked. Groups and channels never count. The API
keeps a list of the chats (their WhatsApp ids) each number talked to, never the messages.

### Pause after failures

`SEND_PAUSE_AFTER_FAILURES` (default `5`) failed sends in a row pause the instance's sending for
`SEND_PAUSE_MINUTES` (default `15`). Failures are messages WhatsApp refused and numbers that are
not on WhatsApp; a successful send resets the count. A run of numbers that are not on WhatsApp
usually means a bad list, and insisting is what gets numbers restricted.

While paused, sends and number lookups answer `429`, and a `send.paused` event tells your system:

```json
{ "failures": 5, "until": "2026-12-22T14:20:00Z", "lastError": "this number is not on WhatsApp: +5511900000099 (checked with and without the ninth digit)" }
```

`0` turns the pause off.

### When the day ends

The day restarts at midnight in the server's time zone (`TZ`, UTC unless set; for Brazil,
`TZ=America/Sao_Paulo`). Over a daily limit the API answers `429` with `Retry-After` pointing to
midnight.

## Watching the limits

`GET /instances/{id}` shows the current state in `sending`:

```json
{
  "queued": 0,
  "lastMinute": 2,
  "lastHour": 41,
  "today": { "sent": 120, "sentLimit": 1000, "newChats": 3, "newChatLimit": 100, "linkedDays": 21, "failuresInARow": 0 }
}
```

`sentLimit` and `newChatLimit` are absent when that limit is off; `pausedUntil` appears while
sending is paused. The dashboard shows the same, and `GET /metrics` exposes it to Prometheus.

## Suggestions

- Keep the defaults for customer service: people write first, and the number answers.
- For a number that also sends first messages, turn on both schedules, starting low.
- Treat `429` as "try later", never as "try again now in a loop".
- Clean your lists: check numbers with `contacts/check` (up to 20 per request) before a campaign,
  and remove the ones that do not exist.
- Only message people who asked to hear from you, and honor requests to stop.
