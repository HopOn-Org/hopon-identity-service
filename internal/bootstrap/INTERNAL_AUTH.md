# Keycloak SPI internal authentication APIs (Part F)

These APIs run on the existing Go server and are intended only for the Keycloak
SPI. They do not issue OAuth tokens, establish an OIDC authentication session,
or implement the Java authenticator. Existing public registration/profile
endpoints and use cases remain in place.

## Setup

1. Apply migration `000009_auth_proofs.up.sql` after migration 8 using the migration
   tool. Startup never applies migrations. The down migration destroys proofs.
2. Configure `HOPON_INTERNAL_TOKEN` with at least 32 random bytes in the Go
   environment and the Keycloak container. The same credential must be used by
   both. Never put it in React Native, logs, command-line arguments or committed
   files. The local ignored `.env` contains the Go credential.
3. Keep `OTP_VERIFIER_SECRET` and the existing Keycloak service-account settings
   configured. Setting the internal token without these dependencies prevents
   startup. Omitting the internal token leaves internal routes unregistered.
4. OTP requests intentionally run in **store-only mode**. No SMS sender is
   required or invoked, even if one is injected. Only the HMAC verifier is stored;
   the plaintext code is not returned or delivered. Local code logging is optional
   as described below.

In Docker Desktop, the Java SPI can use
`HOPON_IDENTITY_URL=http://host.docker.internal:8081` when Go runs on the host.
This URL is Java-side configuration, not a Go setting. For two containers use a
shared private network and the Go service hostname. Restrict `/internal/` at the
network layer and use TLS outside local development. A shared header credential
does not make a publicly exposed endpoint private.

All requests require:

```text
X-HopOn-Internal-Token: <server-only shared credential>
Content-Type: application/json
```

Each body must be one JSON object (at most 16 KiB), with no unknown fields.
Only `client_id=hopon-passenger-app` is accepted. The header credential is checked
before handlers run; missing/wrong/duplicate/combined credentials return 401.
Responses use `Cache-Control: no-store` and `Pragma: no-cache`.

## Request OTP

`POST /internal/auth/otp/request`

```json
{"phone_number":"+94771234567","client_id":"hopon-passenger-app"}
```

Calls the existing RequestOTP use case (six digits, five-minute expiry, three
failed attempts) and stores the verification session. Returns 200 with only
`otp_session_id` and `expires_in`, never the code or verifier. This confirms
database storage, not SMS delivery. No sending or delivery-dependent invalidation
is performed. Without delivery, a real user cannot obtain the generated code;
the integration tests capture generation internally to test verification.

No request throttling, resend cooldown or cross-challenge supersession exists
yet. These are separate work and must be added before enabling a real sender
for untrusted user traffic; internal authentication alone is not abuse control.

## Logs

Driver requests now use the same OTP endpoints with `client_id=hopon-driver-app`
and client-bound driver OTP/proof purposes. Driver registration is
`POST /internal/auth/driver/register`. Passenger payloads and behavior remain
unchanged. See [driver flow and review APIs](DRIVER_FLOW.md).

Every endpoint logs request start/completion with a generated request ID, method,
path, HTTP status, duration and response size. The ID is also returned in
`X-Request-ID`. Rejected requests use WARN and server failures use ERROR.
Operation errors record safe classifications and upstream HTTP status when
available, without raw dependency messages, request bodies, query strings,
authorization headers or registration proofs.

OTP requests log `OTP generated and stored` with session ID, expiration, attempt
limit and `sms_sent=false`. Set `OTP_LOG_CODES=true` in the local environment to
include the generated `otp_code` in that event. This is enabled in the current
local `.env` at your request; the default and `.env.example` are false. Disable
it outside local testing. Codes are still not stored in plaintext or returned
through HTTP. Restart the service after changing the setting.

## Verify OTP

`POST /internal/auth/otp/verify`

```json
{"otp_session_id":"<UUID>","otp_code":"123456","client_id":"hopon-passenger-app"}
```

Uses the existing **one-time** `VerifyOTP.Execute`, not `VerifyRegistration`'s
public registration-resume method. Failed comparisons persist their counters
even though the HTTP result is 401. Exhaustion returns 429.

On success, an outer transaction coordinates OTP consumption, account resolution
and (if needed) proof insertion:

- Active local user + active passenger + enabled linked Keycloak identity:
  idempotently ensure PASSENGER, commit, return
  `{"status":"EXISTING","keycloak_user_id":"..."}`.
