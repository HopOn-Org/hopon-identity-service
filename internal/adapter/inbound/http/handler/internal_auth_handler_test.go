package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
)

const internalTestSession = "12345678-1234-1234-1234-123456789abc"

type proofStoreStub struct {
	err      error
	calls    int
	identity passenger.VerifiedPhoneIdentity
}

func (s *proofStoreStub) Redeem(ctx context.Context, proof string, fn func(context.Context, passenger.VerifiedPhoneIdentity) (string, error)) (string, error) {
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	return fn(ctx, s.identity)
}
func internalFixture(t *testing.T) (*InternalAuthHandler, *proofStoreStub) {
	t.Helper()
	proofs := &proofStoreStub{identity: passenger.VerifiedPhoneIdentity{SessionID: internalTestSession, PhoneNumber: "+94771234567", VerifiedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}}
	ops := InternalAuthOperations{
		RequestOTP: func(context.Context, string) (string, int, error) { return internalTestSession, 300, nil },
		VerifyOTP: func(context.Context, string, string) (InternalVerification, error) {
			return InternalVerification{RegistrationProof: strings.Repeat("p", 43)}, nil
		},
		RegisterPassenger: func(_ context.Context, verified passenger.VerifiedPhoneIdentity, first, last string, email *string) (string, error) {
			if verified.PhoneNumber != "+94771234567" || first != "First" || last != "Last" {
				t.Error("did not use trusted identity/normalized profile")
			}
			return "keycloak-id", nil
		},
	}
	h, err := NewInternalAuthHandler(ops, proofs)
	if err != nil {
		t.Fatal(err)
	}
	return h, proofs
}
func internalCall(fn http.HandlerFunc, body, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/internal/", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	res := httptest.NewRecorder()
	fn(res, req)
	return res
}
func TestInternalRequestValidation(t *testing.T) {
	h, _ := internalFixture(t)
	calls := 0
	h.operations.RequestOTP = func(context.Context, string) (string, int, error) { calls++; return internalTestSession, 300, nil }
	for _, tc := range []struct {
		name, body, media string
		want              int
	}{
		{"valid", `{"phone_number":"+94771234567","client_id":"hopon-passenger-app"}`, "application/json", 200},
		{"charset", `{"phone_number":"+94771234567","client_id":"hopon-passenger-app"}`, "application/json; charset=utf-8", 200},
		{"wrong client", `{"phone_number":"+94771234567","client_id":"driver"}`, "application/json", 400},
		{"bad phone", `{"phone_number":"0771234567","client_id":"hopon-passenger-app"}`, "application/json", 400},
		{"unknown field", `{"phone_number":"+94771234567","client_id":"hopon-passenger-app","role":"ADMIN"}`, "application/json", 400},
		{"trailing JSON", `{"phone_number":"+94771234567","client_id":"hopon-passenger-app"} {}`, "application/json", 400},
		{"wrong media", `{}`, "text/plain", 400}, {"null", `null`, "application/json", 400},
		{"oversized", `{"phone_number":"` + strings.Repeat("x", 17000) + `"}`, "application/json", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := internalCall(h.RequestOTP, tc.body, tc.media)
			if res.Code != tc.want {
				t.Fatalf("got %d: %s", res.Code, res.Body.String())
			}
			if tc.want == 200 && res.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable response")
			}
		})
	}
	if calls != 2 {
		t.Fatal("invalid requests reached OTP operation")
	}
}
func TestInternalVerifyResponsesAndErrors(t *testing.T) {
	h, _ := internalFixture(t)
	body := `{"otp_session_id":"` + internalTestSession + `","otp_code":"123456","client_id":"hopon-passenger-app"}`
	for _, tc := range []struct {
		name   string
		value  InternalVerification
		err    error
		want   int
		status string
	}{
		{"new", InternalVerification{RegistrationProof: "opaque-proof"}, nil, 200, "NEW"},
		{"existing", InternalVerification{KeycloakID: "id"}, nil, 200, "EXISTING"},
		{"invalid", InternalVerification{}, domain.ErrOTPInvalid, 401, ""},
		{"expired", InternalVerification{}, domain.ErrOTPExpired, 401, ""},
		{"used", InternalVerification{}, domain.ErrOTPAlreadyUsed, 401, ""},
		{"limited", InternalVerification{}, domain.ErrOTPAttemptsExceeded, 429, ""},
		{"blocked", InternalVerification{}, domain.ErrForbidden, 403, ""},
		{"dependency", InternalVerification{}, errors.New("secret-private-value"), 503, ""},
		{"empty identity", InternalVerification{}, nil, 503, ""},
		{"ambiguous result", InternalVerification{KeycloakID: "id", RegistrationProof: "proof"}, nil, 503, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.operations.VerifyOTP = func(context.Context, string, string) (InternalVerification, error) { return tc.value, tc.err }
			res := internalCall(h.VerifyOTP, body, "application/json")
			if res.Code != tc.want {
				t.Fatalf("got %d: %s", res.Code, res.Body.String())
			}
			if strings.Contains(res.Body.String(), "secret-private-value") {
				t.Fatal("error leaked dependency details")
			}
			if tc.status != "" {
				var result map[string]string
				_ = json.Unmarshal(res.Body.Bytes(), &result)
				if result["status"] != tc.status {
					t.Fatal("incorrect status")
				}
				if tc.status == "EXISTING" && result["registration_proof"] != "" {
					t.Fatal("existing account received proof")
				}
			}
		})
	}
	calls := 0
	h.operations.VerifyOTP = func(context.Context, string, string) (InternalVerification, error) {
		calls++
		return InternalVerification{}, nil
	}
	res := internalCall(h.VerifyOTP, `{"otp_session_id":"not-a-uuid","otp_code":"123456","client_id":"hopon-passenger-app"}`, "application/json")
	if res.Code != 400 || calls != 0 {
		t.Fatal("invalid UUID reached database adapter")
	}
}
func TestInternalRegistrationProofAndValidation(t *testing.T) {
	h, proofs := internalFixture(t)
	body := `{"registration_proof":"opaque-proof","first_name":" First ","last_name":"Last","email":"TEST@example.com","client_id":"hopon-passenger-app"}`
	res := internalCall(h.RegisterPassenger, body, "application/json")
	if res.Code != 200 {
		t.Fatalf("got %d: %s", res.Code, res.Body.String())
	}
	for _, err := range []error{domain.ErrInvalidRegistrationProof, domain.ErrRegistrationProofConsumed} {
		proofs.err = err
		res = internalCall(h.RegisterPassenger, body, "application/json")
		if res.Code != 401 {
			t.Fatal("invalid proof accepted")
		}
	}
	proofs.err = errors.New("secret-database-detail")
	res = internalCall(h.RegisterPassenger, body, "application/json")
	if res.Code != 503 || strings.Contains(res.Body.String(), "secret") {
		t.Fatal("unsafe provisioning error")
	}
	before := proofs.calls
	for _, bad := range []string{
		`{"registration_proof":"p","first_name":"","last_name":"Last","client_id":"hopon-passenger-app"}`,
		`{"registration_proof":"p","first_name":"First","last_name":"Last","email":"not-email","client_id":"hopon-passenger-app"}`,
		`{"registration_proof":"p","first_name":"First","last_name":"Last","phone_verified":true,"client_id":"hopon-passenger-app"}`,
		`{"registration_proof":"p","first_name":"First","last_name":"Last","client_id":"other"}`,
	} {
		if res := internalCall(h.RegisterPassenger, bad, "application/json"); res.Code != 400 {
			t.Fatal("invalid profile reached proof redemption")
		}
	}
	if proofs.calls != before {
		t.Fatal("validation consumed a proof")
	}
	if _, err := NewInternalAuthHandler(InternalAuthOperations{}, proofs); err == nil {
		t.Fatal("missing dependencies accepted")
	}
}
