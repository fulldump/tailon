# holaidentity

Signed caller identity for hola.cloud services.

Glue (the gateway) authenticates every request once, using a session, a project API key or a workload token. It then resolves the tenant **project** and forwards a short-lived Ed25519-signed token in `X-Hola-Identity`. Services verify the token instead of implementing authentication or API keys themselves.

```
client ──(cookie | Api-Key/Api-Secret)──▶ Glue ──(X-Hola-Identity: hola1.<payload>.<sig>)──▶ service
```

## Using it in a service

```go
import "github.com/fulldump/glue2/holaidentity"

verifier, err := holaidentity.NewVerifierFromEnv() // HOLA_IDENTITY_KEYS / HOLA_IDENTITY_KEYS_URL / HOLA_IDENTITY_AUDIENCE / HOLA_IDENTITY_LEGACY
handler := verifier.Middleware(myRouter)            // anonymous requests pass, invalid tokens get 401

// Inside a handler:
id, ok := holaidentity.FromContext(r.Context())
id.ProjectId   // tenant project: the owner of every resource the call creates or reads
id.Kind        // user | apikey | workload | service
id.UserId()    // human behind the call (user, or the API key's creator)
id.IsOwner()   // may manage ProjectId
id.RequestId   // log correlation, also in the X-Request-Id header
```

`holaidentity.Require` and `holaidentity.RequireProject` protect handlers. They return the same uniform JSON errors as every other hola.cloud service (`{"error":{"code","message","hint","docs_url","request_id"}}`, `request_id` when there is one).

`docs_url` must point at the docs of the installation that answered. Give `Error.DocsURL` a path (`holaidentity.DocsIdentity`, `"/docs/platform/"`): `WriteError` makes it absolute with `DocsBase()`, which is `SetDocsBase`, else `HOLA_DOCS_URL`, else `https://<HOLA_DOMAIN>`, else the domain of the first `HOLA_IDENTITY_AUDIENCE` (`inceptiondb.fulldump.net` → `https://fulldump.net`), else `https://hola.cloud`. Every path used must exist in the site (`site` tests check them).

## Rules for services

1. **Resources belong to `id.ProjectId`.** Never to a user. If a call needs a project and has none, return `project_required` (`RequireProject`).
2. **No service-specific credentials.** Clients use their project API key against any hola.cloud host; Glue validates it.
3. **Do not trust any other identity header.** That includes `X-Glue-Authentication`, `X-Project` and `X-Holacloud-*`. `HOLA_IDENTITY_LEGACY=true` accepts the old unsigned header during the migration, but only while the service can be reached only through Glue.

## Platform admin endpoints

`holaidentity.RequirePlatformAdmin` protects operator-only endpoints (for
example the admin resources contract `GET /v1/admin/resources?project=`,
see glue2 `docs/admin-resources.md`). It accepts only `id.IsPlatformAdmin()`:
a user session (kind `user`, never an API key, workload, service or legacy
identity) that Glue signed with the `platform-admin` role. Glue adds that
role only for the users in its `-admins` list, and only on requests to
platform (system) hosts or on its own server-to-server admin calls, so a
customer app never receives it. Mount it behind a verifier with
`HOLA_IDENTITY_AUDIENCE`, on the service's own API listener.

## Keys

- Generate a key pair with `glue2 -generateidentitykey`.
  - Configure Glue with `IDENTITY_PRIVATEKEY`.
  - Configure services with `HOLA_IDENTITY_KEYS`, or point them at `https://glue2.hola.cloud/.well-known/hola-identity-keys`.
- To rotate the key:
  1. Configure Glue with the new private key, and put the old public key in `IDENTITY_PREVIOUSPUBLICKEYS`.
  2. Restart the services.
  3. After a few minutes, remove the old key.
- Tokens live for 60 s. Verification allows 30 s of clock skew.

## Audience (mandatory in production)

Glue signs every token for the host the request was addressed to (`aud`).
Set `HOLA_IDENTITY_AUDIENCE` to the comma-separated hosts the service is
served at, e.g. `inceptiondb.hola.cloud,inceptiondb.localhost`
(`*.example.com` matches subdomains). Otherwise a backend that receives
visitors' tokens (a customer app, a container, a lambda) could replay them
against this service for their lifetime (60 s). Listeners that serve
customer domains (lambdas serving, run gateway) must use a separate verifier
without audiences.
