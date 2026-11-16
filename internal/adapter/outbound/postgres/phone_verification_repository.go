package postgres

import (
	"context"
	"hopon-identity-service/internal/domain"
	port "hopon-identity-service/internal/usecase/phoneverification"
)

var _ port.PhoneVerificationRepository = (*PhoneVerificationRepository)(nil)

type PhoneVerificationRepository struct{ db DBTX }

type PhoneVerificationStore struct{ db RegistrationDB }

var _ port.VerificationStore = (*PhoneVerificationStore)(nil)

func NewPhoneVerificationStore(db RegistrationDB) *PhoneVerificationStore {
	return &PhoneVerificationStore{db: db}
}

func (s *PhoneVerificationStore) Within(ctx context.Context, fn func(port.PhoneVerificationRepository) error) error {
	return WithTransaction(ctx, s.db, func(db DBTX) error { return fn(NewPhoneVerificationRepository(db)) })
}

// NewPhoneVerificationRepository accepts a pgx pool, connection, or transaction.
func NewPhoneVerificationRepository(db DBTX) *PhoneVerificationRepository {
	return &PhoneVerificationRepository{db: db}
}

const phoneverificationColumns = `id::text, user_id::text, phone_number, purpose, otp_verifier, attempt_count, max_attempts, expires_at, consumed_at, verified_at, created_at`

func scanPhoneVerification(row rowScanner) (domain.PhoneVerification, error) {
	var value domain.PhoneVerification
	err := row.Scan(&value.ID, &value.UserID, &value.PhoneNumber, &value.Purpose, &value.OTPVerifier, &value.AttemptCount, &value.MaxAttempts, &value.ExpiresAt, &value.ConsumedAt, &value.VerifiedAt, &value.CreatedAt)
	return value, mapError(err)
}

func (r *PhoneVerificationRepository) Create(ctx context.Context, value domain.PhoneVerification) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `INSERT INTO user_phone_verifications (user_id, phone_number, purpose, otp_verifier, max_attempts, expires_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+phoneverificationColumns, value.UserID, value.PhoneNumber, value.Purpose, value.OTPVerifier, value.MaxAttempts, value.ExpiresAt))
}

func (r *PhoneVerificationRepository) GetByID(ctx context.Context, id string) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `SELECT `+phoneverificationColumns+` FROM user_phone_verifications WHERE id=$1`, id))
}

func (r *PhoneVerificationRepository) GetByIDForUpdate(ctx context.Context, id string) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `SELECT `+phoneverificationColumns+` FROM user_phone_verifications WHERE id=$1 FOR UPDATE`, id))
}

func (r *PhoneVerificationRepository) IncrementAttempts(ctx context.Context, id string) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `UPDATE user_phone_verifications
		SET attempt_count=attempt_count+1
		WHERE id=$1 AND consumed_at IS NULL AND verified_at IS NULL
		AND expires_at>clock_timestamp() AND attempt_count<max_attempts
		RETURNING `+phoneverificationColumns, id))
}

func (r *PhoneVerificationRepository) IncrementRegistrationAttempts(ctx context.Context, id string) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `UPDATE user_phone_verifications
 SET attempt_count=attempt_count+1
 WHERE id=$1 AND purpose='REGISTRATION' AND expires_at>clock_timestamp()
 AND attempt_count<max_attempts
 AND ((consumed_at IS NULL AND verified_at IS NULL)
 OR (consumed_at IS NOT NULL AND verified_at IS NOT NULL))
 RETURNING `+phoneverificationColumns, id))
}

func (r *PhoneVerificationRepository) Consume(ctx context.Context, id string) (domain.PhoneVerification, error) {
	return scanPhoneVerification(r.db.QueryRow(ctx, `UPDATE user_phone_verifications
		SET consumed_at=clock_timestamp(), verified_at=clock_timestamp()
		WHERE id=$1 AND consumed_at IS NULL AND verified_at IS NULL
		AND expires_at>clock_timestamp() AND attempt_count<max_attempts
		RETURNING `+phoneverificationColumns, id))
}
