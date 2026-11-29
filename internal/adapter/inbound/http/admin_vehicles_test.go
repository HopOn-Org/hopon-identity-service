package http

import (
	"context"
	"encoding/json"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/vehicle"
	"net/http/httptest"
	"testing"
)

type registeredVehiclesStub struct {
	calls         int
	status        domain.VerificationStatus
	limit, offset int
}

func (s *registeredVehiclesStub) ListRegistered(_ context.Context, _ string, status domain.VerificationStatus, limit, offset int) ([]vehicle.RegisteredVehicle, error) {
	s.calls++
	s.status = status
	s.limit = limit
	s.offset = offset
	return []vehicle.RegisteredVehicle{{ID: "vehicle", Make: "Toyota", Model: "Prius", RegistrationNumber: "WPCAB4521", VehicleType: "CAR", VehicleTypeName: "Car", VerificationStatus: domain.VerificationApproved, Driver: vehicle.RegisteredDriver{ID: "driver", FirstName: "Kasun", LastName: "Perera"}}}, nil
}
func TestAdminRegisteredVehicles(t *testing.T) {
	for _, role := range []string{"ADMIN", "SUPER_ADMIN", "DRIVER", "PASSENGER", "invalid", ""} {
		t.Run(role, func(t *testing.T) {
			store := &registeredVehiclesStub{}
			router := NewRouter(Dependencies{TokenValidator: adminValidator{}, AdminVehicles: handler.NewAdminVehiclesHandler(vehicle.NewListRegistered(store))})
			req := httptest.NewRequest("GET", "/api/v1/admin/vehicles", nil)
			if role != "" {
				req.Header.Set("Authorization", "Bearer "+role)
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if role == "ADMIN" || role == "SUPER_ADMIN" {
				if res.Code != 200 || store.calls != 1 || store.status != "" || store.limit != 20 || store.offset != 0 {
					t.Fatalf("status=%d store=%+v body=%s", res.Code, store, res.Body.String())
				}
				var response struct {
					Vehicles []vehicle.RegisteredVehicle `json:"vehicles"`
					Limit    int                         `json:"limit"`
					Offset   int                         `json:"offset"`
				}
				if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if len(response.Vehicles) != 1 || response.Vehicles[0].Driver.FirstName != "Kasun" || response.Vehicles[0].VehicleTypeName != "Car" || response.Limit != 20 {
					t.Fatalf("unexpected response: %s", res.Body.String())
				}
			} else {
				want := 403
				if role == "" || role == "invalid" {
					want = 401
				}
				if res.Code != want || store.calls != 0 {
					t.Fatalf("status=%d calls=%d", res.Code, store.calls)
				}
			}
		})
	}
}
func TestAdminRegisteredVehiclesFilters(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"?status=PENDING&limit=10&offset=2", 200},
		{"?status=INVALID", 400}, {"?limit=0", 400}, {"?limit=101", 400}, {"?offset=-1", 400}, {"?limit=no", 400}, {"?offset=no", 400},
	} {
		t.Run(tc.query, func(t *testing.T) {
			store := &registeredVehiclesStub{}
			router := NewRouter(Dependencies{TokenValidator: adminValidator{}, AdminVehicles: handler.NewAdminVehiclesHandler(vehicle.NewListRegistered(store))})
			req := httptest.NewRequest("GET", "/api/v1/admin/vehicles"+tc.query, nil)
			req.Header.Set("Authorization", "Bearer ADMIN")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if tc.want == 400 && store.calls != 0 {
				t.Fatal("invalid query reached repository")
			}
			if tc.want == 200 && (store.status != domain.VerificationPending || store.limit != 10 || store.offset != 2) {
				t.Fatalf("incorrect filters: %+v", store)
			}
		})
	}
}
