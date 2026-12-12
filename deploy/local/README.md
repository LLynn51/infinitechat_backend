# Local dependency foundation

This directory owns the replaceable local dependency stack for the user module.
Application services continue to run on the host during the early reproduction
stages; containers expose their ports only on `127.0.0.1`.

## Automated isolated setup (PowerShell 7)

From the repository root, run:

```powershell
.\deploy\local\setup.ps1 -CoreOnly
.\deploy\local\verify.ps1 -Integration
```

Setup creates the ignored `.env` once, with random credentials. Default generated
ports are MySQL `13306`, Redis `16379`, etcd `12379`, Kafka `19092`, and MinIO
`19000/19001`, so the existing pilot stack can continue running. `-CoreOnly`
starts MySQL and Redis; omit it when the later stages need all dependencies.
Existing `.env` values and persistent volumes are preserved.

The application database and the separate `infinitechat_test` and
`infinitechat_migrations_test` databases are owned
by this Compose project. Integration tests refuse database names without the
`_test` suffix. Verification runs all Go tests and applies the embedded schema
to the application database. Credentials are loaded into process environment
variables, never passed as command-line flags or printed.

Run `go run ./cmd/migrate -status` from `backend` with `MYSQL_DSN` set to inspect
applied migrations. The migrator serializes concurrent starts, checks checksums,
and resumes interrupted idempotent table creation. Applied SQL files are
immutable: add a new numbered migration when schema evolves. This migrator
accepts only idempotent `CREATE TABLE IF NOT EXISTS` statements; non-idempotent
alterations require a separately reviewed migration strategy.

The core stack also includes Mailpit on SMTP `11025` and inbox UI `18025`.
`run-user.ps1` starts the current user API. See `backend/docs/AUTH.md` for account
flows and production SMTP/SMS configuration. Integration verification uses three
fixed test identities, removes their database rows and captured mail, and keeps
migration-history mutation tests in their own separate schema.

`start-backend.ps1` builds and starts User API (8104), Offline API (8101), and
Realtime (8102, WS 9101), recording only task-owned processes under `.runtime`.
`stop-backend.ps1` validates recorded executable paths before stopping them.
See `backend/docs/MESSAGING.md` for WS tickets, durable acknowledgements, replay
and read cursors. `verify-linux.ps1` runs the messaging integration suite with the
Go race detector in a read-only Linux toolchain container. Its module/build cache
volumes are owned by the infinitechat development setup. The complete test suite
uses ten fixed test identities; later feature tests reuse them.

## Manual stack setup

1. Copy `.env.example` to `.env`.
2. Replace every `CHANGE_ME` value. Do not commit `.env`.
3. Make sure ports `3306`, `6379`, `2379`, `9092`, `9000`, and `9001` are free.
4. Validate and start the stack:

   ```powershell
   docker compose --env-file .env -f compose.yaml config
   docker compose --env-file .env -f compose.yaml up -d
   docker compose --env-file .env -f compose.yaml ps
   ```

5. Load the same variables before running Go services from the host:

   ```powershell
   . .\import-env.ps1
   ```

6. Stop containers without deleting data:

   ```powershell
   docker compose --env-file .env -f compose.yaml down
   ```

Named volumes intentionally survive `down`. Only use `down -v` when the local
data is known to be disposable.

## Temporary reuse of infinitechatgo services

The 2026-11-26 audit found these stopped example containers:

| Dependency | Container | Image | Host endpoint | Authentication |
|---|---|---|---|---|
| Redis | `infinitechatgo-redis` | `redis` | `127.0.0.1:6379` | none |
| etcd | `infinitechatgo-etcd` | `gcr.io/etcd-development/etcd:v3.5.21` | `127.0.0.1:2379` | none |
| Kafka | `infinitechatgo-kafka` | `apache/kafka:3.9.2` | `127.0.0.1:9092` | none |

They can be reused temporarily:

```powershell
docker start infinitechatgo-redis infinitechatgo-etcd infinitechatgo-kafka
```

While reusing them, export `REDIS_PASSWORD` as an empty value. The application
YAML files mark every field inherited from the example project. Replace those
values when switching to this directory's Compose stack.

The legacy Redis container publishes `6379` on all host interfaces and has no
password. Treat it as temporary local-only infrastructure and do not expose the
host to an untrusted network while it is running.

MySQL was reachable on host port `3306`, but its owner and credentials were not
inferred from the running process. The reference YAML used a privileged root
account; this repository deliberately requires `MYSQL_USER` and
`MYSQL_PASSWORD` to be supplied locally instead.

No reusable MinIO container was present. The reference YAML used endpoint
`http://localhost:9000` and default-style credentials; this repository does not
copy those credentials and requires new values in `.env`.

## Configuration ownership

- `deploy/local/.env`: local credentials, ignored by Git.
- `deploy/local/.env.example`: variable names and non-secret defaults.
- `deploy/local/import-env.ps1`: loads `.env` into the current PowerShell process
  without printing credential values.
- `backend/service/user/api/etc/user-api.yaml`: user-api connection mapping.
- `backend/service/user/rpc/etc/user.yaml`: user-rpc connection mapping.
- `compose.yaml`: container versions, ports, health checks, volumes, network.
