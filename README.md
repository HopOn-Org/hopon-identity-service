# HopOn Identity Service

## Driver flow

Driver OTP registration/login, onboarding, private document uploads, admin review,
and current ride eligibility are implemented. Drivers can authenticate before
approval; the DRIVER role alone never authorizes accepting rides. Passengers and
drivers share one identity and user profile. Apply migration 12 before starting
this version. See [driver API payloads and setup](internal/bootstrap/DRIVER_FLOW.md).

## Registration recovery

Before deploying this version, run `go run ./cmd/migrate up` to apply migration
11. Registration now claims its proof in a short database statement, performs
provisioning without holding the proof transaction open, and finalizes using the
same claim. Concurrent requests cannot consume another request's claim. Failed
requests release it for retry; claims left by a crashed process expire after
45 seconds. The two-minute registration proof expiry still applies.

If a finalization commit succeeds but its reply is lost, the service checks its
own completed claim and returns success. Failure logs now identify the stage,
such as `registration_database`, `keycloak_profile_sync`,
`keycloak_role_assignment`, or `registration_proof_finalize`, and include a
PostgreSQL SQLSTATE when available. This does not expose raw dependency errors.

## Admin users

Admin listing, creation and profile/status editing are documented in
[Admin users](internal/bootstrap/ADMIN_USERS.md), including permissions,
Keycloak setup and curl examples.

## User profile photo

Apply migration 10 before starting the updated service:

```sh
go run ./cmd/migrate up
```

Set `GCS_BUCKET_NAME=hopon-storage`. The GCS client uses Application Default
Credentials. For local development, run `gcloud auth application-default login`
with an account allowed to create and delete objects in that bucket. Production
should use an attached service account or workload identity. Docker needs its own
ADC configuration; installing the SDK on the host does not authenticate a container.
Never copy credential files into the image.

All active authenticated users can upload a photo independently of registration:

```sh
curl -X PUT http://localhost:8081/api/v1/users/me/photo \
  -H "Authorization: Bearer <access_token>" \
  -F "photo=@profile.jpg"
```

Use `curl.exe` on Windows PowerShell if `curl` is an alias. Send exactly one file
named `photo`, with no extra form fields. JPEG and PNG are supported up to 5 MiB
and 4096 by 4096 pixels. Images are decoded and re-encoded to strip metadata.
The service generates the storage key; client filenames and user IDs are ignored.

Success returns HTTP 200 with the updated user profile, including
`profile_photo_url`. GET and PUT `/api/v1/users/me` also include this nullable
field. The storage key is internal and is never returned. Existing name/email
updates and registration do not accept or change the photo.

The stored URL is the canonical `https://storage.googleapis.com/<bucket>/<key>`
URL, not an expiring signed URL. Existing bucket permissions are preserved:
private objects require authorized access and this URL alone does not grant it.
The upload endpoint does not change IAM or object ACLs. Public display requires
an appropriate bucket access policy or a separate signed-URL/read mechanism.

Remove a profile photo independently of registration:

```sh
curl -X DELETE http://localhost:8081/api/v1/users/me/photo \
  -H "Authorization: Bearer <access_token>"
```

No request body is needed. Success returns HTTP 200 with the updated user profile
and `"profile_photo_url": null`. Repeating removal when no photo exists also
returns 200. Authentication and an active local user are required; no passenger
role is required. No additional database migration is needed.

Removal first deletes the referenced GCS object, then conditionally clears both
database photo fields. Missing GCS objects count as deleted. A GCS failure returns
503 and retains the reference for retry; a concurrent replacement returns 409
without clearing the new photo. If the database update fails after GCS deletion,
retry removal to clear the retained reference. The old URL can temporarily point
to a missing object in that failure case.

The new object is saved before updating the user; old objects are deleted only
after a successful update. Concurrent replacements return 409 for the losing
upload. Failed cleanup is logged. If a database connection fails with an uncertain
commit outcome, the new object is retained for reconciliation rather than risking
deletion of the saved photo.

Errors: 400 for invalid forms/images, 401 for invalid authentication, 403 for
inactive users, 404 for missing local users, 409 for concurrent changes, 413 for
oversized files, and 503 when photo storage is disabled or unavailable.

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
