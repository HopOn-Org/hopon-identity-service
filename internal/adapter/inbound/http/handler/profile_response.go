package handler

import (
	"context"
	"encoding/json"
	"errors"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"io"
	"net/http"
	"time"
)

type UserProfileResponse struct {
	ID              string            `json:"id"`
	KeycloakUserID  string            `json:"keycloak_user_id"`
	PhoneNumber     *string           `json:"phone_number"`
	PhoneVerifiedAt *time.Time        `json:"phone_verified_at"`
	FirstName       string            `json:"first_name"`
	LastName        string            `json:"last_name"`
	Email           *string           `json:"email"`
	Status          domain.UserStatus `json:"status"`
	ProfilePhotoURL *string           `json:"profile_photo_url"`
}

func userResponse(u domain.User) UserProfileResponse {
	return UserProfileResponse{u.ID, u.KeycloakUserID, u.PhoneNumber, u.PhoneVerifiedAt, u.FirstName, u.LastName, u.Email, u.Status, u.ProfilePhotoURL}
}

type PassengerProfileResponse struct {
	ID     string                 `json:"id"`
	UserID string                 `json:"user_id"`
	Status domain.PassengerStatus `json:"status"`
}

func passengerResponse(p domain.PassengerProfile) PassengerProfileResponse {
	return PassengerProfileResponse{p.ID, p.UserID, p.Status}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}
func profileError(w http.ResponseWriter, err error) {
	ctx := observability.WithRequestID(context.Background(), w.Header().Get("X-Request-ID"))
	observability.LogError(ctx, "profile_request", err)
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrProvisioningPending):
		status = http.StatusServiceUnavailable
	case errors.Is(err, domain.ErrOTPAttemptsExceeded):
		status = http.StatusTooManyRequests
	case errors.Is(err, domain.ErrOTPInvalid), errors.Is(err, domain.ErrOTPExpired), errors.Is(err, domain.ErrOTPAlreadyUsed):
		status = http.StatusUnauthorized
	case errors.Is(err, domain.ErrInvalidInput):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrPhoneNotVerified):
		status = http.StatusUnauthorized
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrAccountSuspended):
		status = http.StatusForbidden
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrAlreadyExists), errors.Is(err, domain.ErrPhoneAlreadyVerified):
		status = http.StatusConflict
	}
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "2")
	}
	http.Error(w, http.StatusText(status), status)
}
