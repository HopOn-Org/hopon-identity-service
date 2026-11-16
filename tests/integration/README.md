# Live Keycloak test

Set these values in the repository `.env` or the server-side environment:

```dotenv
KEYCLOAK_BASE_URL=http://localhost:8080
KEYCLOAK_REALM=hopon
KEYCLOAK_CLIENT_SECRET=<existing service-account client secret>
KEYCLOAK_INTEGRATION=1
```

Run from the repository root:

```sh
go test ./tests/integration -run '^TestKeycloakAdminClient$' -v -count=1
```

The test loads the repository `.env` without modifying process environment;
existing environment variables take precedence. It verifies token acquisition,
user creation, PASSENGER assignment (including reading back the role mapping),
user retrieval, and disabling with a final state check. It registers cleanup
immediately after creation to disable the user if a subsequent step fails. Each
successful run retains one disabled account and logs its ID for manual removal.
Tokens and secrets are never printed.

`KEYCLOAK_INTEGRATION=1` also enables this test during `go test ./...`. Set it to
`0` or use `go test -short ./...` when you want to skip live operations.

If token acquisition succeeds but user creation returns 401, check the client's
Admin API scope configuration. Current Keycloak versions require the built-in
`kc-admin-api` client scope, which supplies the Admin REST API audience and scope.
In the `hopon` realm, open Clients > hopon-identity-service-account > Client
scopes and assign `kc-admin-api` as Default. Making it Optional requires an
explicit `scope=kc-admin-api` token request, which this adapter does not send.
See https://www.keycloak.org/docs/latest/server_admin/index.html#_admin_rest_api_access.

Under Service account roles, verify the necessary `realm-management` permissions
for user creation, lookup, update and realm-role lookup/mapping. A 403 generally
indicates insufficient admin permissions. Do not grant the HopOn application
ADMIN role to passenger or driver accounts. A new test run obtains a fresh token
after configuration changes; no client-secret change is required.
