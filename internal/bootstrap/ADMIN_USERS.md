# Admin users

| Method | Endpoint | Realm roles allowed |
| --- | --- | --- |
| GET | `/api/v1/admin/users?limit=50&offset=0` | ADMIN, SUPER_ADMIN |
| POST | `/api/v1/admin/users` | SUPER_ADMIN |
| PUT | `/api/v1/admin/users/{keycloak_user_id}` | SUPER_ADMIN |

All calls require a bearer access token with audience `hopon-identity-api`.
These routes also check the caller's current enabled state and effective realm
roles in Keycloak, so suspended callers and callers whose roles were removed
cannot continue to use these routes with older access tokens.

## Configuration

Create realm roles `ADMIN` and `SUPER_ADMIN` in Keycloak. Assign `SUPER_ADMIN`
to the initial trusted operator through Keycloak; these endpoints cannot grant
it. After changing the role, obtain a fresh access token containing it.

Configure `KEYCLOAK_BASE_URL`, `KEYCLOAK_REALM`, `KEYCLOAK_CLIENT_SECRET`,
`KEYCLOAK_ISSUER` and `KEYCLOAK_JWKS_URL` for the deployment. The existing
`hopon-identity-service-account` service account must be allowed to view users,
read realm roles, manage users and assign the ADMIN realm role. Configure these
permissions in Keycloak for the deployed version. Missing service-account
configuration returns 503; upstream permission/configuration failures return 500.
No new database migrations are needed.

## Requests

Replace the token placeholders with fresh tokens. These examples use Bash curl
syntax; on Windows PowerShell use `curl.exe` and its shell quoting conventions.

```bash
BASE_URL='https://hopon-identity-service-183823945736.asia-south1.run.app'

curl "$BASE_URL/api/v1/admin/users?limit=50&offset=0" \
  -H 'Authorization: Bearer ADMIN_OR_SUPER_ADMIN_ACCESS_TOKEN'

curl -X POST "$BASE_URL/api/v1/admin/users" \
  -H 'Authorization: Bearer SUPER_ADMIN_ACCESS_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"username":"newadmin","password":"REPLACE_WITH_PASSWORD","first_name":"New","last_name":"Admin","email":"newadmin@example.com"}'

curl -X PUT "$BASE_URL/api/v1/admin/users/KEYCLOAK_USER_ID" \
  -H 'Authorization: Bearer SUPER_ADMIN_ACCESS_TOKEN' \
  -H 'Content-Type: application/json' \
  -d '{"first_name":"Updated","last_name":"Admin","status":"SUSPENDED"}'
```

GET returns an array of Keycloak ADMIN role members, including existing admins
without local profiles. Pagination defaults to 50, maximum 100; request further
pages using `offset`. Pure SUPER_ADMIN users are not separately listed. Members
who also have SUPER_ADMIN may appear, but cannot be edited by these endpoints.

POST returns 201 and creates an enabled ADMIN identity and linked PostgreSQL
profile. Username, password, first name, last name and valid email are required;
Keycloak's configured password policy also applies. Passwords go only to Keycloak
and are never returned or stored in the application database. The account is
initially disabled until role assignment and local profile creation succeed.
Failures trigger deletion of the newly created Keycloak identity and any local
profile inserted by that request. A timed-out upstream create or failed cleanup may require operator
reconciliation before retrying a conflicting username.

PUT returns 200. All three fields are required. Status accepts `ACTIVE` or
`SUSPENDED`; suspension disables Keycloak login. Editing cannot change username,
password, email or role. Non-admin targets return 404; SUPER_ADMIN targets return
403. Existing local profile fields such as phone, email and photo are preserved.
An existing Keycloak admin without a local profile gets one on successful edit.
Soft-deleted local users are not restored.

Keycloak and PostgreSQL updates are separate operations. A failed edit can leave
them temporarily out of sync; retry the same PUT after resolving the outage.
Existing routes outside this admin-user API continue to use their existing JWT
checks; already-issued tokens can remain valid on those routes until expiry.

Responses contain `keycloak_user_id`, `username`, `first_name`, `last_name`,
`email` and `status`. Common errors: 400 invalid input/unknown fields or Keycloak
validation failure, 401 missing/invalid token, 403 insufficient role or disabled
caller, 404 missing target, 409 duplicate username/email, 500 dependency failure.

Keycloak integration follows the [Admin REST API](https://www.keycloak.org/docs-api/latest/rest-api/).

## Application flow

The router calls explicit `AdminUsersHandler.List`, `Create` and `Update` methods.
The handler depends on separate `ListUsers`, `CreateUser`, `UpdateUser` and
`Authorize` use cases, each exposing `Execute` like the existing user use cases.
Create and update depend on repository interfaces implemented by PostgreSQL's
`AdminUserRepository`. Create inserts a row in `users`; update persists names and
status and links legacy admins when necessary. There is no separate admins table.
The Keycloak adapter owns admin role membership and credentials; listing queries
that adapter so existing admins created in Keycloak remain visible.
