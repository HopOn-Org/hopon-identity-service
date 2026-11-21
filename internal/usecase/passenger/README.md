# Passenger registration (MVP)

The flow is:

1. App sends an OTP session ID, six-digit code and profile details.
2. Server checks the stored session under a row lock: registration purpose,
   expiry, attempt limit, HMAC verifier and consumption state.
3. Server passes the verified phone identity internally to passenger registration.
4. New users get a Keycloak identity, then user and passenger rows in one transaction.
5. Existing users get a passenger profile only if one is missing.
6. Server assigns PASSENGER and returns the created or existing account.

No signed registration-proof tokens are used. The phone is read from PostgreSQL;
`phone_number`, `phone_verified`, user IDs and roles are not accepted in this request.

## Setup

Apply `db/migrations/000008_create_passenger_provisions.up.sql` after the earlier
migrations. Keep the existing Keycloak service-account configuration. Set a
persistent random `OTP_VERIFIER_SECRET` of at least 32 bytes server-side. There
is no proof-signing secret setting anymore. If either the OTP verifier secret or
Keycloak client secret is missing, registration responds 503; a configured short
OTP verifier secret prevents startup. Never ship these secrets to the mobile app.

OTP generation and storage are implemented by `phoneverification.RequestOTP`.
It accepts a phone in E.164 format, generates an unbiased cryptographically random
six-digit code (including leading zeros), stores its salted HMAC verifier with
REGISTRATION purpose, a five-minute expiry and three allowed failed attempts.

```go
codec, err := security.NewOTPVerifier(cfg.OTPVerifierSecret)
// Handle err before constructing the use case.
requestOTP := phoneverification.NewRequestOTP(sessions, codec, codec)
issued, err := requestOTP.Execute(ctx, phone)
// After successful storage, pass issued.Code internally to the future SMS adapter.
```

The result includes the stored session ID, expiry and attempt limit; Code is an
internal delivery handoff excluded from JSON. The protected internal
`POST /internal/auth/otp/request` endpoint generates and stores a session only;
it never sends SMS or returns the code. No public request-OTP endpoint exists.
Request rate limits, resend
cooldowns and challenge supersession are also separate work: repeated requests
currently create independent sessions. Plaintext codes are not stored. Explicit
local debugging can log generated codes with `OTP_LOG_CODES=true` (default false);
the event states `sms_sent=false`. Internal credentials and proofs are not logged.
Existing verifier formats must be replaced by newly issued OTPs.

## Registration request

`POST /api/v1/passengers/register` does not require an access token because the
Keycloak identity may not exist yet:

```json
{
  "otp_session_id": "<session ID returned by OTP issuance>",
  "otp_code": "123456",
  "first_name": "Example",
  "last_name": "Passenger",
  "email": "optional@example.com"
}
```

The handler verifies the OTP before calling registration. It never binds client
JSON to the internal `VerifiedPhoneIdentity`. Success returns `user`, `passenger`
and `already_registered`: 201 for a new passenger profile, 200 for an existing one.
Duplicate requests do not overwrite profile fields. Suspended accounts and
passenger profiles are rejected. Wrong/expired/used OTPs return 401; exhausted
sessions return 429. Use HTTPS and never log OTP request bodies.

## Retries

`VerifyOTP.Execute` is one-time verification and rejects consumed OTPs.
`VerifyRegistration` permits only the same phone's registration to resume with
the same correct code until the session expires. It checks registration purpose
and attempt limits again. Incorrect retry codes count toward the limit even on
consumed sessions. Failed-attempt writes commit before validation errors return.

The durable provision row reserves a stable opaque Keycloak username, and a row
lock serializes registration for that phone. Construct registration/verification
stores with the application pool in production. If Keycloak succeeds but the DB
write fails, retry finds the same identity. If role assignment fails after the DB
commit, registration returns 503 with Retry-After; retry completes the role mapping.
No background worker is included. If the OTP expires, obtain a new registration
OTP for the same phone to resume. Deleted/rebound accounts require a separate
recovery policy and are never automatically reactivated.

## Profiles

- `GET /api/v1/users/me`: finds the local user using the authenticated JWT sub.
- `PUT /api/v1/users/me`: replaces first name, last name and optional email only.
  Both names are required; omitted/null email clears it. Email is trimmed and
  lowercased. Phone, IDs, status and roles cannot be changed through this endpoint.
- `GET /api/v1/passengers/me`: finds that user's passenger profile and requires
  the PASSENGER realm role. Refresh login tokens after newly assigning the role.

## Tests

```powershell
go test -short ./...
$env:POSTGRES_INTEGRATION = "1"
go test ./tests/integration -run '^TestPostgresRepositories$' -v -count=1
```

Unit tests cover OTP comparisons, invalid/expired/used sessions, attempt limits,
concurrency, registration resume, profile access and rejection of client flags.
Integration tests use an isolated rolled-back PostgreSQL schema and a fake
identity provider; no live Keycloak accounts are created.
