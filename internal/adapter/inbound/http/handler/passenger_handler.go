package handler

import (
	"context"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
	"net/http"
)

type PassengerRegistrar interface {
	Execute(context.Context, passenger.RegisterInput) (passenger.Registration, error)
}
type PassengerProfileGetter interface {
	Execute(context.Context, string) (domain.PassengerProfile, error)
}

type RegistrationOTPVerifier interface {
	VerifyRegistration(context.Context, string, string) (passenger.VerifiedPhoneIdentity, error)
}
type PassengerHandler struct {
	register PassengerRegistrar
	get      PassengerProfileGetter
	otp      RegistrationOTPVerifier
}

func NewPassengerHandler(register PassengerRegistrar, get PassengerProfileGetter, otp ...RegistrationOTPVerifier) *PassengerHandler {
	h := &PassengerHandler{register: register, get: get}
	if len(otp) > 0 {
		h.otp = otp[0]
	}
	return h
}

func (h *PassengerHandler) Register(w http.ResponseWriter, r *http.Request) {
	if h.register == nil || h.otp == nil {
		http.Error(w, "Registration service unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		SessionID string  `json:"otp_session_id"`
		Code      string  `json:"otp_code"`
		FirstName string  `json:"first_name"`
		LastName  string  `json:"last_name"`
		Email     *string `json:"email"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	// Validate profile data before consuming a correct OTP.
	first, last, email, err := domain.NormalizeProfile(body.FirstName, body.LastName, body.Email)
	if err != nil {
		profileError(w, err)
		return
	}
	verified, err := h.otp.VerifyRegistration(r.Context(), body.SessionID, body.Code)
	if err != nil {
		profileError(w, err)
		return
	}
	result, err := h.register.Execute(r.Context(), passenger.RegisterInput{VerifiedPhone: verified, FirstName: first, LastName: last, Email: email})
	if err != nil {
		profileError(w, err)
		return
	}
	status := http.StatusCreated
	if result.AlreadyRegistered {
		status = http.StatusOK
	}
	writeJSON(w, status, struct {
		User              UserProfileResponse      `json:"user"`
		Passenger         PassengerProfileResponse `json:"passenger"`
		AlreadyRegistered bool                     `json:"already_registered"`
	}{userResponse(result.User), passengerResponse(result.Passenger), result.AlreadyRegistered})
}

func (h *PassengerHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.get == nil {
		http.Error(w, "Profile service unavailable", http.StatusServiceUnavailable)
		return
	}
	profile, err := h.get.Execute(r.Context(), principal.KeycloakID)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, passengerResponse(profile))
}

func PassengerSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "passenger")
}
