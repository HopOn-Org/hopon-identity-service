package phoneverification

import (
	"context"
	"regexp"
	"time"

	"hopon-identity-service/internal/domain"
)

const (
	OTPExpiry            = 5 * time.Minute
	OTPMaxAttempts int16 = 3
)

type RequestOTP struct {
	sessions  SessionCreator
	generator OTPGenerator
	hasher    OTPHasher
	now       func() time.Time
}

func NewRequestOTP(sessions SessionCreator, generator OTPGenerator, hasher OTPHasher) *RequestOTP {
	return &RequestOTP{sessions: sessions, generator: generator, hasher: hasher, now: time.Now}
}

type IssuedOTP struct {
	SessionID   string    `json:"otp_session_id"`
	ExpiresAt   time.Time `json:"expires_at"`
	MaxAttempts int16     `json:"max_attempts"`
	Code        string    `json:"-"`
}

var e164Phone = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

func (u *RequestOTP) Execute(ctx context.Context, phone string) (IssuedOTP, error) {
	return u.ExecuteForPurpose(ctx, phone, domain.PhoneVerificationRegistration)
}

func (u *RequestOTP) ExecuteForPurpose(ctx context.Context, phone string, purpose domain.PhoneVerificationPurpose) (IssuedOTP, error) {
	if purpose != domain.PhoneVerificationRegistration && purpose != domain.PhoneVerificationDriverRegistration {
		return IssuedOTP{}, domain.ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return IssuedOTP{}, err
	}
	if !e164Phone.MatchString(phone) {
		return IssuedOTP{}, domain.ErrInvalidInput
	}

	code, err := u.generator.Generate()
	if err != nil {
		return IssuedOTP{}, err
	}

	verifier, err := u.hasher.Hash(phone, purpose, code)
	if err != nil {
		return IssuedOTP{}, err
	}

	session, err := u.sessions.Create(ctx, domain.PhoneVerification{
		PhoneNumber: phone,
		Purpose:     purpose,
		OTPVerifier: verifier,
		MaxAttempts: OTPMaxAttempts,
		ExpiresAt:   u.now().UTC().Add(OTPExpiry),
	})
	if err != nil {
		return IssuedOTP{}, err
	}

	if session.ID == "" {
		return IssuedOTP{}, domain.ErrInvalidStateTransition
	}
	return IssuedOTP{SessionID: session.ID, ExpiresAt: session.ExpiresAt, MaxAttempts: session.MaxAttempts, Code: code}, nil
}
