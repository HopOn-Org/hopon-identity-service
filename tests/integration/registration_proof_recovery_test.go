package integration

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/passenger"
)

// Simulate a lost database response, with and without a committed write.
type proofFinalizeFailure struct {
	postgres.RegistrationDB
	committed bool
	failed    bool
}

func (db *proofFinalizeFailure) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	if !db.failed && strings.Contains(query, "SET consumed_at=clock_timestamp()") {
		db.failed = true
		if db.committed {
			if _, err := db.RegistrationDB.Exec(ctx, query, args...); err != nil {
				return pgconn.CommandTag{}, err
			}
		}
		return pgconn.CommandTag{}, errors.New("simulated connection interruption")
	}
	return db.RegistrationDB.Exec(ctx, query, args...)
}

func recoveryProof(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	session := randomID(t)
	var verified time.Time
	if err := pool.QueryRow(ctx, `INSERT INTO user_phone_verifications
 (id,phone_number,purpose,otp_verifier,max_attempts,expires_at,consumed_at,verified_at)
 VALUES ($1,'+94770000991','REGISTRATION','test-verifier',3,clock_timestamp()+INTERVAL '5 minutes',clock_timestamp(),clock_timestamp())
 RETURNING verified_at`, session).Scan(&verified); err != nil {
		t.Fatal(err)
	}
	proof, err := postgres.NewRegistrationProofRepository(pool).Issue(ctx, passenger.VerifiedPhoneIdentity{SessionID: session, PhoneNumber: "+94770000991", VerifiedAt: verified})
	if err != nil {
		t.Fatal(err)
	}
	return proof
}

func TestRegistrationProofDoesNotHoldTransactionDuringProvisioning(t *testing.T) {
	pool := internalAuthTestPool(t)
	configuration := pool.Config()
	configuration.MaxConns = 1
	configuration.MinConns = 0
	configuration.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "50ms"
	single, err := pgxpool.NewWithConfig(context.Background(), configuration)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	proof := recoveryProof(t, single)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	id, err := postgres.NewRegistrationProofRepository(single).Redeem(ctx, proof, func(ctx context.Context, _ passenger.VerifiedPhoneIdentity) (string, error) {
		// A remote identity call can be slower than an idle transaction timeout.
		time.Sleep(150 * time.Millisecond)
		// Local provisioning must be able to use even the only pool connection.
		var count int
		if err := single.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
			return "", err
		}
		return "keycloak-id", nil
	})
	if err != nil || id != "keycloak-id" {
		t.Fatalf("registration held a database transaction/connection: %v", err)
	}
}

func TestRegistrationProofRecoversFinalizationFailures(t *testing.T) {
	pool := internalAuthTestPool(t)
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "write failed", true: "commit reply lost"}[committed], func(t *testing.T) {
			proof := recoveryProof(t, pool)
			fault := &proofFinalizeFailure{RegistrationDB: pool, committed: committed}
			repository := postgres.NewRegistrationProofRepository(fault)
			calls := 0
			callback := func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) {
				calls++
				return "keycloak-id", nil
			}
			id, err := repository.Redeem(context.Background(), proof, callback)
			if committed {
				if err != nil || id != "keycloak-id" || calls != 1 {
					t.Fatalf("successful commit was not recovered: %v", err)
				}
			} else {
				if err == nil {
					t.Fatal("database failure was hidden")
				}
				var stage interface{ OperationStage() string }
				if !errors.As(err, &stage) || stage.OperationStage() != "registration_proof_finalize" {
					t.Fatal("failed stage missing")
				}
				id, err = repository.Redeem(context.Background(), proof, callback)
				if err != nil || id != "keycloak-id" {
					t.Fatalf("claim was not released for safe retry: %v", err)
				}
			}
		})
	}
}

func TestRegistrationProofRecoversAbandonedClaimAndRechecksExpiry(t *testing.T) {
	pool := internalAuthTestPool(t)
	ctx := context.Background()
	proof := recoveryProof(t, pool)
	hash := sha256.Sum256([]byte(proof))
	if _, err := pool.Exec(ctx, `UPDATE auth_registration_proofs SET claim_token='abandoned',claim_expires_at=clock_timestamp()-INTERVAL '1 second' WHERE proof_hash=$1`, hash[:]); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if _, err := postgres.NewRegistrationProofRepository(pool).Redeem(ctx, proof, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) {
		calls++
		return "keycloak-id", nil
	}); err != nil || calls != 1 {
		t.Fatalf("abandoned claim was not recoverable: %v", err)
	}
	proof = recoveryProof(t, pool)
	hash = sha256.Sum256([]byte(proof))
	_, err := postgres.NewRegistrationProofRepository(pool).Redeem(ctx, proof, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) {
		_, err := pool.Exec(ctx, `UPDATE auth_registration_proofs SET created_at=clock_timestamp()-INTERVAL '3 minutes',expires_at=clock_timestamp()-INTERVAL '1 second' WHERE proof_hash=$1`, hash[:])
		return "keycloak-id", err
	})
	if !errors.Is(err, domain.ErrInvalidRegistrationProof) {
		t.Fatalf("expired proof authorized completion: %v", err)
	}
}
