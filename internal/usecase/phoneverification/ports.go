package phoneverification

import (
	"context"
	"hopon-identity-service/internal/domain"
)

type PhoneVerificationRepository interface {
	Create(context.Context, domain.PhoneVerification) (domain.PhoneVerification, error)
	GetByID(context.Context, string) (domain.PhoneVerification, error)
	GetByIDForUpdate(context.Context, string) (domain.PhoneVerification, error)
	IncrementAttempts(context.Context, string) (domain.PhoneVerification, error)
	Consume(context.Context, string) (domain.PhoneVerification, error)
	IncrementRegistrationAttempts(context.Context, string) (domain.PhoneVerification, error)
}

type VerificationStore interface {
	Within(context.Context, func(PhoneVerificationRepository) error) error
}

type OTPMatcher interface {
	Matches(string, domain.PhoneVerificationPurpose, string, string) bool
}

type SessionCreator interface {
	Create(context.Context, domain.PhoneVerification) (domain.PhoneVerification, error)
}

type OTPGenerator interface{ Generate() (string, error) }

type OTPHasher interface {
	Hash(string, domain.PhoneVerificationPurpose, string) (string, error)
}
