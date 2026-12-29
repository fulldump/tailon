# Tailon

<p align="center">
<a href="https://github.com/fulldump/tailon/actions/workflows/go.yml"><img src="https://github.com/fulldump/tailon/actions/workflows/go.yml/badge.svg"></a>
<a href="https://goreportcard.com/report/github.com/fulldump/tailon"><img src="https://goreportcard.com/badge/github.com/fulldump/tailon"></a>
<a href="https://godoc.org/github.com/fulldump/tailon"><img src="https://godoc.org/github.com/fulldump/tailon?status.svg" alt="GoDoc"></a>
</p>


A queue service just for fun.


## Motivation

Just for fun :D

## Performance

Millions of messages per second.

## Projects and authentication

Tailon runs behind the hola.cloud gateway (Glue). Clients authenticate against Glue with a session or a project API key (`Api-Key`/`Api-Secret` headers); Glue forwards a short-lived Ed25519-signed identity in `X-Hola-Identity`, which Tailon verifies with the [`holaidentity`](./holaidentity) package (a verbatim copy of `glue2/holaidentity`, refreshed with its `sync.sh`). No other identity header is trusted.

- Every `/v1` endpoint requires an identity with a project: anonymous calls get `401 unauthenticated`, identities without project `403 project_required`.
- Queues belong to the caller's project. Each project has its own namespace, so two projects can both have a `jobs` queue, and queues of other projects answer `404`.
- `DELETE /v1/queues/<name>` removes the queue and its pending messages (`204`, or `404 queue_not_found`).
- `GET /v1/queues/<name>:read` sends messages, one per line, as they arrive. Headers:
  - `Limit: 10`: ends after that many messages (default 1000).
  - `Ack: 30s`: reserves the messages instead of removing them, see [Reserve and acknowledge](#reserve-and-acknowledge).
  - `Wait: 20s`: total time of the read, a Go duration. When it is over the read ends normally: `200` with what it has sent, possibly nothing. At most 5 minutes (a longer one counts as 5 minutes); `Wait: 0s` reads only what is already in the queue. `400 invalid_wait` if it is not a duration. Without the header the read waits until `Limit`, with no time limit.
- A read stops as soon as its client goes away, so an aborted read does not take the next message. A message that was taken but could not be written to the connection goes back to the front of the queue (then a client that got part of it may see it twice). Without `Ack`, a message written just before the server notices that the client has left is lost, and so are the ones a client receives and does not process.
- `GET /v1/queues/<name>` returns `len` (messages pending), `reserved` (waiting for their acknowledgement), `writes` and `reads`.
- Creating, deleting, writing, reading (it consumes messages) and acknowledging require owner rights on the project (every member and project API key today), otherwise `403 forbidden`. Listing and retrieving queues only need membership.
- `GET /v1/clients` only lists the active readers/writers of the caller's project.
- `GET /me` describes the verified caller (`kind`, `subject`, `project_id`, `roles`, `user`, `api_key`); it needs an identity but no project.
- `/release`, `/openapi.json` and the web console stay public.

Auth errors use the uniform hola.cloud format: `{"error":{"code","message","hint","docs_url"}}`.

### Reserve and acknowledge

`GET /v1/queues/<name>:read` with `Ack: 30s` reserves each message for that time (from `1s` to `12h`, otherwise `400 invalid_ack`). `Limit` and `Wait` work as always. Each line is:

```json
{"receipt":"5-d6626a4a0d8519da8236f713774f652b","deliveries":1,"message":{"id":1}}
```

- `POST /v1/queues/<name>:ack` with `{"receipts":["…"]}` removes the messages: `200 {"acked":1,"unknown":[]}`. `unknown` has the receipts that are not valid, or not any more (the time was over, or they were already used): check it, another reader may have those messages.
- `POST /v1/queues/<name>:nack`, with the same body, gives them back at once: `200 {"nacked":1,"unknown":[]}`.
- A message goes back to the front of the queue, in its original order, with a nack, when its time is over, when its reader leaves before the read has ended, or when Tailon restarts. Its receipt is not valid any more. A client that wants to keep what it has read must end the read with `Limit` or `Wait`, not by closing the connection.
- `deliveries` counts how many times the message has been reserved, this one included. There is no maximum: a consumer that sees too many should save the message elsewhere and acknowledge it, or it will be the first one for ever.
- Delivery is **at least once**: consumers must tolerate repeated messages.
- A queue can have 10,000 reserved messages. Then reads with `Ack` wait until some are settled. The body of `:ack` and `:nack` is at most 1 MiB (`400 invalid_body`).
- A receipt only works in its queue, with the same access rights as reading it.

### Durability

Queues are in memory and also in the data directory (`-datadir`), and they are loaded at startup.

- **The process dies (`kill -9`, a crash):** everything confirmed is safe: messages whose `:write` was answered with `204`, and acks and nacks answered with `200`. A `:write` that has not been answered yet can lose its last messages (what it sent in the last second, at most 64 KiB plus one message). A message that was being sent to a reader without `Ack` may be delivered again.
- **The system dies (power failure, kernel):** the files are synced (`fsync`) every second, so about the last second of writes and acks can be lost, more if the disk is slower than that. Lost acks and reads mean repeated messages. With `-syncwrites`, writes, acks and nacks are answered after an `fsync`, and nothing confirmed is lost; reads without `Ack` still sync every second.
- **A normal stop (`SIGTERM`, `SIGINT`)** saves everything.
- Reserved messages that were not acknowledged come back after a restart, with their `deliveries` (if the process was killed, the count may lack the last second).
- If the disk fails, writes and acks answer `500`. What a failed write sent may be in the queue.

Each queue is one file, `<sha256 of project/name>.queue`: a log with a checksum in every record (see `queue/disk.go`). An incomplete end is dropped at startup, with a warning. The log is rewritten in the background when more than half of it, and more than 1 MiB, is of messages already consumed; that needs space for a second copy of what is pending. Deleting a queue, or purging its project, deletes its file. Only one process can use a data directory. A copy of the directory is a valid backup.

Glue moves a project to another server with `/v1/admin/projects/move/{export,import,discard}` (see `api/project_move.go` and glue2 `docs/project-move.md`). It is like a restart: reserved messages are pending again, with their `deliveries`, and old receipts are not valid.

An installation without a data directory starts with one that is empty. Versions without `-datadir` ignore it: after going back to one of them and forward again, the messages that were pending the first time are there again.

### Namespace scheme

All queues live in one `queue.Service` under the key `<project-id>/<queue-name>` (`queue.Namespaced`). Queue names can not be empty or contain `/`, so a key always belongs to exactly one project, and clients only ever see and send the bare queue name.

### Configuration

| Variable | Meaning |
| --- | --- |
| `DATADIR` (`-datadir`) | Directory of the queues. Default: `data`, in the working directory. |
| `SYNCWRITES` (`-syncwrites`) | `true` to answer writes and acks after an `fsync`. Default: `false`, see [Durability](#durability). |
| `HOLA_IDENTITY_KEYS` | Comma separated Glue public keys (`<kid>:<base64>`). |
| `HOLA_IDENTITY_KEYS_URL` | URL of Glue's key set, e.g. `https://glue2.hola.cloud/.well-known/hola-identity-keys`, fetched at startup. |
| `HOLA_IDENTITY_LEGACY` | `true` to also accept Glue's old unsigned `X-Glue-Authentication` header. |

When no key is configured and legacy mode is off, Tailon logs a WARNING and enables legacy mode anyway. This is a temporary migration default, equivalent to the previous trust in Glue's headers, and only safe while Tailon is reachable exclusively through Glue.

## Web console

`statics/www` (served at `/`, embedded in the binary; `-statics <dir>` serves a directory instead) is the queues UI of hola.cloud (`queues.<domain>`). It uses the shared hola-ui kit (loaded from `console.<domain>/ui/v1/`) and Vue 3 vendored in `lib/` (no CDNs or external fonts):

- `<hola-shell service="queues">`: common bar with project selector, user menu and light/dark theme; `?embed` hides the bar (console iframes). Every API call sends `X-Project` with the shell's project, which is switched in place.
- List of the project's queues with pending/written/read counters, create (409 shown as "already exists") and delete.
- Queue page: read the next N messages (`Limit` header, so the server never consumes more) with a maximum wait, follow live (reconnects when the server ends a read after 1000 messages), send one JSON message or JSON Lines, received messages, active connections (`/v1/clients`) and curl commands for a project API key.
- "Conexión" (advanced): another API base URL and an extra header (e.g. `Api-Key`), stored in localStorage.
- Texts in Spanish, grouped in `const T` in `app.js` for a future i18n.

## Documentation

Find API documentation autogenerated examples: [./doc/examples](./doc/examples)




