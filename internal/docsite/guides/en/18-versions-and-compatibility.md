# Versions and compatibility

FireZAP API follows [Semantic Versioning](https://semver.org): a version is `MAJOR.MINOR.PATCH`.
This page says what an integration can rely on when the server is updated, and what it should be
ready for.

## Before 1.0

While the version is `0.x`, a minor version (`0.16` → `0.17`) may still change a route or a field.
Read the [changelog](10-changelog.md) before updating, and pin the version you tested
(`install.sh --version X.Y.Z`, or `FZ_VERSION` in `.env`). Patch versions (`0.16.0` → `0.16.1`)
only fix things.

## From 1.0 on

Within `1.x`, an integration that works keeps working. Updating from `1.2` to `1.7` needs no
change in your code.

### What is the contract

These do not change within a major version:

- **Routes:** every path and method of the [API reference](#/reference), and the key each one
  accepts.
- **Requests:** the fields each route accepts, their types and their meaning. A field that is
  optional stays optional.
- **Responses:** the fields each route answers, their types and their meaning, and the HTTP status
  of each outcome.
- **Errors:** the `code` of each error and its status (see [Errors](08-errors.md)).
- **Events:** the event names, the envelope (`id`, `event`, `instance`, `timestamp`, `data`) and
  the fields of each `data`, in webhooks and in the event monitor; the webhook headers and how the
  signature is computed (see [Webhooks and events](04-webhooks-and-events.md)).
- **MCP:** the tool names and their arguments (see [MCP](07-mcp.md)).
- **Configuration:** the environment variables and what they do (see
  [Configuration](11-configuration.md)).

### What may change in any version

Your integration should be ready for these, which are not breaking:

- **New routes**, and new **optional** fields in requests.
- **New fields in responses and events.** Ignore the fields you do not know; do not fail on them.
- **New events.** A webhook may receive an `event` you do not know: answer `2xx` and ignore it.
- **New error codes.** If you meet a `code` you do not know, act on the HTTP status.
- **Messages.** The text of `error`, of log lines and of the dashboard may be reworded. Compare
  codes, never messages.
- **Order.** The order of fields in a JSON object, and of items in a list that the reference does
  not say is sorted.
- **Defaults.** A default value (of a limit, for example) changes only in a minor version, with a
  note in the changelog. Set the variable if you depend on its value.

Requests are strict: an unknown field answers `400`. So send a new field only after the server is
on the version that introduced it.

### What needs 2.0

Removing or renaming a route, a field, an event, an error code or a variable; changing the type or
the meaning of one; making an optional field required; changing how keys or webhook signatures
work. None of these happens within `1.x`.

### Deprecation

When something is going away, it is marked **deprecated** in the reference and in the changelog,
with what to use instead. It keeps working until the next major version and is removed only there.

### Exceptions

- **Security.** A fix may refuse something that was unsafe, even in a patch version (for example a
  webhook address that reaches a private network). The changelog lists it under *Security*.
- **WhatsApp and Meta.** Web mode follows the protocol of WhatsApp Web, and Cloud API mode follows
  Meta's platform. When they change or remove a feature, the API cannot keep it; the changelog
  says what changed and why.

## Which versions get fixes

Only the latest release receives fixes, security fixes included. Since updating within a major
version is safe, staying on the latest one is the way to get them. See
[Backup, restore and upgrade](17-backup-restore-upgrade.md) for how to update, and how to go back.

## Database

Each version updates the database when it starts. Updating forward is always supported; going back
to an older version after an update may not be (see
[Going back to the previous version](17-backup-restore-upgrade.md#going-back-to-the-previous-version)).
Keep a backup before updating.
