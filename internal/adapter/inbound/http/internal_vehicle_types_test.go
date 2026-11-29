package http

import (
	"context"
	"errors"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/vehicle"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInternalVehicleTypeValidation(t *testing.T) {
	secret := strings.Repeat("s", 64)
	auth, err := security.NewInternalAuthenticator(secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body, token, want string
		status                  int
		middleware              bool
	}{
		{"mismatched ID", `{"vehicle_id":2,"vehicle_type":"MINI"}`, secret, "false", 200, true},
		{"missing ID", `{"vehicle_type":"MINI"}`, secret, "false", 200, true},
		{"zero ID", `{"vehicle_id":0,"vehicle_type":"MINI"}`, secret, "false", 200, true},
		{"negative ID", `{"vehicle_id":-1,"vehicle_type":"MINI"}`, secret, "false", 200, true},
		{"wrong ID type", `{"vehicle_id":"1","vehicle_type":"MINI"}`, secret, "", 400, true},
		{"known", `{"vehicle_id":1,"vehicle_type":"MINI"}`, secret, "true", 200, true},
		{"normalized", `{"vehicle_id":1,"vehicle_type":" mini "}`, secret, "true", 200, true},
		{"unknown", `{"vehicle_id":1,"vehicle_type":"UNKNOWN"}`, secret, "false", 200, true},
		{"invalid code", `{"vehicle_id":1,"vehicle_type":"MINI FLEX"}`, secret, "false", 200, true},
		{"empty", `{"vehicle_id":1,"vehicle_type":""}`, secret, "false", 200, true},
		{"missing token", `{"vehicle_id":1,"vehicle_type":"MINI"}`, "", "", 401, true},
		{"wrong token", `{"vehicle_id":1,"vehicle_type":"MINI"}`, "wrong", "", 401, true},
		{"missing middleware", `{"vehicle_id":1,"vehicle_type":"MINI"}`, secret, "", 401, false},
		{"malformed JSON", `{`, secret, "", 400, true},
		{"wrong field type", `{"vehicle_id":1,"vehicle_type":123}`, secret, "", 400, true},
		{"unknown field", `{"code":"MINI"}`, secret, "", 400, true},
		{"trailing JSON", `{"vehicle_id":1,"vehicle_type":"MINI"}{}`, secret, "", 400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &catalogStub{}
			deps := Dependencies{VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(store))}
			if tc.middleware {
				deps.InternalAuthenticate = auth.Middleware
			}
			req := httptest.NewRequest("POST", "/internal/vehicle-types/validate", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				req.Header.Set("X-HopOn-Internal-Token", tc.token)
			}
			res := httptest.NewRecorder()
			NewRouter(deps).ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if tc.want != "" && strings.TrimSpace(res.Body.String()) != tc.want {
				t.Fatalf("body=%s want=%s", res.Body.String(), tc.want)
			}
			if tc.status >= 400 && store.calls != 0 {
				t.Fatal("invalid request reached catalog")
			}
			if tc.status == 200 && res.Header().Get("Content-Type") != "application/json" {
				t.Fatal("expected JSON")
			}
		})
	}
}

type failingCatalog struct{ catalogStub }

func (*failingCatalog) Exists(context.Context, int, string) (bool, error) {
	return false, errors.New("database unavailable")
}
func TestInternalVehicleTypeStorageFailure(t *testing.T) {
	secret := strings.Repeat("s", 64)
	auth, _ := security.NewInternalAuthenticator(secret)
	router := NewRouter(Dependencies{VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(&failingCatalog{})), InternalAuthenticate: auth.Middleware})
	req := httptest.NewRequest("POST", "/internal/vehicle-types/validate", strings.NewReader(`{"vehicle_id":1,"vehicle_type":"MINI"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HopOn-Internal-Token", secret)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 503 {
		t.Fatalf("database failure returned %d: %s", res.Code, res.Body.String())
	}
}
