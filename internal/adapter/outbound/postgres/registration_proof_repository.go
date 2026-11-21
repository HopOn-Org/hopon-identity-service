package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
)

const PassengerClientID = "hopon-passenger-app"
const RegistrationProofLifetime = 2 * time.Minute

type RegistrationProofRepository struct{ db RegistrationDB }

func NewRegistrationProofRepository(db RegistrationDB) *RegistrationProofRepository {
	return &RegistrationProofRepository{db: db}
}

// Issue must run in the same transaction as authoritative one-time OTP
// verification. The insert rechecks stored evidence; one session permits one proof.
func (r *RegistrationProofRepository) Issue(ctx context.Context, verified passenger.VerifiedPhoneIdentity) (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	proof := base64.RawURLEncoding.EncodeToString(random)
	hash := sha256.Sum256([]byte(proof))
	tag, err := r.db.Exec(ctx, `INSERT INTO auth_registration_proofs
 (proof_hash,otp_session_id,phone_number,client_id,verified_at,expires_at)
 SELECT $1,id,phone_number,$3,verified_at,clock_timestamp()+make_interval(secs => $6)
 FROM user_phone_verifications
 WHERE id=$2 AND purpose='REGISTRATION' AND verified_at IS NOT NULL
 AND consumed_at IS NOT NULL AND expires_at>clock_timestamp()
 AND phone_number=$4 AND verified_at=$5
 ON CONFLICT (otp_session_id) DO NOTHING`, hash[:], verified.SessionID, PassengerClientID, verified.PhoneNumber, verified.VerifiedAt, RegistrationProofLifetime.Seconds())
	if err != nil {
		return "", mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return "", domain.ErrInvalidRegistrationProof
	}
	return proof, nil
}

// Redeem serializes uses of a proof. Provisioning uses its own durable
// transactions; callback failures roll back proof consumption for safe retries.
func (r *RegistrationProofRepository) Redeem(ctx context.Context, proof string, register func(context.Context, passenger.VerifiedPhoneIdentity) (string, error)) (string, error) {
	if len(proof) != 43 {
		return "", domain.ErrInvalidRegistrationProof
	}
	raw, err := base64.RawURLEncoding.DecodeString(proof)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != proof {
		return "", domain.ErrInvalidRegistrationProof
	}
	hash := sha256.Sum256([]byte(proof))
	var result string
	err = WithTransaction(ctx, r.db, func(db DBTX) error {
		var identity passenger.VerifiedPhoneIdentity
		var clientID string
		var consumed *time.Time
		err := db.QueryRow(ctx, `SELECT otp_session_id::text,phone_number,client_id,verified_at,expires_at,consumed_at
   FROM auth_registration_proofs WHERE proof_hash=$1 FOR UPDATE`, hash[:]).Scan(&identity.SessionID, &identity.PhoneNumber, &clientID, &identity.VerifiedAt, &identity.ExpiresAt, &consumed)
		if err != nil {
			mapped := mapError(err)
			if mapped == domain.ErrNotFound {
				return domain.ErrInvalidRegistrationProof
			}
			return mapped
		}
		if clientID != PassengerClientID {
			return domain.ErrInvalidRegistrationProof
		}
		if consumed != nil {
			return domain.ErrRegistrationProofConsumed
		}
		var valid bool
		if err := db.QueryRow(ctx, `SELECT $1::timestamptz>clock_timestamp()`, identity.ExpiresAt).Scan(&valid); err != nil {
			return mapError(err)
		}
		if !valid {
			return domain.ErrInvalidRegistrationProof
		}
		result, err = register(ctx, identity)
		if err != nil {
			return err
		}
		if result == "" {
			return domain.ErrInvalidStateTransition
		}
		tag, err := db.Exec(ctx, `UPDATE auth_registration_proofs SET consumed_at=clock_timestamp()
   WHERE proof_hash=$1 AND consumed_at IS NULL AND expires_at>clock_timestamp()`, hash[:])
		if err != nil {
			return mapError(err)
		}
		if tag.RowsAffected() != 1 {
			return domain.ErrInvalidRegistrationProof
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return result, nil
}
