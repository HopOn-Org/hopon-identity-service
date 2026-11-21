# HopOn Identity Service

## Docker

Build the image from the repository root:

```sh
docker build -t hopon-identity-service .
```

Run with your local environment file. For PostgreSQL and Keycloak running on
the Docker Desktop host, override their addresses so the container can reach them:

```sh
docker run --rm --name hopon-identity-service -p 8081:8081 --env-file .env -e DB_HOST=host.docker.internal -e KEYCLOAK_BASE_URL=http://host.docker.internal:8080 -e OTP_LOG_CODES=false hopon-identity-service
```

If those dependencies run elsewhere, use their reachable hostnames instead.
`localhost` inside the container refers to the container itself. When using JWT
authentication, keep `KEYCLOAK_ISSUER` equal to the token's issuer and configure
`KEYCLOAK_JWKS_URL` with an address reachable from the container if needed.

The image runs as a non-root user and listens on port 8081. Environment files
are excluded from the build; configuration is supplied at runtime. Apply database
migrations separately before starting the service; startup does not apply them.

## Database migrations

From the repository root, apply pending migrations using `.env` (process
environment takes precedence):

```sh
go run ./cmd/migrate up
go run ./cmd/migrate version
```

The command embeds `db/migrations/*.sql`, applies `.up.sql` scripts in version
order and tracks progress in `schema_migrations`. Repeating `up` skips applied
versions. Database advisory locks serialize migration runners. Failed migrations
stop execution and leave a dirty version requiring inspection and manual recovery;
the command never automatically resets versions or drops tables.

For Neon, the command automatically uses the direct hostname by removing
`-pooler` from the configured Neon host. The API continues using `DB_HOST`.
Optionally set `MIGRATION_DATABASE_URL` to an explicit direct PostgreSQL URL
with a separate migration role. TLS and `PGCHANNELBINDING` settings are respected.

The Docker image also includes this command:

```sh
docker run --rm --env-file .env --entrypoint /app/migrate hopon-identity-service up
```

Run migrations once before deploying API replicas. If tables were previously
created manually without migration tracking, reconcile the schema and migration
history first; the command does not silently treat existing tables as migrated.

## Local PostgreSQL configuration

Copy `.env.example` to `.env` if needed. The local defaults expect PostgreSQL
on `localhost:5432`, a database and login role named `hopon_identity`, and the
development password `hopon_local_password`. Create that role and database in
your local PostgreSQL instance, or update `.env` to match your existing setup.
The role must own the database to run the migrations.

Run the service from the repository root so `config.Load()` can find `.env`.
Process environment variables override values in the file. Configuration includes
`DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD`, and `DB_SSLMODE`.
Use `disable` only for local PostgreSQL; set the appropriate SSL mode elsewhere.
Values may be unquoted or enclosed in matching single or double quotes; expansion
and inline comments are not supported.

`internal/platform/config` exposes validated settings as `Config.Database` and a
`Database.URL()` method for database connections. Never log the resulting URL
because it contains the password. The API validates configuration at startup;
the database connection layer and migration runner are not wired yet.
