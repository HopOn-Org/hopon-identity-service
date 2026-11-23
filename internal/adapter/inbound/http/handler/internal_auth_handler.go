package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"hopon-identity-service/internal/usecase/passenger"
)

const InternalClientID = "hopon-passenger-app"
const DriverClientID = "hopon-driver-app"

type InternalVerification struct{ KeycloakID, RegistrationProof string }
type InternalAuthOperations struct {
	RequestOTP        func(context.Context, string) (string, int, error)
	VerifyOTP         func(context.Context, string, string) (InternalVerification, error)
	RegisterPassenger func(context.Context, passenger.VerifiedPhoneIdentity, string, string, *string) (string, error)
}

type RegistrationProofStore interface {
	Redeem(context.Context, string, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error)) (string, error)
}

type InternalAuthHandler struct {
	client     string
	operations InternalAuthOperations
	proofs     RegistrationProofStore
}

func NewInternalAuthHandler(ops InternalAuthOperations, proofs RegistrationProofStore) (*InternalAuthHandler, error) {
	if ops.RequestOTP == nil || ops.VerifyOTP == nil || ops.RegisterPassenger == nil || proofs == nil {
		return nil, errors.New("internal authentication dependencies are missing")
	}
	return &InternalAuthHandler{operations: ops, proofs: proofs, client: InternalClientID}, nil
}

func NewInternalDriverAuthHandler(ops InternalAuthOperations, proofs RegistrationProofStore) (*InternalAuthHandler, error) {
	h, err := NewInternalAuthHandler(ops, proofs)
	if err == nil {
		h.client = DriverClientID
	}
	return h, err
}

func decodeInternalJSON(w http.ResponseWriter, r *http.Request, target any) error {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return domain.ErrInvalidInput
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return domain.ErrInvalidInput
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return domain.ErrInvalidInput
	}
	return nil
}

func writeInternalJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func internalError(w http.ResponseWriter, status int, code string) {
	writeInternalJSON(w, status, map[string]string{"error": code})
}

func internalOperationError(ctx context.Context, w http.ResponseWriter, err error, fallback string) {
	observability.LogError(ctx, fallback, err)
	switch {
	case errors.Is(err, domain.ErrInvalidRegistrationProof), errors.Is(err, domain.ErrRegistrationProofConsumed):
		internalError(w, 401, "invalid_registration_proof")
	case errors.Is(err, domain.ErrOTPAttemptsExceeded):
		internalError(w, 429, "otp_limit_reached")
	case errors.Is(err, domain.ErrOTPInvalid), errors.Is(err, domain.ErrOTPExpired), errors.Is(err, domain.ErrOTPAlreadyUsed), errors.Is(err, domain.ErrPhoneNotVerified):
		internalError(w, 401, "invalid_otp")
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrAccountSuspended):
		internalError(w, 403, "account_not_eligible")
	case errors.Is(err, domain.ErrInvalidInput):
		internalError(w, 400, "invalid_request")
	default:
		internalError(w, 503, fallback)
	}
}

var internalPhone = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
var internalSession = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (h *InternalAuthHandler) RequestOTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Phone  string `json:"phone_number"`
		Client string `json:"client_id"`
	}
	if decodeInternalJSON(w, r, &input) != nil || input.Client != h.client || !internalPhone.MatchString(input.Phone) {
		internalError(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	id, expires, err := h.operations.RequestOTP(ctx, input.Phone)
	if err != nil {
		internalOperationError(ctx, w, err, "otp_request_failed")
		return
	}
	if id == "" || expires <= 0 {
		internalError(w, 503, "invalid_otp_response")
		return
	}
	writeInternalJSON(w, 200, map[string]any{"otp_session_id": id, "expires_in": expires})
}

func (h *InternalAuthHandler) VerifyOTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SessionID string `json:"otp_session_id"`
		Code      string `json:"otp_code"`
		Client    string `json:"client_id"`
	}
	if decodeInternalJSON(w, r, &input) != nil || input.Client != h.client || !internalSession.MatchString(input.SessionID) || input.Code == "" || len(input.Code) > 64 {
		internalError(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	result, err := h.operations.VerifyOTP(ctx, input.SessionID, input.Code)
	if err != nil {
		internalOperationError(ctx, w, err, "otp_verification_failed")
		return
	}
	if result.KeycloakID != "" && result.RegistrationProof == "" {
		writeInternalJSON(w, 200, map[string]string{"status": "EXISTING", "keycloak_user_id": result.KeycloakID})
		return
	}
	if result.RegistrationProof != "" && result.KeycloakID == "" {
		writeInternalJSON(w, 200, map[string]string{"status": "NEW", "registration_proof": result.RegistrationProof})
		return
	}
	internalError(w, 503, "invalid_verified_identity")
}

func (h *InternalAuthHandler) RegisterPassenger(w http.ResponseWriter, r *http.Request) {
	if h.client != InternalClientID {
		internalError(w, 400, "invalid_request")
		return
	}
	h.register(w, r)
}

func (h *InternalAuthHandler) RegisterDriver(w http.ResponseWriter, r *http.Request) {
	if h.client != DriverClientID {
		internalError(w, 400, "invalid_request")
		return
	}
	h.register(w, r)
}

func (h *InternalAuthHandler) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Proof  string  `json:"registration_proof"`
		First  string  `json:"first_name"`
		Last   string  `json:"last_name"`
		Email  *string `json:"email"`
		Client string  `json:"client_id"`
	}
	if decodeInternalJSON(w, r, &input) != nil || input.Client != h.client || input.Proof == "" {
		internalError(w, 400, "invalid_request")
		return
	}
	first, last, email, err := domain.NormalizeProfile(input.First, input.Last, input.Email)
	if err != nil {
		internalError(w, 400, "invalid_profile")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	id, err := h.proofs.Redeem(ctx, input.Proof, func(ctx context.Context, identity passenger.VerifiedPhoneIdentity) (string, error) {
		return h.operations.RegisterPassenger(ctx, identity, first, last, email)
	})
	if err != nil {
		operation := "passenger_registration_failed"
		if h.client == DriverClientID {
			operation = "driver_registration_failed"
		}
		internalOperationError(ctx, w, err, operation)
		return
	}
	if id == "" {
		internalError(w, 503, "invalid_identity")
		return
	}
	writeInternalJSON(w, 200, map[string]string{"keycloak_user_id": id})
}
