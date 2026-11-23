package domain

import "time"

type PhoneVerificationPurpose string

const (
	PhoneVerificationRegistration       PhoneVerificationPurpose = "REGISTRATION"
	PhoneVerificationDriverRegistration PhoneVerificationPurpose = "DRIVER_REGISTRATION"
	PhoneVerificationPhoneChange        PhoneVerificationPurpose = "PHONE_CHANGE"
	PhoneVerificationOwnership          PhoneVerificationPurpose = "PHONE_VERIFICATION"
)

type PhoneVerification struct {
	ID           string
	UserID       *string
	PhoneNumber  string
	Purpose      PhoneVerificationPurpose
	OTPVerifier  string
	AttemptCount int16
	MaxAttempts  int16
	ExpiresAt    time.Time
	ConsumedAt   *time.Time
	VerifiedAt   *time.Time
	CreatedAt    time.Time
}

func (v PhoneVerification) IsExpired(now time.Time) bool {
	return !now.Before(v.ExpiresAt)
}

func (v PhoneVerification) HasAttemptsRemaining() bool {
	return v.AttemptCount < v.MaxAttempts
}

func (v PhoneVerification) IsConsumed() bool {
	return v.ConsumedAt != nil
}

func (v PhoneVerification) CanAttempt(now time.Time) bool {
	return !v.IsExpired(now) &&
		!v.IsConsumed() &&
		v.HasAttemptsRemaining()
}
