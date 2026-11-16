package http

import (
	"context"
	"encoding/json"
	"errors"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/user"
	"net/http/httptest"
	"strings"
	"testing"
)

type profileValidator struct{}

func (profileValidator) Validate(_ context.Context, token string) (security.AuthenticatedUser, error) {
	if token != "valid" {
		return security.AuthenticatedUser{}, errors.New("bad token")
	}
	return security.AuthenticatedUser{KeycloakID: "verified-sub", RealmRoles: []string{"PASSENGER"}}, nil
}

type getUserFunc func(context.Context, string) (domain.User, error)

func (f getUserFunc) Execute(c context.Context, s string) (domain.User, error) { return f(c, s) }

type updateUserFunc func(context.Context, string, user.UpdateProfileInput) (domain.User, error)

func (f updateUserFunc) Execute(c context.Context, s string, i user.UpdateProfileInput) (domain.User, error) {
	return f(c, s, i)
}

type getPassengerFunc func(context.Context, string) (domain.PassengerProfile, error)

func (f getPassengerFunc) Execute(c context.Context, s string) (domain.PassengerProfile, error) {
	return f(c, s)
}

type registerFunc func(context.Context, passenger.RegisterInput) (passenger.Registration, error)

func (f registerFunc) Execute(c context.Context, i passenger.RegisterInput) (passenger.Registration, error) {
	return f(c, i)
}

func TestProfileRoutesUseAuthenticatedSubject(t *testing.T) {
	calls := 0
	check := func(s string) {
		t.Helper()
		calls++
		if s != "verified-sub" {
			t.Fatal("handler trusted client user ID")
		}
	}
	router := NewRouter(Dependencies{
		TokenValidator: profileValidator{},
		Users: handler.NewUserHandler(getUserFunc(func(_ context.Context, s string) (domain.User, error) {
			check(s)
			return domain.User{ID: "local-id", KeycloakUserID: s, FirstName: "First"}, nil
		}), updateUserFunc(func(_ context.Context, s string, input user.UpdateProfileInput) (domain.User, error) {
			check(s)
			return domain.User{ID: "local-id", KeycloakUserID: s, FirstName: input.FirstName}, nil
		})),
		Passengers: handler.NewPassengerHandler(nil, getPassengerFunc(func(_ context.Context, s string) (domain.PassengerProfile, error) {
			check(s)
			return domain.PassengerProfile{ID: "passenger", UserID: "local-id"}, nil
		})),
	})
	for _, tc := range []struct {
		method, path, body, token string
		want                      int
	}{
		{"GET", "/api/v1/users/me?user_id=attacker", "", "valid", 200},
		{"GET", "/api/v1/passengers/me?user_id=attacker", "", "valid", 200},
		{"PUT", "/api/v1/users/me", `{"first_name":"First","last_name":"Last"}`, "valid", 200},
		{"GET", "/api/v1/users/me", "", "", 401},
		{"GET", "/api/v1/passengers/me", "", "bad", 401},
		{"PUT", "/api/v1/users/me", `{"first_name":"First","last_name":"Last","user_id":"attacker"}`, "valid", 400},
		{"PUT", "/api/v1/users/me", `{"first_name":"First","last_name":"Last","phone_number":"+94770000000"}`, "valid", 400},
		{"PUT", "/api/v1/users/me", `{"first_name":"First","last_name":"Last"} {}`, "valid", 400},
	} {
		t.Run(tc.method+tc.path+tc.token+tc.body, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != tc.want {
				t.Fatalf("got %d want %d: %s", response.Code, tc.want, response.Body.String())
			}
			if tc.want == 200 {
				var body map[string]any
				if json.Unmarshal(response.Body.Bytes(), &body) != nil {
					t.Fatal("invalid profile response")
				}
				if _, leaked := body["OTPVerifier"]; leaked {
					t.Fatal("internal data leaked")
				}
			}
		})
	}
	if calls != 3 {
		t.Fatalf("unexpected service calls: %d", calls)
	}
}

type registrationOTPStub struct{}

func (registrationOTPStub) VerifyRegistration(_ context.Context, id, code string) (passenger.VerifiedPhoneIdentity, error) {
	if id != "session" || code != "123456" {
		return passenger.VerifiedPhoneIdentity{}, domain.ErrOTPInvalid
	}
	return passenger.VerifiedPhoneIdentity{SessionID: id, PhoneNumber: "+94771234567"}, nil
}

func TestRegistrationRouteVerifiesOTPAndRejectsVerificationFlags(t *testing.T) {
	calls := 0
	registrar := registerFunc(func(_ context.Context, i passenger.RegisterInput) (passenger.Registration, error) {
		calls++
		if i.VerifiedPhone.SessionID != "session" || i.VerifiedPhone.PhoneNumber != "+94771234567" {
			t.Fatal("registration did not receive the server-verified phone")
		}
		return passenger.Registration{User: domain.User{ID: "user"}, Passenger: domain.PassengerProfile{ID: "passenger"}}, nil
	})
	router := NewRouter(Dependencies{Passengers: handler.NewPassengerHandler(registrar, nil, registrationOTPStub{})})
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"otp_session_id":"session","otp_code":"123456","first_name":"First","last_name":"Last"}`, 201},
		{`{"otp_session_id":"session","otp_code":"000000","first_name":"First","last_name":"Last"}`, 401},
		{`{"phone_verified":true,"phone_number":"+94771234567","first_name":"First","last_name":"Last"}`, 400},
		{`{"otp_session_id":"session","otp_code":"123456","first_name":"First","last_name":"Last","role":"ADMIN"}`, 400},
		{`{"otp_session_id":"session","otp_code":"123456","first_name":"","last_name":"Last"}`, 400},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("POST", "/api/v1/passengers/register", strings.NewReader(tc.body)))
		if response.Code != tc.want {
			t.Fatalf("got %d want %d", response.Code, tc.want)
		}
	}
	if calls != 1 {
		t.Fatal("untrusted fields reached registration")
	}
}

func TestRegistrationPendingReturnsRetryableError(t *testing.T) {
	router := NewRouter(Dependencies{Passengers: handler.NewPassengerHandler(registerFunc(func(context.Context, passenger.RegisterInput) (passenger.Registration, error) {
		return passenger.Registration{}, domain.ErrProvisioningPending
	}), nil, registrationOTPStub{})})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("POST", "/api/v1/passengers/register", strings.NewReader(`{"otp_session_id":"session","otp_code":"123456","first_name":"First","last_name":"Last"}`)))
	if response.Code != 503 || response.Header().Get("Retry-After") == "" {
		t.Fatal("pending registration must be retryable")
	}
}
