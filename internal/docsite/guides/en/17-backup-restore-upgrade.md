# Backup, restore and upgrade

The commands below are for an installation made with `install.sh`. They run as root in its folder,
`/opt/firezap-api`, unless the step says otherwise. With the development `docker-compose.yml` the
same commands work from the repository folder. When the API runs on your own PostgreSQL, use
`pg_dump` and `pg_restore` on that database the same way.

## What to keep

Everything the API knows lives in two places:

| What | Where | What is in it |
|---|---|---|
| The database | Docker volume `firezap-api_pgdata` | Instances, WhatsApp sessions (the link to each phone), keys, webhooks, waiting events, labels, opt-outs, send log, Cloud API settings |
| `.env` | `/opt/firezap-api/.env` | Admin key, database password, `FZ_DATA_KEY`, every setting |

Nothing is stored in files outside the database. The rest can be rebuilt:
- the installer downloads `docker-compose.yml` and `install.sh` again, and writes a new `Caddyfile`;
- Caddy requests new HTTPS certificates by itself.

**A backup is as sensitive as the server.** The database holds the WhatsApp sessions: whoever has a
copy can read and send as those numbers until each phone removes the linked device. The `.env`
holds the admin key and `FZ_DATA_KEY`, which decrypts the Cloud API tokens and app secrets stored
in the database. Keep backups readable only by root, encrypt them when they leave the machine, and
keep the copy of `.env` apart from the database dumps.

**Without the `.env` the Cloud API secrets are lost.** A restore without the right `FZ_DATA_KEY`
brings every Cloud API instance back offline, until its access token and app secret are sent
again (see [Configuration](11-configuration.md)).

## Backup

### One copy now

```bash
cd /opt/firezap-api
install -d -m 700 /var/backups/firezap-api
docker compose exec -T postgres pg_dump -U firezap -d firezap -Fc \
  > /var/backups/firezap-api/firezap-api-$(date +%Y%m%d-%H%M).dump
cp -p .env /var/backups/firezap-api/env
```

`pg_dump` copies a consistent snapshot while the API keeps working, so nothing needs to stop. Do
not copy the volume's folder while the database is running: such a copy may not open.

### Every day, automatically

Save this as `/usr/local/bin/firezap-api-backup`:

```bash
#!/usr/bin/env bash
# Daily dump of the FireZAP API database and copy of its .env. Keeps 7 days.
set -euo pipefail
umask 077
D=/var/backups/firezap-api
mkdir -p "$D"
F="$D/firezap-api-$(date +%Y%m%d-%H%M).dump"
cd /opt/firezap-api
docker compose exec -T postgres pg_dump -U firezap -d firezap -Fc > "$F.part"
mv "$F.part" "$F"
cp -p .env "$D/env"
find "$D" -name 'firezap-api-*.dump*' -mtime +7 -delete
```

The dump is written as `.part` and renamed only at the end. That way a dump cut short, for
example by a full disk or a restart, never looks like a good one.

Make it executable and schedule it (here at 03:30 every day):

```bash
chmod 700 /usr/local/bin/firezap-api-backup
echo '30 3 * * * root /usr/local/bin/firezap-api-backup' > /etc/cron.d/firezap-api-backup
```

### Off the server

A backup on the server's own disk is lost along with the server. Encrypt it and copy it to
another place, for example:

```bash
gpg --symmetric --cipher-algo AES256 /var/backups/firezap-api/firezap-api-20270105-0330.dump
scp /var/backups/firezap-api/firezap-api-20270105-0330.dump.gpg backup@other-host:
```

Keep the passphrase somewhere other than the server. Your provider's snapshot of the whole server
also works, as long as you have restored one at least once.

### Checking a backup

This lists what the file holds; an error means the file is damaged:

```bash
docker compose exec -T postgres pg_restore --list < /var/backups/firezap-api/firezap-api-20270105-0330.dump | head
```

The only full test is a restore. Once in a while, restore a backup on another machine, using the
steps below.

## Restore

### On the same server

This replaces the whole database with the backup. Instances, sessions, keys and webhooks go back
to how they were when the backup was made.

