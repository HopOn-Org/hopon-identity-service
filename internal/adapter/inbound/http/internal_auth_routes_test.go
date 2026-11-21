package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/passenger"
)

type routeProofStub struct{}

func (routeProofStub) Redeem(ctx context.Context, _ string, fn func(context.Context, passenger.VerifiedPhoneIdentity) (string, error)) (string, error) {
	return fn(ctx, passenger.VerifiedPhoneIdentity{})
}
func TestInternalRoutesAlwaysAuthenticate(t *testing.T) {
	calls := 0
	ops := handler.InternalAuthOperations{
		RequestOTP: func(context.Context, string) (string, int, error) { calls++; return "session", 300, nil },
		VerifyOTP: func(context.Context, string, string) (handler.InternalVerification, error) {
			calls++
			return handler.InternalVerification{KeycloakID: "id"}, nil
		},
		RegisterPassenger: func(context.Context, passenger.VerifiedPhoneIdentity, string, string, *string) (string, error) {
			calls++
			return "id", nil
		},
	}
	h, err := handler.NewInternalAuthHandler(ops, routeProofStub{})
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("s", 64)
	auth, _ := security.NewInternalAuthenticator(secret)
	router := NewRouter(Dependencies{InternalAuth: h, InternalAuthenticate: auth.Middleware})
	for _, path := range []string{"/internal/auth/otp/request", "/internal/auth/otp/verify", "/internal/auth/passenger/register", "/internal/unknown"} {
		for _, token := range []string{"", "wrong"} {
			req := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
			req.Header.Set("X-HopOn-Internal-Token", token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != 401 {
				t.Fatalf("%s bypassed internal authentication", path)
			}
		}
	}
	if calls != 0 {
		t.Fatal("unauthenticated requests reached operations")
	}
	req := httptest.NewRequest("POST", "/internal/auth/otp/request", strings.NewReader(`{"phone_number":"+94771234567","client_id":"hopon-passenger-app"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HopOn-Internal-Token", secret)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 200 || calls != 1 {
		t.Fatalf("authenticated route: %d", res.Code)
	}
	mux := http.NewServeMux()
	RegisterInternalAuthRoutes(mux, h, nil)
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != 401 {
		t.Fatal("missing middleware exposed an internal route")
	}
}
