# PostgreSQL repositories

Use-case repository interfaces live in their respective `internal/usecase/*/ports.go`
files. Concrete repositories accept `*pgxpool.Pool`, `*pgx.Conn`, or `pgx.Tx` through
`DBTX`. The adapter never opens or closes a caller's database connection.

```go
var users user.UserRepository = postgres.NewUserRepository(pool)
profile, err := users.GetByKeycloakID(ctx, keycloakID)
```

Repositories cover users, passenger profiles, driver profiles, vehicles, driver
documents, vehicle documents, phone verifications and append-only audit logs.
Document repositories are in `driver_document_repository.go` and
`vehicle_document_repository.go`.

`Create` always uses database-generated IDs/timestamps and returns the persisted
record. Pass required statuses explicitly. `Update` preserves identity links,
ownership, creation timestamps and document storage keys. It returns the updated
record with a database-generated `UpdatedAt`. User reads exclude soft-deleted
accounts; `SoftDelete` also deactivates the account and releases its verified
phone uniqueness claim. Lists are ordered by creation time and ID and require a
limit of 1..100 and a nonnegative offset. Empty lists are non-nil slices.

Repositories enforce storage constraints, not application authorization. Use cases
must check ownership, review permissions, state transitions and profile rules.
Normalize email and vehicle registration numbers before persistence; repositories
do not silently alter them. No Keycloak HTTP code belongs here.

Database errors map to `domain.ErrNotFound`, `ErrAlreadyExists`, `ErrInvalidInput`
and `ErrPhoneAlreadyVerified`. Cancellation/deadline errors are preserved.
Database error messages/details are omitted because they may contain private
values. Unknown PostgreSQL errors retain only their SQLSTATE.

## Transactions

Use the callback's database handle for every participating repository:

```go
err := postgres.WithTransaction(ctx, pool, func(db postgres.DBTX) error {
    users := postgres.NewUserRepository(db)
    passengers := postgres.NewPassengerRepository(db)
    created, err := users.Create(ctx, newUser)
    if err != nil {
        return err
    }
    _, err = passengers.Create(ctx, domain.PassengerProfile{
        UserID: created.ID,
        Status: domain.PassengerStatusActive,
    })
    return err
})
```

Callback errors and panics roll back; successful callbacks commit. Passing an
existing transaction starts a savepoint. PostgreSQL transactions cannot make
remote Keycloak calls atomic with database writes; orchestration belongs in the
use cases.

For OTP verification, use a transaction-bound repository, call
`GetByIDForUpdate`, compare the secret HMAC verifier, then call `IncrementAttempts`
on a failed comparison or `Consume` on success before committing. Expected wrong
OTP outcomes must not roll back the increment: commit the failed-attempt update
and return the application validation error afterward. Both writes atomically
reject expired, consumed or exhausted records. Their `ErrNotFound` can mean an
absent or ineligible record; the locked record allows the use case to choose the
specific domain error. `Create` initializes attempt/consumption state in the
database, ignoring caller-supplied state. Never pass plaintext OTPs.

Audit records support creation and reading only. Callers must redact audit JSON
before insertion; the database append-only trigger blocks mutations.

## Tests

```powershell
go test -short ./...
$env:POSTGRES_INTEGRATION = "1"
go test ./tests/integration -run '^TestPostgresRepositories$' -v -count=1
```

The opt-in PostgreSQL test reads `DB_*` settings from the repository `.env`, with
process environment taking precedence. It applies existing migrations in a new
schema inside a transaction and rolls the transaction back, preserving existing
application tables and data. The configured database role needs permission to
create a schema. `-short` skips live integration tests, including Keycloak.

## Vehicle storage

`vehicles` is the vehicle type catalog (`id`, `code`, `name`). It is seeded with
TUK, Car, Motorbike and Van. `driver_vehicle` stores each driver's registered
vehicle and links `driver_id` to `driver_profiles.id` and `vehicle_type_id` to
`vehicles.id`. Vehicle documents reference `driver_vehicle.id`.

Migration 000013 preserves existing vehicle and document IDs. API requests and
responses continue using type codes (for example `TUK_TUK` and `CAR`); repository
queries resolve these codes to catalog IDs. The admin vehicle type endpoints manage catalog entries, and onboarding accepts
registered catalog codes. Rollback refuses
types outside the original four rather than losing those records.
