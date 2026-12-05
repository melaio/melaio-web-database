# Melaio Web Database

[![CI](https://github.com/melaio/melaio-web-database/actions/workflows/ci.yml/badge.svg)](https://github.com/melaio/melaio-web-database/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8.svg)](go.mod)

Melaio Web Database is the self-hosted web UI and API behind Melaio's Database tool:
browse, query, edit and move data across eight database engines, for a whole
team, with roles and an audit log. Kafka, NATS and RabbitMQ come with it.

![The Database screen: a table's rows open, with a column's menu on "Copy 4 values of order_id"](docs/screenshot.jpg)

![The MongoDB documents view: a collection's documents with their fields and nested arrays](docs/mongodb.jpg)

![The Redis browser: keys with their type and TTL, and one key's fields](docs/redis.jpg)

![The S3 browser: a bucket's objects and one object's details with a presigned link](docs/s3.jpg)

![The Kafka consumer groups: a group's lag and its committed offsets](docs/kafka.jpg)

[Features](#features) · [Quick start](#quick-start) · [Configuration](#configuration) · [Contributing](#contributing) · [License](#license)

## Features

**Connections and engines**

- PostgreSQL, MySQL and MariaDB, SQLite, MongoDB, ClickHouse, Redis,
  Elasticsearch and S3 — each connection with one to many database-user profiles
  and an optional SSH tunnel.
- Kafka, NATS and RabbitMQ next to the databases: topics, partitions, consumer
  groups and messages; JetStream streams, consumers and key-value buckets;
  queues, exchanges, bindings and connections — with publish, request and a live
  tail.
- Passwords, SSH keys and API secrets are encrypted with `MASTER_KEY`
  (AES-256-GCM) and never returned by the API. Connections, SSH tunnels included,
  start from the server; the browser never talks to a database.

**Everyday work**

- Browse databases, schemas, tables, views, functions, triggers and indexes.
- A query tab with driver-aware completion, history and saved queries; several
  tabs at once.
- A table view: edit rows, add or paste rows, filter, sort and page without SQL,
  and turn the filter into a query.
- Export to CSV, Excel, JSON, JSON lines, Markdown or INSERT statements; import a
  file; dump a database; compare two.
- Data operations run by the backend, with a preview first: mask, seed, subset
  and transfer.
- Monitor a server: sessions, locks, a dashboard and the largest tables; end a
  session when the role allows it.
- Dedicated views for Redis (keys, types, TTL), Elasticsearch (indices,
  documents, console) and S3 (buckets, objects).

**For the team**

- Roles grant a connection, its databases, the functions allowed on them and the
  database-user profile each request runs as.
- Users, roles, connections and the audit log have their own Administration area.
- Sign in with email and password, or OpenID Connect (Google, Keycloak,
  Authentik, …).
- An audit log of every query and operation — user, connection, database,
  function, statement, result, rows and duration — purged after the retention
  window.
- Your own storage: SQLite by default (one file, easy to back up), or PostgreSQL
  through `DATABASE_URL`.

## Quick start

Prebuilt images are published to GHCR as `ghcr.io/melaio/melaio-web-db`,
for linux/amd64 and linux/arm64, tagged with each release version and `latest`.

### docker run

```sh
docker run -d --name melaio-web-db -p 8083:8083 -v melaio-web-db-data:/data \
  -e MASTER_KEY="$(openssl rand -base64 32)" \
  ghcr.io/melaio/melaio-web-db:latest
```

The server listens on `:8083`, keeps its data in `/data` and runs as a non-root
user. Pin a release tag instead of `latest` where it matters, e.g.
`ghcr.io/melaio/melaio-web-db:1.2.3`. Keep the `MASTER_KEY` you passed: the next
container needs the same one to read the data.

The image is distroless (no shell), so probe it from outside:
`curl -fsS http://localhost:8083/healthz`.

### Docker Compose

An example `docker-compose.yml` using the published image:

```yaml
name: melaio-web-db

services:
  melaio-web-db:
    image: ghcr.io/melaio/melaio-web-db:latest
    restart: unless-stopped
    ports:
      - "8083:8083"
    environment:
      # openssl rand -base64 32 — keep a copy: it encrypts every stored secret.
      MASTER_KEY: "<the key>"
    volumes:
      - melaio-web-db-data:/data

volumes:
  melaio-web-db-data:
```

With it saved and `docker compose up -d` run, open <http://localhost:8083>: the
first visit asks you to create the admin account. `GET /healthz` answers
`{"ok":true}` once the server is ready.

Every other setting from [Configuration](#configuration) goes under
`environment:` the same way — or put them in a `.env` file and point
`env_file` at it ([`.env.example`](.env.example) lists them all).

The server keeps its data in the `melaio-web-db-data` Docker volume.

> **Keep a copy of `MASTER_KEY`.** It encrypts every stored database password,
> SSH key and secret. Losing it loses all of them: there is no recovery.

## Getting started

With the server up at <http://localhost:8083>:

1. **Create the admin account.** The first visit asks for an email and a
   password; that account is the server admin.
2. **Add a connection.** Database → **New connection**: pick the engine, fill in
   the server and one database-user profile (name, user, password, read only),
   and add an SSH tunnel when the server is only reachable through one.
   **Test connection** verifies the profile and lists the databases it sees.
3. **Add the people.** Administration → **Users** → **Add user…** creates an
   account with a first password; its owner chooses a new one at first sign-in.
   With `SMTP_HOST` set, **Invite** emails a one-time link instead: the person
   chooses their own password, and the link stops working once used.
   A fresh account sees no database until a role grants one.
4. **Make a role.** Administration → **Roles** → **New role**: start from
   `viewer`, `editor` or `admin`, then add one grant per connection — its
   databases, the functions and the profile the request runs as. Assign the role
   to the user.
5. **Work.** Back in Database, connect and browse a table, open a query tab or
   edit rows. Only the databases and functions a role grants appear; anything
   else is refused with `403` and recorded in the audit log.
6. **Review.** Administration → **Audit** filters by user, connection, function,
   result and time, and downloads the rows as CSV.

## Roles and permissions

A role is a set of grants. Each grant names a **connection**, the **databases**
it reaches (`*` or a list), the **functions** it may use (`browse`, `query`,
`write`, `ddl`, `export`, `import`, `dump`, `compare`, `dataops`, `monitor`,
`terminate`) and the **profile** — the database user the request runs as. A
user's effective access is the union of every role assigned to them.

For a reading function the server picks the least-privileged granted profile (a
read-only one when available); a writing function needs a writable profile.

> **What this protects — and what it doesn't.** Roles are a guardrail against
> mistakes and careless use of this tool: they keep a member from browsing,
> querying or writing where they shouldn't, and the audit log records what
> happened. They are **not** a security boundary around the database. The server
> signs in with the credentials stored in the profile, so anyone holding those
> credentials outside this tool can still use them.
>
> Prefer one connection and one dedicated database user per purpose: a
> read-only user for readers, a narrowly scoped user for writers, one
> connection per environment and team. Keep the database's own grants as the
> last word and don't share an admin database user across connections or roles.

## Configuration

All settings are environment variables. [`.env.example`](.env.example) lists them
with a comment; the `docker-compose.yml` example above takes them under
`environment:` — or through `env_file` pointing at a `.env`.

| Variable | Default | Meaning |
|---|---|---|
| `MASTER_KEY` | (required) | 32 random bytes in base64 (`openssl rand -base64 32`). |
| `MASTER_KEY_FILE` | | A file holding the key instead (e.g. a Docker secret). Set one of the two, not both. |
| `DATABASE_URL` | | `postgres://…` to keep the server's data in Postgres instead of SQLite. Same migrations. |
| `PUBLIC_URL` | | The URL users open, e.g. `https://db.example.com`. Sets `Secure` cookies when https, the allowed WebSocket `Origin` and the OIDC callback (`/auth/oidc/callback`). |
| `TRUST_PROXY` | | IPs or CIDRs of your reverse proxy, comma separated. `X-Forwarded-For/Proto/Host` are ignored from anyone else. |
| `ADMIN_EMAIL` | | Email of the first admin, created at startup only while the server has no user. Set together with `ADMIN_PASSWORD_FILE`. |
| `ADMIN_PASSWORD_FILE` | | File holding that admin's password (e.g. a Docker secret). |
| `SEED_CONNECTIONS_FILE` | | A JSON file of connections (`{"connections":[…]}`); at startup the server creates the ones it doesn't have yet, by name, and leaves an existing one as it is. The demo's is `demo/seed/connections.json`. |
| `OIDC_ISSUER` | | Issuer URL of the OpenID Connect provider. Set it with the two below to turn on OIDC sign-in. |
| `OIDC_CLIENT_ID` | | OIDC client id. |
| `OIDC_CLIENT_SECRET` | | OIDC client secret. |
| `OIDC_ALLOWED_DOMAINS` | | Comma-separated email domains (e.g. `example.com,corp.example`) that may get a new account at first OIDC login. Empty allows none: invite people first. |
| `OIDC_ONLY` | `false` | `true` turns password sign-in off for everyone but the first admin. Needs the three OIDC settings. |
| `SMTP_HOST` | | Host of the SMTP server that sends invites. Unset turns email off: **Users** shows no invite form, and `API-USER-INVITE` only returns the link. |
| `SMTP_PORT` | `587` | SMTP port. `465` uses TLS from the first byte; any other port uses STARTTLS when the server offers it. |
| `SMTP_USER` | | SMTP login, set with `SMTP_PASSWORD`; leave both empty for a relay without one. |
| `SMTP_PASSWORD` | | SMTP password. |
| `SMTP_PASSWORD_FILE` | | A file holding the SMTP password instead (e.g. a Docker secret). Set one of the two. |
| `SMTP_FROM` | `SMTP_USER` | The `From:` address of invite emails, e.g. `no-reply@example.com`. |
| `SMTP_TLS_INSECURE` | `false` | `true` accepts a certificate that does not verify, for an internal mail server with a self-signed one. |
| `DATA_DIR` | `/data` | Folder of the SQLite file. |
| `SQLITE_ROOT` | `/data/sqlite` | Folder a SQLite connection may open files under; a path outside it (`..` and symlinks included) is refused. |
| `MAX_ROWS` | `10000` | The most rows one database answer carries; a longer result is cut and marked `truncated: true`. |
| `MAX_UPLOAD_MB` | `256` | The largest file a request may upload (import, script). |
| `DB_SESSION_IDLE` | `15m` | An unused database session (a query tab) closes after this. |
| `AUDIT_RETENTION_DAYS` | `365` | Audit rows older than this many days are purged daily. |
| `WEB_DIR` | `/app/web` | Folder of the web UI build. |
| `LISTEN_ADDR` | `:8083` | Listen address. |

Set exactly one of `MASTER_KEY` and `MASTER_KEY_FILE`. A missing or wrong key
stops the server with a non-zero exit code and a message saying what to set.

## Behind a reverse proxy (TLS)

TLS is the proxy's job. With Caddy in the same Docker network:

```caddyfile
db.example.com {
	reverse_proxy melaio-web-db:8083
}
```

Set `PUBLIC_URL=https://db.example.com` on melaio-web-db: it turns on `Secure`
cookies, sets the allowed WebSocket `Origin` and builds the OIDC callback
(`PUBLIC_URL/auth/oidc/callback`). Set `TRUST_PROXY` to the proxy's address or
CIDR, e.g. `172.18.0.0/16`; `X-Forwarded-For/Proto/Host` from anyone else is
ignored.

## Data, backup and upgrades

- **SQLite (default).** Everything lives in `/data`: `melaio-web-db.db`, plus the
  SQLite files connections may open, under `/data/sqlite` (`SQLITE_ROOT`). A
  DATA_DIR from before the rename keeps its data: on first start `db-server.db`
  becomes `melaio-web-db.db`. Back it up online, safe while the server runs:

  ```sh
  docker run --rm -v melaio-web-db-data:/data -v "$PWD":/backup alpine \
    sh -c 'apk add -q sqlite && sqlite3 /data/melaio-web-db.db ".backup /backup/melaio-web-db.db"'
  ```

- **A Docker volume from before the rename.** It is not mounted any more: copy
  it once into the new volume before the first start, and the server then renames
  the SQLite file in place:

  ```sh
  docker run --rm -v melaio-db_db-server-data:/from \
    -v melaio-web-db_melaio-web-db-data:/to busybox cp -a /from/. /to/
  ```

- **PostgreSQL.** `pg_dump` the database in `DATABASE_URL`.
- **`MASTER_KEY`.** Back it up with the data, separately: a backup without the
  key cannot restore a single credential.
- **Upgrades.** From source: `git pull && docker compose up -d --build`. With a
  release image: `docker compose pull && docker compose up -d`. Migrations run at
  startup.

## Build and run from source

`make run` builds the web UI and the server, then serves both at
<http://localhost:8083>, its data in `./data`:

```sh
make run
```

It needs `make`, Go 1.26 or newer, Node.js 22 and pnpm (it ships with Node once
`corepack enable` has run). It installs the UI's dependencies when
`web/node_modules` is missing, builds `web/` and the server into `./melaio-web-db`,
then serves both. `Ctrl+C` stops it; the next `make run` reuses the same data.

- Another port: `LISTEN_ADDR=127.0.0.1:9090 make run`
- Another data folder: `DATA_DIR=/tmp/dbs make run`

Without `MASTER_KEY` set, the first run creates `data/.master-key` (mode 0600)
and every later run reuses it. Back it up: it encrypts every stored database
password, SSH key and secret, and losing it loses them all. `data/` is not in
git.

To build only: `make build`. A dev build of the image
(`docker build --build-arg BUILD_TAGS=dev .`) answers with an `X-Api-Id: API-…`
header on every endpoint; release images never send it.

## Contributing

Contributions are welcome. Open an issue for a bug or a feature request, or
send a pull request: keep the change focused, match the style around it, and
make sure the CI workflow passes.

## Security

Please don't open a public issue for a security problem. Report it privately to
the maintainers and give us time to fix it before it is disclosed.

## License

Copyright © Melaio contributors.

Melaio Web Database is free software under the [Apache License 2.0](LICENSE)
(`Apache-2.0`): use it, modify it and distribute it, including commercially and
in closed-source products, as long as you keep the copyright and license
notices. The license also grants patent rights. See [LICENSE](LICENSE) for the
full text.

The database drivers and operations under
[`internal/dbc`](internal/dbc) are licensed Apache-2.0 as well (see
[`internal/dbc/LICENSE`](internal/dbc/LICENSE)).
The web UI is the Melaio Database screen.