- No local user, or an eligible user without a passenger profile: issue a proof,
  commit, return `{"status":"NEW","registration_proof":"..."}`.
- Suspended/deactivated user or passenger, or disabled/missing linked Keycloak
  identity: 403. Unexpected dependency/lookup failures: 503.

On lookup/proof failure, successful OTP consumption rolls back so the legitimate
caller can retry. Failed-code counters deliberately commit instead of rolling
back. A consumed OTP cannot mint another proof or repeat an EXISTING login
resolution through this internal endpoint. If a successful response is lost,
the caller must obtain/verify a new OTP.

## Register passenger

`POST /internal/auth/passenger/register`

```json
{
  "registration_proof":"<opaque proof>",
  "first_name":"First",
  "last_name":"Passenger",
  "email":"optional@example.com",
  "client_id":"hopon-passenger-app"
}
```

Validates profile input before touching the proof. The repository hashes the
proof, claims its record, checks purpose/client/expiry/consumption and reconstructs
the trusted identity from stored OTP session ID, phone and verification time.
Proof expiry is the authorization deadline; the OTP is not verified again and
may expire after the proof was issued. Account eligibility is rechecked at
redemption, since it may have changed since verification.

Calls the existing idempotent passenger registration use case, preserving its
durable opaque provisioning username, per-phone lock, atomic user/profile writes
and PASSENGER role assignment. Success consumes the proof and returns
`{"keycloak_user_id":"..."}`. A callback/provisioning failure releases the claim
without consuming the proof, allowing a retry while it is still valid. Once consumed, a proof
cannot be reused; a lost successful response requires a new OTP verification.

## Proof storage and transaction limits

Proofs are random 32-byte opaque secrets encoded as 43-character base64url strings.
They contain no OTP, phone number or identity claims. PostgreSQL stores only their
SHA-256 hash, linked OTP session (unique), phone, client, verification timestamp,
two-minute expiry and consumption time. At most one proof is issued per OTP
session. The phone and trusted identity metadata remain server-side.

Apply migration `000011_registration_proof_claims.up.sql` before deploying this
version. Proof redemption uses short autocommit statements to claim and consume
the proof. It holds no transaction or pooled connection during provisioning or
Keycloak calls. Concurrent requests wait for the claim owner; only that owner can
finalize. Claims expire after 45 seconds to recover from process crashes, while
the repository limits callbacks to 30 seconds and HTTP requests to 20 seconds.
The proof's original expiry remains the authorization deadline.

If finalization commits but its response is lost, the repository checks the same
claim's consumption and returns the already-provisioned identity without repeating
the callback. Callback/finalization failures release an unconsumed claim using a
separate cleanup context. A process crash or unavailable database may delay a
retry until the claim expires. OTP request/verification use 15-second timeouts.
The pool still requires at least two connections for OTP verification/account
resolution. Failure logs include a fixed `stage` and PostgreSQL `sqlstate` when
available; raw dependency messages, credentials, proofs and personal data are not logged.
Keycloak operations and PostgreSQL cannot commit atomically; existing stable
provisioning and retry behavior remain necessary. Expired-proof cleanup and a
high-throughput provisioning state machine are not implemented.

## Java SPI boundary

The Java authenticator must retain the challenge/proof in its own authentication
session, associate only the returned Keycloak user with that session, and complete
Authorization Code + PKCE through Keycloak. The current APIs bind proofs to the
passenger client, not to a particular Keycloak authentication-session ID. The
SPI must prevent login swapping, cross-session proof substitution and ticket
replay; never trust mobile-supplied Keycloak IDs or verification assertions.
This implementation is not a completed or tested mobile OIDC login flow.

## Tests

```powershell
go test -short ./...
$env:POSTGRES_INTEGRATION = "1"
go test ./tests/integration -run '^TestInternalAuthProofIntegration$' -v -count=1
```

Integration tests apply migrations to a random disposable schema, use separate
connections to exercise real row locks, and drop the schema at cleanup. They use
an internal test generator and fake Keycloak provider, with an SMS spy that must
never be called. They never create live Keycloak accounts. Tests cover
attempt persistence, NEW/EXISTING resolution, disabled/suspended accounts, atomic
proof issuance, provisioning retry, store-only requests with/without a sender, expiry and
concurrent single-use redemption, finalization recovery, and provisioning without
holding the proof transaction open.
