# Driver registration, login and onboarding

Apply migration 12 with `go run ./cmd/migrate up`, then restart the API. Migration
12 adds driver OTP/client binding, submission timestamps, vehicle review metadata,
document rejection reasons and one current document per type. If legacy driver
documents contain duplicate owner/type pairs, reconcile them before migrating;
the migration fails instead of silently discarding evidence.

The backend assigns DRIVER at registration for onboarding access. This role does
not authorize going online or accepting rides. Pending, rejected, expired and
driver-profile-suspended drivers can authenticate and inspect their application.
A suspended/deactivated **user account**, or disabled Keycloak identity, cannot
log in. Suspended driver profiles cannot modify onboarding data; an admin must
review their restriction first.

## Deployment configuration

- Keep the existing Keycloak service-account, OTP and internal-token configuration.
- Configure the driver mobile OIDC client `hopon-driver-app` in Keycloak, with
  Authorization Code + PKCE and the identity API audience `hopon-identity-api`.
  The server-side OTP SPI must pass this client ID to the internal endpoints,
  retain the OTP/proof in its authentication session and complete Keycloak login.
  No password/direct-grant login or token issuance is added to this Go API.
- Keycloak needs the DRIVER realm role. Reviewers need the ADMIN realm role and
  an active local `users` row linked to their Keycloak identity. No API grants
  ADMIN, and reviewers cannot approve/reject/suspend their own application.
- Document uploads use ADC and a **private** GCS bucket. Optionally set
  `GCS_DOCUMENT_BUCKET_NAME` for a separate private evidence bucket. Otherwise
  the existing `GCS_BUCKET_NAME` is reused; it must remain private. Never make
  the evidence bucket public to display profile photos. The runtime identity
  needs object create/read/delete permissions. This implementation changes no
  bucket IAM policies, and creates no GCP accounts or resources.
- The existing SMS delivery limitation remains: OTPs are stored, not sent.
  Code logging follows `OTP_LOG_CODES`; never enable it in production.

## OTP registration and login

Only trusted server-side callers can use these endpoints. Send
`X-HopOn-Internal-Token: <server-secret>` and `Content-Type: application/json`.
Never put the shared token or registration proof in mobile-controlled state.

`POST /internal/auth/otp/request`:

```json
{"phone_number":"+94771234567","client_id":"hopon-driver-app"}
```

Returns `{"otp_session_id":"<uuid>","expires_in":300}` (remaining seconds may
be slightly lower). Challenges last five minutes and allow three failed codes.
Driver OTPs have a different HMAC purpose from passenger OTPs.

`POST /internal/auth/otp/verify`:

```json
{"otp_session_id":"<uuid>","otp_code":"123456","client_id":"hopon-driver-app"}
```

- Existing driver, in any onboarding/review state:
  `{"status":"EXISTING","keycloak_user_id":"<uuid>"}`.
- New driver or an existing passenger without a driver profile:
  `{"status":"NEW","registration_proof":"<opaque-proof>"}`.

`POST /internal/auth/driver/register`:

```json
{
  "registration_proof":"<opaque-proof>",
  "first_name":"First",
  "last_name":"Driver",
  "email":"optional@example.com",
  "client_id":"hopon-driver-app"
}
```

Returns `{"keycloak_user_id":"<uuid>"}`. Proofs expire after two minutes and
are single-use, with the same claim/retry protections as passenger registration.
Driver and passenger proofs cannot be exchanged. Shared verified-phone accounts
reuse the same Keycloak ID and `users` row. Existing names/email and passenger
profiles are preserved. Driver-only registration does not create a passenger
profile. A driver profile is created with PENDING status and no submission yet.

The SPI completes token issuance through Keycloak, then the app fetches the
onboarding state from the following authenticated APIs.

## Driver APIs

