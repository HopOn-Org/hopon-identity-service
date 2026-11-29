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

func TestAppVehicleTypesAuthentication(t *testing.T) {
	appSecret := strings.Repeat("a", 64)
	internalSecret := strings.Repeat("i", 64)
	appAuth, _ := security.NewAppInternalAuthenticator(appSecret)
	internalAuth, _ := security.NewInternalAuthenticator(internalSecret)
	for _, tc := range []struct {
		name, appToken, internalToken string
		middleware                    bool
		want                          int
	}{
		{"app token", appSecret, "", true, 200},
		{"old token in app header", internalSecret, "", true, 401},
		{"old token in old header", "", internalSecret, true, 401},
		{"app token in old header", "", appSecret, true, 401},
		{"missing token", "", "", true, 401},
		{"wrong token", "wrong", "", true, 401},
		{"not configured", appSecret, "", false, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &catalogStub{}
			deps := Dependencies{VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(store)), InternalAuthenticate: internalAuth.Middleware}
			if tc.middleware {
				deps.AppInternalAuthenticate = appAuth.Middleware
			}
			router := NewRouter(deps)
			req := httptest.NewRequest("GET", "/internal/vehicle-types", nil)
			if tc.appToken != "" {
				req.Header.Set("X-HopOn-App-Internal-Token", tc.appToken)
			}
			if tc.internalToken != "" {
				req.Header.Set("X-HopOn-Internal-Token", tc.internalToken)
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if tc.want == 200 {
				if strings.TrimSpace(res.Body.String()) != `{"types":["MINI"]}` || store.calls != 1 {
					t.Fatalf("unexpected response %s calls=%d", res.Body.String(), store.calls)
				}
			} else if store.calls != 0 {
				t.Fatal("unauthorized request reached catalog")
			}
		})
	}
	// The app token cannot be used to authorize existing internal endpoints.
	req := httptest.NewRequest("POST", "/internal/vehicle-types/validate", strings.NewReader(`{"vehicle_id":1,"vehicle_type":"MINI"}`))
	req.Header.Set("X-HopOn-Internal-Token", appSecret)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	NewRouter(Dependencies{VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(&catalogStub{})), InternalAuthenticate: internalAuth.Middleware, AppInternalAuthenticate: appAuth.Middleware}).ServeHTTP(res, req)
	if res.Code != 401 {
		t.Fatalf("app token accepted on existing endpoint: %d", res.Code)
	}
}

type appCatalogResults struct {
	catalogStub
	fail bool
}

func (s *appCatalogResults) List(context.Context) ([]vehicle.CatalogEntry, error) {
	if s.fail {
		return nil, errors.New("database unavailable")
	}
	return nil, nil
}
func TestAppVehicleTypesEmptyAndUnavailable(t *testing.T) {
	auth, _ := security.NewAppInternalAuthenticator(strings.Repeat("a", 64))
	for _, fail := range []bool{false, true} {
		router := NewRouter(Dependencies{VehicleTypes: handler.NewVehicleTypesHandler(vehicle.NewCatalogService(&appCatalogResults{fail: fail})), AppInternalAuthenticate: auth.Middleware})
		req := httptest.NewRequest("GET", "/internal/vehicle-types", nil)
		req.Header.Set("X-HopOn-App-Internal-Token", strings.Repeat("a", 64))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if fail {
			if res.Code != 503 {
				t.Fatalf("status=%d", res.Code)
			}
		} else if res.Code != 200 || strings.TrimSpace(res.Body.String()) != `{"types":[]}` {
			t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
		}
	}
}
