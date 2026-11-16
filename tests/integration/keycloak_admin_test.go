package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"

	"hopon-identity-service/internal/adapter/outbound/keycloak"
	"hopon-identity-service/internal/domain"
)

// TestKeycloakAdminClient creates a real account and leaves it disabled.
// Opt in with KEYCLOAK_INTEGRATION=1 in the environment or repository .env.
func TestKeycloakAdminClient(t *testing.T) {
	if testing.Short() {
		t.Skip("live Keycloak test disabled in short mode")
	}
	// Go executes tests from their package directory, not the repository root.
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate integration test configuration")
	}
	values, envErr := godotenv.Read(filepath.Join(filepath.Dir(source), "..", "..", ".env"))
	setting := func(key string) string {
		if value, exists := os.LookupEnv(key); exists {
			return value
		}
		return values[key]
	}
	if setting("KEYCLOAK_INTEGRATION") != "1" {
		t.Skip("set KEYCLOAK_INTEGRATION=1 to run against a real Keycloak instance")
	}
	if envErr != nil && !os.IsNotExist(envErr) {
		// Parsing errors may contain the secret-bearing source line.
		t.Fatal("could not parse repository .env")
	}
	baseURL := strings.TrimRight(setting("KEYCLOAK_BASE_URL"), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	realm := setting("KEYCLOAK_REALM")
	if realm == "" {
		realm = "hopon"
	}
	client, err := keycloak.NewAdminClient(keycloak.Config{
		BaseURL: baseURL, Realm: realm, ClientSecret: setting("KEYCLOAK_CLIENT_SECRET"),
	})
	if err != nil {
		t.Fatalf("configure AdminClient: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	token, err := client.GetAccessToken(ctx)
	if err != nil {
		t.Fatalf("retrieve service-account token: %v", err)
	}
	if token == "" {
		t.Fatal("received an empty service-account token")
	}
	t.Log("service-account token retrieved (value withheld)")

	created, err := client.CreateUser(ctx)
	if err != nil {
		t.Fatalf("create test user: %v", err)
	}
	disabled := false
	t.Cleanup(func() {
		if disabled {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if err := client.DisableUser(cleanupCtx, created.ID); err != nil {
			t.Errorf("cleanup: disable test user %s manually; operation failed: %v", created.ID, err)
		}
	})
	t.Logf("created test user: ID=%s username=%s", created.ID, created.Username)
	if created.ID == "" || created.Username == "" {
		t.Fatal("created user must have an ID and opaque username")
	}
	if err := client.AssignRealmRole(ctx, created.ID, domain.IdentityRolePassenger); err != nil {
		t.Fatalf("assign PASSENGER: %v", err)
	}

	// Read back mappings independently: a successful POST alone does not prove
	// that Keycloak persisted the intended role.
	token, err = client.GetAccessToken(ctx)
	if err != nil {
		t.Fatalf("get token for role verification: %v", err)
	}
	endpoint := baseURL + "/admin/realms/" + url.PathEscape(realm) + "/users/" + url.PathEscape(created.ID) + "/role-mappings/realm"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal("could not construct role verification request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	verificationClient := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := verificationClient.Do(req)
	if err != nil {
		t.Fatal("role verification request failed")
	}
	var roles []struct {
		Name string `json:"name"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&roles)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("read realm roles: HTTP %d", res.StatusCode)
	}
	if decodeErr != nil {
		t.Fatal("invalid realm-role verification response")
	}
	foundPassenger := false
	for _, role := range roles {
		if role.Name == "PASSENGER" {
			foundPassenger = true
		}
	}
	if !foundPassenger {
		t.Fatal("PASSENGER role was not persisted")
	}
	t.Log("PASSENGER role assigned and verified")

	found, err := client.GetUserByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("retrieve test user: %v", err)
	}
	if found.ID != created.ID || found.Username != created.Username || !found.Enabled {
		t.Fatal("retrieved identity does not match the enabled test account")
	}
	t.Log("test user retrieved; ID, username, and enabled state verified")
	if err := client.DisableUser(ctx, created.ID); err != nil {
		t.Fatalf("disable test user: %v", err)
	}
	found, err = client.GetUserByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("retrieve disabled test user: %v", err)
	}
	if found.Enabled {
		t.Fatal("test account is still enabled")
	}
	disabled = true
	t.Logf("test account disabled and verified; retained ID=%s", created.ID)
}
