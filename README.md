# HopOn Identity Service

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
