package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/observability"
	"hopon-identity-service/internal/usecase/passenger"
)

const PassengerClientID = "hopon-passenger-app"
const DriverClientID = "hopon-driver-app"
const RegistrationProofLifetime = 2 * time.Minute

type RegistrationProofRepository struct {
	db     RegistrationDB
	driver bool
}

func NewRegistrationProofRepository(db RegistrationDB) *RegistrationProofRepository {
	return &RegistrationProofRepository{db: db}
}

func NewDriverRegistrationProofRepository(db RegistrationDB) *RegistrationProofRepository {
	return &RegistrationProofRepository{db: db, driver: true}
}
func (r *RegistrationProofRepository) clientID() string {
	if r.driver {
		return DriverClientID
	}
	return PassengerClientID
}
func (r *RegistrationProofRepository) purpose() domain.PhoneVerificationPurpose {
	if r.driver {
		return domain.PhoneVerificationDriverRegistration
	}
	return domain.PhoneVerificationRegistration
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
 WHERE id=$2 AND purpose=$7 AND verified_at IS NOT NULL
 AND consumed_at IS NOT NULL AND expires_at>clock_timestamp()
 AND phone_number=$4 AND verified_at=$5
 ON CONFLICT (otp_session_id) DO NOTHING`, hash[:], verified.SessionID, r.clientID(), verified.PhoneNumber, verified.VerifiedAt, RegistrationProofLifetime.Seconds(), r.purpose())
	if err != nil {
		return "", mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return "", domain.ErrInvalidRegistrationProof
	}
	return proof, nil
}

// Redeem claims a proof in an autocommit statement. No database transaction or
// pooled connection is held while the callback provisions users or calls Keycloak.
// The lease outlives the callback deadline; failed/crashed requests can retry.
func (r *RegistrationProofRepository) Redeem(ctx context.Context, proof string, register func(context.Context, passenger.VerifiedPhoneIdentity) (string, error)) (string, error) {
	if len(proof) != 43 {
		return "", domain.ErrInvalidRegistrationProof
	}
	raw, err := base64.RawURLEncoding.DecodeString(proof)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != proof {
		return "", domain.ErrInvalidRegistrationProof
	}
	hash := sha256.Sum256([]byte(proof))
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	claim := rand.Text()
	finalized := false
	// Also release a claim if its commit succeeded but the response was lost.
	defer func() {
		if finalized {
			return
		}
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		_, cleanupErr := r.db.Exec(cleanup, `UPDATE auth_registration_proofs SET claim_token=NULL,claim_expires_at=NULL
 WHERE proof_hash=$1 AND claim_token=$2 AND consumed_at IS NULL`, hash[:], claim)
		if cleanupErr != nil {
			observability.LogError(cleanup, "registration_proof_release_failed", domain.AtStage("registration_proof_release", mapError(cleanupErr)))
		}
	}()
	var identity passenger.VerifiedPhoneIdentity
	for {
		err = r.db.QueryRow(ctx, `UPDATE auth_registration_proofs
 SET claim_token=$2,claim_expires_at=clock_timestamp()+INTERVAL '45 seconds'
 WHERE proof_hash=$1 AND client_id=$3 AND consumed_at IS NULL AND expires_at>clock_timestamp()
 AND (claim_token IS NULL OR claim_expires_at<=clock_timestamp())
 RETURNING otp_session_id::text,phone_number,verified_at,expires_at`, hash[:], claim, r.clientID()).Scan(&identity.SessionID, &identity.PhoneNumber, &identity.VerifiedAt, &identity.ExpiresAt)
		if err == nil {
			break
		}
		if !errors.Is(mapError(err), domain.ErrNotFound) {
			return "", domain.AtStage("registration_proof_claim", mapError(err))
		}
		var consumed *time.Time
		var valid bool
		err = r.db.QueryRow(ctx, `SELECT consumed_at,client_id=$2 AND expires_at>clock_timestamp()
 FROM auth_registration_proofs WHERE proof_hash=$1`, hash[:], r.clientID()).Scan(&consumed, &valid)
		if errors.Is(mapError(err), domain.ErrNotFound) {
			return "", domain.ErrInvalidRegistrationProof
		}
		if err != nil {
			return "", domain.AtStage("registration_proof_status", mapError(err))
		}
		if consumed != nil {
			return "", domain.ErrRegistrationProofConsumed
		}
		if !valid {
			return "", domain.ErrInvalidRegistrationProof
		}
		// Another live request owns the claim. Wait for completion without holding
		// a row lock or a connection; it will either consume or release the proof.
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", domain.AtStage("registration_proof_wait", ctx.Err())
		case <-timer.C:
		}
	}
	result, err := register(ctx, identity)
	if err != nil {
		return "", err
	}
	if result == "" {
		return "", domain.ErrInvalidStateTransition
	}
	tag, err := r.db.Exec(ctx, `UPDATE auth_registration_proofs SET consumed_at=clock_timestamp()
 WHERE proof_hash=$1 AND claim_token=$2 AND consumed_at IS NULL AND expires_at>clock_timestamp()`, hash[:], claim)
	if err != nil {
		// An autocommit can succeed even if the reply is lost. Recognize only our
		// own completed claim; never rerun the provisioning callback here.
		check, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		var completed bool
		checkErr := r.db.QueryRow(check, `SELECT consumed_at IS NOT NULL AND claim_token=$2
 FROM auth_registration_proofs WHERE proof_hash=$1`, hash[:], claim).Scan(&completed)
		if checkErr == nil && completed {
			finalized = true
			return result, nil
		}
		return "", domain.AtStage("registration_proof_finalize", mapError(err))
	}
	if tag.RowsAffected() != 1 {
		return "", domain.ErrInvalidRegistrationProof
	}
	finalized = true
	return result, nil
}
