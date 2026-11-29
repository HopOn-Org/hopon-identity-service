package http

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/driver"
	"net/http/httptest"
	"strings"
	"testing"
)

type adminDriverStore struct {
	calls  int
	status domain.VerificationStatus
}

func (s *adminDriverStore) View(context.Context, string, string, bool) (driver.Application, error) {
	s.calls++
	return driver.Application{}, domain.ErrNotFound
}
func (s *adminDriverStore) Mutate(context.Context, string, string, bool, func(*driver.Application, string) error) (driver.Application, error) {
	s.calls++
	return driver.Application{}, domain.ErrNotFound
}
func (s *adminDriverStore) List(_ context.Context, _ string, status domain.VerificationStatus, _ int, _ int) ([]driver.ListedDriver, error) {
	s.calls++
	s.status = status
	return []driver.ListedDriver{{FirstName: "Nimal", LastName: "Perera"}}, nil
}
func TestAdminDriverRoleAccess(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	base := "/api/v1/admin/drivers/" + id
	routes := []struct{ method, path string }{
		{"GET", "/api/v1/admin/drivers"},
		{"GET", base},
		{"POST", base + "/review"},
		{"POST", base + "/documents/" + id + "/review"},
		{"POST", base + "/vehicles/" + id + "/review"},
		{"POST", base + "/vehicles/" + id + "/documents/" + id + "/review"},
		{"GET", base + "/documents/" + id + "/content"},
		{"GET", base + "/vehicles/" + id + "/documents/" + id + "/content"},
	}
	for _, role := range []string{"ADMIN", "SUPER_ADMIN", "DRIVER", "PASSENGER", "invalid", ""} {
		for _, route := range routes {
			t.Run(role+"/"+route.method+route.path, func(t *testing.T) {
				store := &adminDriverStore{}
				router := NewRouter(Dependencies{TokenValidator: adminValidator{}, Drivers: handler.NewDriverHandler(driver.NewService(store, nil))})
				req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"status":"APPROVED"}`))
				req.Header.Set("Content-Type", "application/json")
				if role != "" {
					req.Header.Set("Authorization", "Bearer "+role)
				}
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				if role == "ADMIN" || role == "SUPER_ADMIN" {
					want := 404
					if route.path == "/api/v1/admin/drivers" {
						want = 200
					}
					if store.calls != 1 || res.Code != want {
						t.Fatalf("role=%s status=%d calls=%d body=%s", role, res.Code, store.calls, res.Body.String())
					}
				} else {
					want := 403
					if role == "invalid" || role == "" {
						want = 401
					}
					if store.calls != 0 || res.Code != want {
						t.Fatalf("status=%d calls=%d", res.Code, store.calls)
					}
				}
			})
		}
	}
}

func TestAdminDriverStatusFilter(t *testing.T) {
	for _, tc := range []struct {
		query  string
		status domain.VerificationStatus
		want   int
	}{
		{"", "", 200}, {"?status=", "", 200},
		{"?status=PENDING", domain.VerificationPending, 200},
		{"?status=APPROVED", domain.VerificationApproved, 200},
		{"?status=REJECTED", domain.VerificationRejected, 200},
		{"?status=SUSPENDED", domain.VerificationSuspended, 200},
		{"?status=EXPIRED", domain.VerificationExpired, 200},
		{"?status=INVALID", "", 400}, {"?limit=101", "", 400},
	} {
		t.Run(tc.query, func(t *testing.T) {
			store := &adminDriverStore{}
			router := NewRouter(Dependencies{TokenValidator: adminValidator{}, Drivers: handler.NewDriverHandler(driver.NewService(store, nil))})
			req := httptest.NewRequest("GET", "/api/v1/admin/drivers"+tc.query, nil)
			req.Header.Set("Authorization", "Bearer SUPER_ADMIN")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if tc.want == 200 && (store.calls != 1 || store.status != tc.status) {
				t.Fatalf("calls=%d filter=%q", store.calls, store.status)
			}
			if tc.want == 200 && (!strings.Contains(res.Body.String(), `"first_name":"Nimal"`) || !strings.Contains(res.Body.String(), `"last_name":"Perera"`)) {
				t.Fatalf("missing driver names: %s", res.Body.String())
			}
			if tc.want == 400 && store.calls != 0 {
				t.Fatal("invalid filter reached database")
			}
		})
	}
}
