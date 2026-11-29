package http

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/usecase/vehicle"
	"net/http/httptest"
	"strings"
	"testing"
)

type catalogStub struct{ calls int }

func (s *catalogStub) Exists(_ context.Context, id int, code string) (bool, error) {
	s.calls++
	return id == 1 && code == "MINI", nil
}

func (s *catalogStub) List(context.Context) ([]vehicle.CatalogEntry, error) {
	s.calls++
	return []vehicle.CatalogEntry{{ID: 1, Code: "MINI", Name: "Mini"}}, nil
}
func (s *catalogStub) Create(_ context.Context, in vehicle.CatalogInput) (vehicle.CatalogEntry, error) {
	s.calls++
	return vehicle.CatalogEntry{ID: 1, Code: in.Code, Name: in.Name}, nil
}
func (s *catalogStub) Update(_ context.Context, id int, in vehicle.CatalogInput) (vehicle.CatalogEntry, error) {
	s.calls++
	return vehicle.CatalogEntry{ID: id, Code: in.Code, Name: in.Name}, nil
}
func TestVehicleTypeRoutes(t *testing.T) {
	for _, role := range []string{"ADMIN", "SUPER_ADMIN", "DRIVER", "PASSENGER", "invalid", ""} {
		for _, method := range []string{"GET", "POST", "PUT"} {
			t.Run(role+"/"+method, func(t *testing.T) {
				store := &catalogStub{}
				router := NewRouter(Dependencies{TokenValidator: adminValidator{}, VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(store))})
				path := "/api/v1/admin/vehicle-types"
				if method == "PUT" {
					path += "/1"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(`{"code":"mini","name":"Mini"}`))
				req.Header.Set("Content-Type", "application/json")
				if role != "" {
					req.Header.Set("Authorization", "Bearer "+role)
				}
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				want := 403
				if role == "" || role == "invalid" {
					want = 401
				}
				if role == "ADMIN" || role == "SUPER_ADMIN" {
					want = 200
					if method == "POST" {
						want = 201
					}
				}
				if res.Code != want {
					t.Fatalf("status=%d want=%d body=%s", res.Code, want, res.Body.String())
				}
				if want >= 400 && store.calls != 0 {
					t.Fatal("unauthorized catalog access")
				}
				if want < 400 && (store.calls != 1 || !strings.Contains(res.Body.String(), `"code":"MINI"`)) {
					t.Fatalf("unexpected response: %s", res.Body.String())
				}
			})
		}
	}
}
func TestVehicleTypeInvalidInput(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/api/v1/admin/vehicle-types/0", `{"code":"MINI","name":"Mini"}`},
		{"/api/v1/admin/vehicle-types/no", `{"code":"MINI","name":"Mini"}`},
		{"/api/v1/admin/vehicle-types/1", `{"code":"MINI FLEX","name":"Mini"}`},
		{"/api/v1/admin/vehicle-types/1", `{"code":"MINI","name":" "}`},
	} {
		store := &catalogStub{}
		router := NewRouter(Dependencies{TokenValidator: adminValidator{}, VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(store))})
		req := httptest.NewRequest("PUT", tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer ADMIN")
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != 400 || store.calls != 0 {
			t.Fatalf("status=%d calls=%d body=%s", res.Code, store.calls, res.Body.String())
		}
	}
}
