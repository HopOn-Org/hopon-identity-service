package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hopon-identity-service/internal/domain"
)

func testClient(t *testing.T, handler http.HandlerFunc) *AdminClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewAdminClient(Config{BaseURL: server.URL, ClientSecret: "server-secret", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func writeToken(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"access_token":"service-token","token_type":"Bearer","expires_in":300}`))
}

func TestGetAccessTokenCachesAndRefreshes(t *testing.T) {
	var calls atomic.Int32
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/realms/hopon/protocol/openid-connect/token" {
			t.Error("unexpected token endpoint")
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != serviceAccountClientID || r.Form.Get("client_secret") != "server-secret" {
			t.Error("incorrect service-account credentials")
		}
		writeToken(w)
	})
	var workers sync.WaitGroup
	for i := 0; i < 10; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			token, err := client.GetAccessToken(context.Background())
			if err != nil || token != "service-token" {
				t.Error("token acquisition failed")
			}
		}()
	}
	workers.Wait()
	if calls.Load() != 1 {
		t.Fatalf("got %d token requests, want 1", calls.Load())
	}
	client.mu.Lock()
	client.tokenExpires = time.Now().Add(-time.Second)
	client.mu.Unlock()
	if _, err := client.GetAccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("expired cached token was not refreshed")
	}
}

func TestAdminOperations(t *testing.T) {
	var username string
	var mappings, disabled int
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realms/hopon/protocol/openid-connect/token" {
			writeToken(w)
			return
		}
		if r.Header.Get("Authorization") != "Bearer service-token" {
			t.Error("missing admin bearer token")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /admin/realms/hopon/users":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			username, _ = body["username"].(string)
			if !regexp.MustCompile(`^hopon_[0-9a-f]{32}$`).MatchString(username) || body["enabled"] != true || len(body) != 2 {
				t.Error("create must contain only an opaque username and enabled flag")
			}
			w.Header().Set("Location", "/admin/realms/hopon/users/user-123")
			w.WriteHeader(http.StatusCreated)
		case "GET /admin/realms/hopon/users/user-123":
			_ = json.NewEncoder(w).Encode(domain.Identity{ID: "user-123", Username: username, Enabled: true})
		case "GET /admin/realms/hopon/roles/PASSENGER", "GET /admin/realms/hopon/roles/DRIVER":
			role := strings.TrimPrefix(r.URL.Path, "/admin/realms/hopon/roles/")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "role-" + role, "name": role})
		case "POST /admin/realms/hopon/users/user-123/role-mappings/realm":
			var roles []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&roles); err != nil {
				t.Error(err)
			}
			if len(roles) != 1 || (roles[0].Name != "PASSENGER" && roles[0].Name != "DRIVER") || roles[0].ID != "role-"+roles[0].Name {
				t.Error("incorrect realm role mapping")
			}
			mappings++
			w.WriteHeader(http.StatusNoContent)
		case "PUT /admin/realms/hopon/users/user-123":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if len(body) != 1 || body["enabled"] != false {
				t.Error("disable must update only enabled")
			}
			disabled++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected admin request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	created, err := client.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "user-123" || created.Username != username || !created.Enabled {
		t.Fatal("incorrect created identity")
	}
	found, err := client.GetUserByID(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found != created {
		t.Fatal("identity username changed")
	}
	for _, role := range []domain.IdentityRole{domain.IdentityRolePassenger, domain.IdentityRoleDriver} {
		if err := client.AssignRealmRole(ctx, created.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.DisableUser(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if mappings != 2 || disabled != 1 {
		t.Fatal("missing admin operations")
	}
}

func TestRejectsUnsafeRolesAndIDsWithoutHTTP(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("rejected input must not trigger HTTP") })
	ctx := context.Background()
	for _, role := range []domain.IdentityRole{"ADMIN", "admin", "", "PASSENGER,ADMIN"} {
		if err := client.AssignRealmRole(ctx, "user-123", role); err == nil {
			t.Errorf("accepted role %q", role)
		}
	}
	for _, id := range []string{"", "..", "../roles", "user/id", "user?query"} {
		if _, err := client.GetUserByID(ctx, id); err == nil {
			t.Error("accepted invalid ID")
		}
		if err := client.DisableUser(ctx, id); err == nil {
			t.Error("accepted invalid ID")
		}
		if err := client.AssignRealmRole(ctx, id, domain.IdentityRolePassenger); err == nil {
			t.Error("accepted invalid ID")
		}
	}
}

func TestAdminErrorsDoNotExposeSecrets(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/token") {
					writeToken(w)
					return
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte("server-secret service-token private profile"))
			})
			_, err := client.GetUserByID(context.Background(), "user-123")
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
				t.Fatalf("expected typed HTTP error, got %v", err)
			}
			if strings.Contains(err.Error(), "server-secret") || strings.Contains(err.Error(), "service-token") || strings.Contains(err.Error(), "private profile") {
				t.Fatal("error leaked credentials or response body")
			}
		})
	}
}

func TestTokenErrorsAndMalformedResponses(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"unauthorized", "server-secret", 401},
		{"invalid JSON", "not json", 200},
		{"missing token", `{"token_type":"Bearer","expires_in":300}`, 200},
		{"invalid expiration", `{"access_token":"token","token_type":"Bearer","expires_in":0}`, 200},
		{"wrong token type", `{"access_token":"token","token_type":"Basic","expires_in":300}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			if _, err := client.GetAccessToken(context.Background()); err == nil || strings.Contains(err.Error(), "server-secret") {
				t.Fatal("expected safe token error")
			}
		})
	}
}

func TestRejectsRedirects(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if _, err := client.GetAccessToken(context.Background()); err == nil {
		t.Fatal("accepted token redirect")
	}
	if forwarded.Load() != 0 {
		t.Fatal("service credentials followed redirect")
	}
}

func TestCreateUserRejectsMissingLocation(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			writeToken(w)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	if _, err := client.CreateUser(context.Background()); err == nil {
		t.Fatal("accepted create without user ID")
	}
}

func TestCanceledRequest(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled request reached server") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.GetAccessToken(ctx); err == nil {
		t.Fatal("accepted canceled request")
	}
}
