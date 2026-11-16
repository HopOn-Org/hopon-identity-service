package keycloak

import (
	"context"
	"encoding/json"
	"hopon-identity-service/internal/domain"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestEnsureUserRecoversLostCreateResponse(t *testing.T) {
	const username = "hopon_0123456789abcdef0123456789abcdef"
	var mu sync.Mutex
	var identity *domain.Identity
	creates := 0
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/token") {
			writeToken(w)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("username") != username || r.URL.Query().Get("exact") != "true" {
				t.Error("lookup must be exact")
			}
			matches := []domain.Identity{}
			if identity != nil {
				matches = append(matches, *identity)
			}
			_ = json.NewEncoder(w).Encode(matches)
		case http.MethodPost:
			var body struct {
				Username string `json:"username"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Username != username {
				t.Error("creation changed stable username")
			}
			creates++
			identity = &domain.Identity{ID: "id-123", Username: username, Enabled: true}
			// Keycloak persisted the user, but a proxy lost the successful response.
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	for i := 0; i < 2; i++ {
		found, err := client.EnsureUser(context.Background(), username)
		if err != nil || found.ID != "id-123" {
			t.Fatalf("ensure: %v", err)
		}
	}
	if creates != 1 {
		t.Fatal("retry duplicated identity")
	}
	if _, err := client.EnsureUser(context.Background(), "mobile-app-username"); err == nil {
		t.Fatal("accepted arbitrary username")
	}
}