Send `Authorization: Bearer <access_token>`. Every operation is scoped to the
authenticated user's driver profile; clients cannot supply a user ID, reviewer,
verification status or object storage key. Successful mutations return HTTP 200
with the full current application, including driver/document/vehicle statuses,
review reasons, `onboarding_status` and `eligibility`.

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/v1/drivers/me` | Profile, documents, vehicles and review state |
| PUT | `/api/v1/drivers/me/license` | Save/renew licence details |
| POST | `/api/v1/drivers/me/documents` | Upload/replace driver evidence |
| POST | `/api/v1/drivers/me/vehicles` | Register vehicle (maximum 10) |
| PUT | `/api/v1/drivers/me/vehicles/{vehicle_id}` | Update vehicle details |
| POST | `/api/v1/drivers/me/vehicles/{vehicle_id}/documents` | Upload/replace vehicle evidence |
| POST | `/api/v1/drivers/me/submit` | Submit/resubmit for review; no body |
| GET | `/api/v1/drivers/me/eligibility?vehicle_id={uuid}` | Current ride eligibility; vehicle filter optional |
| GET | `/api/v1/drivers/me/documents/{document_id}/content` | Download own evidence |
| GET | `/api/v1/drivers/me/vehicles/{vehicle_id}/documents/{document_id}/content` | Download own vehicle evidence |

Licence body (both fields required):

```json
{"license_number":"LIC123456","license_expiry":"2030-12-31"}
```

Vehicle body (year and colour optional):

```json
{
  "registration_number":"CAB-1234",
  "vehicle_type":"CAR",
  "make":"Toyota",
  "model":"Aqua",
  "manufacture_year":2020,
  "color":"Blue"
}
```

Types: CAR, TUK_TUK, MOTORBIKE, VAN. Registration numbers are normalized to
uppercase without spaces/hyphens and are globally unique. Licence numbers are
limited to 50 characters; make/model to 100; colour to 50. Manufacture year must
be between 1900 and next year. All dates are `YYYY-MM-DD`, valid through the end
of that UTC calendar date.

Document uploads use `multipart/form-data`, with exactly one file named
`document`, a `document_type` field and optional `expires_at` date:

```sh
curl -X POST http://localhost:8081/api/v1/drivers/me/documents \
  -H "Authorization: Bearer <access_token>" \
  -F "document_type=DRIVING_LICENSE" \
  -F "expires_at=2030-12-31" \
  -F "document=@licence.pdf"
```

Driver types: DRIVING_LICENSE and NATIONAL_ID (both required by the default app
policy). Vehicle types: REGISTRATION_CERTIFICATE and INSURANCE_CERTIFICATE
(required), and PERMIT (optional). These are application defaults, not a statement
of jurisdiction-specific transport requirements. Licence and insurance evidence
require an expiry date. Licence evidence expiry must match the driver profile.
National ID, registration and permit may omit expiry; supplied expiries must be
valid. PDFs and JPEG/PNG are accepted up to 10 MiB; images are decoded/re-encoded
and limited to 4096x4096. PDFs need their format header and end marker. Files are
stored privately under generated object keys, never client filenames.

Only metadata is returned: document ID/type, review status/reason and dates. No
document storage key or public URL is exposed. Owner/admin content endpoints use
the service's GCS credentials and return downloads with no-store and nosniff.

Initial onboarding is INCOMPLETE (PENDING in the database with `submitted_at`
null). Submit requires a valid licence, required current driver evidence, and at
least one complete vehicle. Unchanged rejected evidence cannot be resubmitted.
Successful submission sets PENDING and records `submitted_at`. Updating licence
details or driver evidence invalidates driver approval and requires resubmission.
Changing vehicle details/evidence invalidates that vehicle's approval, without
blocking other approved vehicles. Replacing an object deletes the previous one
only after the database commit; uncertain outcomes retain it for reconciliation.

## Admin review

All routes below additionally require a verified ADMIN realm role and active
local account. Reviewer IDs come from authentication, never request bodies.

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/v1/admin/drivers?status=PENDING&limit=20&offset=0` | Submitted application queue (maximum limit 100) |
| GET | `/api/v1/admin/drivers/{driver_id}` | Inspect full application |
| POST | `/api/v1/admin/drivers/{driver_id}/review` | Approve, reject or suspend driver |
| POST | `/api/v1/admin/drivers/{driver_id}/documents/{document_id}/review` | Review driver evidence |
| POST | `/api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/review` | Review vehicle |
| POST | `/api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/documents/{document_id}/review` | Review vehicle evidence |
| GET | `/api/v1/admin/drivers/{driver_id}/documents/{document_id}/content` | Download driver evidence |
| GET | `/api/v1/admin/drivers/{driver_id}/vehicles/{vehicle_id}/documents/{document_id}/content` | Download vehicle evidence |

Review body:

```json
{"status":"REJECTED","reason":"Licence image is unreadable"}
```

Statuses are APPROVED, REJECTED or SUSPENDED; a reason is required for rejection
and suspension (maximum 2000 characters). Approve evidence first, then vehicle,
then driver. Vehicle approval requires approved, unexpired required evidence.
Driver approval requires a submitted application, valid licence, approved valid
driver evidence and at least one approved vehicle with valid required evidence.
Rejection/suspension cannot be cleared by a client-provided status. Review and
status changes are committed with append-only audit records containing status
metadata and reasons, not document contents, object keys or personal field values.

## Ride-service authorization

`GET /internal/drivers/{driver_id}/eligibility?vehicle_id={uuid}` is protected by
the internal token. Specify the vehicle when authorizing a particular ride.

