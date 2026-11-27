package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/admin"
	"net/http"
	"strings"
	"testing"
)

func TestAdminUserCreationAndRoleFailureCleanup(t *testing.T) {
	for _, fail := range []bool{false, true} {
		deleted := false
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "openid-connect/token") {
				writeToken(w)
				return
			}
			switch r.Method + " " + r.URL.Path {
			case "POST /admin/realms/hopon/users":
				var body struct {
					Enabled     bool   `json:"enabled"`
					Username    string `json:"username"`
					Credentials []struct {
						Type  string `json:"type"`
						Value string `json:"value"`
					} `json:"credentials"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Enabled || body.Username != "newadmin" || len(body.Credentials) != 1 || body.Credentials[0].Type != "password" || body.Credentials[0].Value != "test-password" {
					t.Error("incorrect creation payload")
				}
				w.Header().Set("Location", "/admin/realms/hopon/users/new-id")
				w.WriteHeader(201)
			case "GET /admin/realms/hopon/roles/ADMIN":
				_, _ = w.Write([]byte(`{"id":"admin-role","name":"ADMIN"}`))
			case "POST /admin/realms/hopon/users/new-id/role-mappings/realm":
				var roles []struct {
					Name string `json:"name"`
				}
				_ = json.NewDecoder(r.Body).Decode(&roles)
				if len(roles) != 1 || roles[0].Name != "ADMIN" {
					t.Error("wrong role assignment")
				}
				if fail {
					w.WriteHeader(403)
				} else {
					w.WriteHeader(204)
				}
			case "DELETE /admin/realms/hopon/users/new-id":
				deleted = true
				w.WriteHeader(204)
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(500)
			}
		})
		u, err := client.CreateAdmin(context.Background(), admin.CreateInput{Username: "newadmin", Password: "test-password"})
		if fail {
			if err == nil || !deleted {
				t.Fatal("failed provisioning not cleaned up")
			}
		} else if err != nil || deleted || u.Status != domain.UserStatusSuspended {
			t.Fatalf("account=%+v error=%v", u, err)
		}
	}
}
func TestAdminAuthorizationUsesLiveRolesAndEnabledState(t *testing.T) {
	for _, tc := range []struct {
		role                    string
		enabled, write, allowed bool
	}{
		{"ADMIN", true, false, true}, {"ADMIN", true, true, false}, {"SUPER_ADMIN", true, true, true}, {"SUPER_ADMIN", false, true, false}, {"PASSENGER", true, false, false},
	} {
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "openid-connect/token") {
				writeToken(w)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/composite") {
				_ = json.NewEncoder(w).Encode([]map[string]string{{"name": tc.role}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "actor", "username": "actor", "enabled": tc.enabled})
		})
		err := client.AuthorizeAdmin(context.Background(), "actor", tc.write)
		if tc.allowed && err != nil || !tc.allowed && !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("case=%+v error=%v", tc, err)
		}
	}
}
func TestGetAdminRejectsNonAdminAndSuperAdminTargets(t *testing.T) {
	for _, role := range []string{"PASSENGER", "SUPER_ADMIN"} {
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "openid-connect/token") {
				writeToken(w)
				return
			}
			if !strings.HasSuffix(r.URL.Path, "/composite") {
				t.Error("unexpected profile lookup")
			}
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": role}})
		})
		_, err := client.GetAdmin(context.Background(), "target")
		expected := domain.ErrNotFound
		if role == "SUPER_ADMIN" {
			expected = domain.ErrForbidden
		}
		if !errors.Is(err, expected) {
			t.Fatal(err)
		}
	}
}
func TestListAdminsPaginationAndStatus(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "openid-connect/token") {
			writeToken(w)
			return
		}
		if r.URL.Path != "/admin/realms/hopon/roles/ADMIN/users" || r.URL.Query().Get("first") != "10" || r.URL.Query().Get("max") != "20" {
			t.Error("wrong list request")
		}
		_, _ = w.Write([]byte(`[{"id":"a","username":"admin","enabled":true},{"id":"b","enabled":false}]`))
	})
	values, err := client.ListAdmins(context.Background(), 20, 10)
	if err != nil || len(values) != 2 || values[0].Status != "ACTIVE" || values[1].Status != "SUSPENDED" {
		t.Fatalf("values=%+v error=%v", values, err)
	}
}
