package phoneverification

import (
	"context"
	"errors"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
)

type VerifyOTP struct {
	purpose domain.PhoneVerificationPurpose
	store   VerificationStore
	matcher OTPMatcher
	now     func() time.Time
}

func NewVerifyOTP(store VerificationStore, matcher OTPMatcher) *VerifyOTP {
	return &VerifyOTP{store: store, matcher: matcher, now: time.Now, purpose: domain.PhoneVerificationRegistration}
}

func NewDriverVerifyOTP(store VerificationStore, matcher OTPMatcher) *VerifyOTP {
	u := NewVerifyOTP(store, matcher)
	u.purpose = domain.PhoneVerificationDriverRegistration
	return u
}

type VerifyInput struct{ SessionID, Code string }

func (u *VerifyOTP) Execute(ctx context.Context, input VerifyInput) (passenger.VerifiedPhoneIdentity, error) {
	return u.verify(ctx, input, false)
}

func (u *VerifyOTP) VerifyRegistration(ctx context.Context, sessionID, code string) (passenger.VerifiedPhoneIdentity, error) {
	return u.verify(ctx, VerifyInput{sessionID, code}, true)
}

func (u *VerifyOTP) verify(ctx context.Context, input VerifyInput, resume bool) (passenger.VerifiedPhoneIdentity, error) {
	if input.SessionID == "" || len(input.SessionID) > 128 {
		return passenger.VerifiedPhoneIdentity{}, domain.ErrOTPInvalid
	}
	var identity passenger.VerifiedPhoneIdentity
	var verificationErr error
	err := u.store.Within(ctx, func(repo PhoneVerificationRepository) error {
		record, err := repo.GetByIDForUpdate(ctx, input.SessionID)
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrInvalidInput) {
			verificationErr = domain.ErrOTPInvalid
			return nil
		}
		if err != nil {
			return err
		}
		now := u.now()
		switch {
		case record.Purpose != u.purpose:
			verificationErr = domain.ErrOTPInvalid
		case record.IsExpired(now):
			verificationErr = domain.ErrOTPExpired
		case record.MaxAttempts <= 0 || !record.HasAttemptsRemaining():
			verificationErr = domain.ErrOTPAttemptsExceeded
		case record.IsConsumed() && (!resume || record.VerifiedAt == nil):
			verificationErr = domain.ErrOTPAlreadyUsed
		case !record.IsConsumed() && record.VerifiedAt != nil:
			verificationErr = domain.ErrOTPAlreadyUsed
		}
		if verificationErr != nil {
			return nil
		}
		if !u.matcher.Matches(record.PhoneNumber, record.Purpose, input.Code, record.OTPVerifier) {
			if resume {
				_, err = repo.IncrementRegistrationAttempts(ctx, record.ID)
			} else {
				_, err = repo.IncrementAttempts(ctx, record.ID)
			}
			if err != nil {
				return err
			}
			verificationErr = domain.ErrOTPInvalid

			return nil
		}
		if !record.IsConsumed() {
			record, err = repo.Consume(ctx, record.ID)
			if err != nil {
				return err
			}
		}

		if record.VerifiedAt == nil || record.VerifiedAt.IsZero() || !record.VerifiedAt.Before(record.ExpiresAt) {
			return domain.ErrInvalidStateTransition
		}
		identity = passenger.VerifiedPhoneIdentity{
			SessionID: record.ID, PhoneNumber: record.PhoneNumber,
			VerifiedAt: *record.VerifiedAt, ExpiresAt: record.ExpiresAt,
		}
		return nil
	})
	if err != nil {
		return passenger.VerifiedPhoneIdentity{}, err
	}
	if verificationErr != nil {
		return passenger.VerifiedPhoneIdentity{}, verificationErr
	}
	return identity, nil
}