```json
{
  "can_accept_rides":false,
  "reasons":["DRIVER_NOT_APPROVED"],
  "eligible_vehicle_ids":[]
}
```

Eligibility is computed from current database state on each request, independent
of DRIVER claims cached in tokens. Expired licence/documents, suspended users,
unapproved drivers and invalid/unapproved vehicles fail immediately. No scheduler
is needed for expiry enforcement. An approved driver's `onboarding_status` becomes
EXPIRED when required driver evidence/licence expires, even if the stored review
status remains APPROVED. The original documents and review history are retained.

This identity service does not dispatch rides or own online availability. The
ride service must call this trusted endpoint before going online/accepting a ride
and deny the operation on false eligibility **or any endpoint error**. Client/UI
checks alone are not authorization. Token issuance likewise remains in Keycloak.

## Errors and validation

400 invalid fields/dates, 401 authentication/proof/OTP failures, 403 forbidden or
suspended account/mutation, 404 missing/other-owner records, 409 incomplete
application or conflicting registration, 413 oversized document, 429 exhausted
OTP attempts, and 503 dependency/storage failure. Driver registration failures
retain safe proof-retry behavior. All profile responses are no-store.

Tests use a disposable PostgreSQL schema and fake Keycloak/GCS, never live
accounts or actual documents:

```sh
go test -short ./...
# Configure a disposable PostgreSQL database and set POSTGRES_INTEGRATION=1:
go test ./tests/integration -run TestDriverRegistrationOnboardingReviewAndLogin -count=1
```

## Admin vehicle type catalog

Both ADMIN and SUPER_ADMIN can access:

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/v1/admin/vehicle-types` | List all types ordered by ID |
| POST | `/api/v1/admin/vehicle-types` | Create a type (201) |
| PUT | `/api/v1/admin/vehicle-types/{vehicle_type_id}` | Replace code and name (200) |

Create/update body: `{"code":"MINI_FLEX","name":"Mini Flex"}`.
Codes are normalized to uppercase and must start with a letter, followed by
letters, digits or underscores (maximum 30 characters). Names are required
(maximum 100 characters). Responses contain `id`, `code` and `name`; list returns
an array. Duplicate codes return 409, missing update IDs return 404, invalid
input returns 400. Updating a code also changes the code returned for driver
vehicles linked to that catalog ID. Driver registration accepts catalog codes;
unknown codes are rejected by the database relationship.

## Internal vehicle type validation

`POST /internal/vehicle-types/validate` requires `X-HopOn-Internal-Token` and
`Content-Type: application/json`. Send `{"vehicle_id":5,"vehicle_type":"MINI_FLEX"}`.
`vehicle_id` is the integer ID from the `vehicles` catalog; `vehicle_type` is its code. Codes are trimmed
and uppercased before lookup in `vehicles`. An ID and code matching the same catalog row return JSON `true`;
a mismatched pair, missing/nonpositive ID, or unknown/invalid code returns JSON `false` (200). Malformed requests
return 400, missing/invalid internal tokens return 401, and database failures
return 503 rather than reporting a type as invalid.

All `/api/v1/admin/drivers` endpoints accept either ADMIN or SUPER_ADMIN, including document downloads and reviews.

Admin driver listing without `status` (or with an empty status) returns all driver profiles across all statuses, including unsubmitted profiles. Pagination still applies (default limit 20, maximum 100). Explicit `status=PENDING` continues to return only submitted pending applications.

Each driver in the admin list includes `first_name` and `last_name` from the linked user record.

## App internal vehicle type list

`GET /internal/vehicle-types` returns `{"types":["TUK_TUK","CAR","MOTORBIKE","VAN"]}`
using catalog codes ordered by catalog ID. An empty catalog returns `{"types":[]}`.
Set a separate random `HOPON_APP_INTERNAL_TOKEN` and pass it using
`X-HopOn-App-Internal-Token`. The existing `HOPON_INTERNAL_TOKEN` does not authorize
this endpoint. Missing/unconfigured/invalid app authentication returns 401;
catalog availability failures return 503. No Bearer token is required.

## Admin registered vehicle list

`GET /api/v1/admin/vehicles` requires an ADMIN or SUPER_ADMIN Bearer token.
Returns `{"vehicles":[...],"limit":20,"offset":0}`. Each vehicle contains its ID,
registration number, make, model, manufacture year, color, type ID/code/name,
verification status and nested `driver` (`id`, `first_name`, `last_name`).
The driver's ID is a driver profile ID for the existing detail/review routes.
Omitting `status` returns all statuses; an explicit verification status filters
vehicles. Default limit is 20 (maximum 100); offset defaults to 0. Results are
ordered by creation time descending, then vehicle ID. An empty list is `[]`.