```bash
cd /opt/firezap-api
docker compose stop api
docker compose exec -T postgres dropdb -U firezap --force firezap
docker compose exec -T postgres createdb -U firezap firezap
docker compose exec -T postgres pg_restore -U firezap -d firezap --no-owner \
  < /var/backups/firezap-api/firezap-api-20270105-0330.dump
docker compose start api
```

Then check:
- `docker compose logs --since 2m api` shows `instances restored`;
- each linked number logs `Successfully authenticated` within a few seconds, with no new QR code;
- the dashboard lists the instances.

### On a new server

1. **Stop the API on the old server first.** If the old server is still running, run
   `docker compose stop api` there and take a last backup. While two servers use the same
   sessions, they keep disconnecting each other: the log shows `connection replaced by another
   session`.
2. **Put the old `.env` in place before installing.** The installer keeps the keys of an existing
   `.env`, so the new database gets the same password and the admin key stays the same:
   ```bash
   install -d /opt/firezap-api
   install -m 600 env /opt/firezap-api/.env
   ```
3. **Install the version that made the backup, or a newer one.** Look up `FZ_VERSION` in the old
   `.env`, then run the installer with that version. Without `--version` the installer writes
   `latest`:
   ```bash
   sudo bash install.sh --domain api.example.com --version 0.14.1
   ```
4. **Restore the dump.** Copy the dump file to the new server, then run the commands of the
   previous section.
5. **Point the address to the new server** if it moved. Integrations keep the same URL and keys,
   and webhooks keep working without changes.

What changes after a restore:

- **Restore into the same version or a newer one.** A newer version upgrades the database by itself
  when it starts. An older version may refuse to start; see
  [Going back to the previous version](#going-back-to-the-previous-version).
- **Some numbers may need to be linked again.** A number whose phone removed the linked device
  after the backup comes back as `logged_out` and needs a new QR code or pairing code. A number
  linked after the backup is not in it at all.
- **Some webhook events may arrive twice.** Events that were waiting when the backup was made are
  delivered again. Receivers already drop repeats by `id` (see
  [Webhooks and events](04-webhooks-and-events.md)).

## Upgrade

Before upgrading:

1. **Read the [Changelog](10-changelog.md).** While the version is 0.x, a minor version (0.14 →
   0.15) may change the API. A patch version (0.14.0 → 0.14.1) only fixes things.
2. **Take a backup** (above).

Then run:

```bash
sudo bash /opt/firezap-api/install.sh --update --version 0.14.1
```

The installer downloads the current `docker-compose.yml`, pulls the images, restarts the API and
prints the version that is running. The API upgrades the database by itself when it starts.
Linked numbers reconnect by themselves within seconds, with no new QR code. The API is off only
during the restart, a few seconds; calls made during it fail and should be retried. Webhook events
wait in the database and are delivered after the restart.

Without `--version`, `--update` keeps the version written in `FZ_VERSION` in `.env`:
- `latest` moves to the newest release;
- a fixed number stays where it is, and the installer warns you.

In production, prefer a fixed number. Then a server restart or a `docker compose pull` never
changes the version by surprise.

The same thing by hand:

```bash
cd /opt/firezap-api
sed -i 's/^FZ_VERSION=.*/FZ_VERSION=0.14.1/' .env
docker compose pull api && docker compose up -d api
```

To check the result:
- `curl -s http://127.0.0.1:8080/` shows the running version (use `FZ_LOCAL_PORT` if you changed
  the port);
- `docker compose logs --since 2m api` shows the start;
- the dashboard shows the instances connected again.

## Going back to the previous version

```bash
cd /opt/firezap-api
sed -i 's/^FZ_VERSION=.*/FZ_VERSION=0.14.0/' .env
docker compose pull api && docker compose up -d api
```

The API's own database changes only add tables and columns. So the previous version usually
starts on the upgraded database and ignores what it does not know.

The exception is the WhatsApp session store. If an upgrade changed it, the older version refuses to
start with `prepare session store: unsupported database schema version`. In that case, restore the
backup taken before the upgrade; anything done after it is lost. The Changelog says when a version
changes the session store.

Every published version can be pulled again by its number (images exist from 0.4.0 on). So
`--update` removing old images from the disk does not stop you from going back.

## PostgreSQL

The database image is fixed at PostgreSQL 17, and `--update` only brings its minor updates. A move
to the next major PostgreSQL version needs a dump and a restore like the ones above. It will come
with its own steps in the Changelog.
