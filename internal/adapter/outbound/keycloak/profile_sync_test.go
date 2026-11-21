package keycloak

import (
	"context"
	"encoding/json"
	"hopon-identity-service/internal/domain"
	"net/http"
	"testing"
)

func TestSyncPassengerProfileUsesStoredDetailsAndDoesNotBypassAccountPolicies(t *testing.T) {
	for _, hasEmail := range []bool{false, true} {
		t.Run(map[bool]string{false: "optional-email", true: "with-email"}[hasEmail], func(t *testing.T) {
			updates := 0
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/realms/hopon/protocol/openid-connect/token" {
					writeToken(w)
					return
				}
				if r.Method != http.MethodPut || r.URL.Path != "/admin/realms/hopon/users/user-id" {
					t.Fatal("unexpected endpoint")
				}
				var body map[string]interface{}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				expectedEmail := ""
				if hasEmail {
					expectedEmail = "passenger@example.com"
				}
				if len(body) != 3 || body["firstName"] != "First" || body["lastName"] != "Last" || body["email"] != expectedEmail {
					t.Fatalf("unexpected profile payload: %v", body)
				}
				updates++
				w.WriteHeader(http.StatusNoContent)
			})
			account := domain.User{KeycloakUserID: "user-id", FirstName: " First ", LastName: "Last"}
			email := "passenger@example.com"
			if hasEmail {
				account.Email = &email
			}
			if err := client.SyncPassengerProfile(context.Background(), account); err != nil {
				t.Fatal(err)
			}
			if updates != 1 {
				t.Fatal("profile not synchronized")
			}
		})
	}
}
