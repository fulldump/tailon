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
  - `Wait: 20s`: total time of the read, a Go duration. When it is over the read ends normally: `200` with what it has sent, possibly nothing. At most 5 minutes (a longer one counts as 5 minutes); `Wait: 0s` reads only what is already in the queue. `400 invalid_wait` if it is not a duration. Without the header the read waits until `Limit`, with no time limit.
- A read stops as soon as its client goes away, so an aborted read does not take the next message. A message that was taken but could not be written to the connection goes back to the front of the queue (then a client that got part of it may see it twice). There is no acknowledgement: a message written just before the server notices that the client has left is lost, and so are the ones a client receives and does not process. Queues live in memory: a restart empties them.
- Creating, deleting, writing and reading (reading consumes messages) require owner rights on the project (every member and project API key today), otherwise `403 forbidden`. Listing and retrieving queues only need membership.
- `GET /v1/clients` only lists the active readers/writers of the caller's project.
- `GET /me` describes the verified caller (`kind`, `subject`, `project_id`, `roles`, `user`, `api_key`); it needs an identity but no project.
- `/release`, `/openapi.json` and the web console stay public.

Auth errors use the uniform hola.cloud format: `{"error":{"code","message","hint","docs_url"}}`.

### Namespace scheme

All queues live in one `queue.Service` under the key `<project-id>/<queue-name>` (`queue.Namespaced`). Queue names can not be empty or contain `/`, so a key always belongs to exactly one project, and clients only ever see and send the bare queue name.

### Configuration

| Variable | Meaning |
| --- | --- |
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




