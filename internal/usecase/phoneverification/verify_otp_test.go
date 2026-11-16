package phoneverification

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/security"
)

type verificationRepo struct {
	PhoneVerificationRepository
	record            domain.PhoneVerification
	readErr, writeErr error
}

func (r *verificationRepo) GetByIDForUpdate(_ context.Context, id string) (domain.PhoneVerification, error) {
	if r.readErr != nil {
		return domain.PhoneVerification{}, r.readErr
	}
	if id != r.record.ID {
		return domain.PhoneVerification{}, domain.ErrNotFound
	}
	return r.record, nil
}
func (r *verificationRepo) IncrementAttempts(context.Context, string) (domain.PhoneVerification, error) {
	if r.writeErr != nil {
		return domain.PhoneVerification{}, r.writeErr
	}
	if r.record.IsConsumed() {
		return domain.PhoneVerification{}, domain.ErrNotFound
	}
	r.record.AttemptCount++
	return r.record, nil
}
func (r *verificationRepo) IncrementRegistrationAttempts(context.Context, string) (domain.PhoneVerification, error) {
	if r.writeErr != nil {
		return domain.PhoneVerification{}, r.writeErr
	}
	r.record.AttemptCount++
	return r.record, nil
}
func (r *verificationRepo) Consume(context.Context, string) (domain.PhoneVerification, error) {
	if r.writeErr != nil {
		return domain.PhoneVerification{}, r.writeErr
	}
	now := time.Now().Add(-time.Second)
	r.record.VerifiedAt = &now
	r.record.ConsumedAt = &now
	return r.record, nil
}

type verificationStore struct {
	mu                 sync.Mutex
	repo               verificationRepo
	failCommit         bool
	commits, rollbacks int
}

func (s *verificationStore) Within(_ context.Context, fn func(PhoneVerificationRepository) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.repo.record
	err := fn(&s.repo)
	if err == nil && s.failCommit {
		err = errors.New("commit failed")
	}
	if err != nil {
		s.repo.record = before
		s.rollbacks++
		return err
	}
	s.commits++
	return nil
}
func otpFixture(t *testing.T) (*VerifyOTP, *verificationStore) {
	t.Helper()
	matcher, err := security.NewOTPVerifier(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := matcher.Hash("+94771234567", domain.PhoneVerificationRegistration, "123456")
	if err != nil {
		t.Fatal(err)
	}
	store := &verificationStore{repo: verificationRepo{record: domain.PhoneVerification{ID: "session", PhoneNumber: "+94771234567", Purpose: domain.PhoneVerificationRegistration, OTPVerifier: stored, MaxAttempts: 3, ExpiresAt: time.Now().Add(time.Hour)}}}
	return NewVerifyOTP(store, matcher), store
}

func TestVerifyOTPConsumesOnceAndAllowsRegistrationResume(t *testing.T) {
	uc, store := otpFixture(t)
	input := VerifyInput{SessionID: "session", Code: "123456"}
	verified, err := uc.Execute(context.Background(), input)
	if err != nil || verified.SessionID != "session" || verified.PhoneNumber != "+94771234567" || verified.VerifiedAt.IsZero() {
		t.Fatalf("verify: %v", err)
	}
	if store.repo.record.VerifiedAt == nil || store.repo.record.ConsumedAt == nil {
		t.Fatal("OTP not marked verified and consumed")
	}
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrOTPAlreadyUsed) {
		t.Fatal("one-time OTP reused")
	}
	resumed, err := uc.VerifyRegistration(context.Background(), "session", "123456")
	if err != nil || resumed.SessionID != verified.SessionID || !resumed.VerifiedAt.Equal(verified.VerifiedAt) {
		t.Fatalf("same registration cannot resume: %v", err)
	}
	store.repo.record.Purpose = domain.PhoneVerificationPhoneChange
	if _, err := uc.VerifyRegistration(context.Background(), "session", "123456"); !errors.Is(err, domain.ErrOTPInvalid) {
		t.Fatal("registration retry authorized another purpose")
	}
}

func TestWrongOTPsCommitAttemptsAndLockOut(t *testing.T) {
	uc, store := otpFixture(t)
	for i := int16(1); i <= 3; i++ {
		if _, err := uc.Execute(context.Background(), VerifyInput{"session", "000000"}); !errors.Is(err, domain.ErrOTPInvalid) {
			t.Fatal("incorrect code accepted")
		}
		if store.repo.record.AttemptCount != i || store.rollbacks != 0 {
			t.Fatal("invalid-code error rolled back attempt count")
		}
	}
	if _, err := uc.Execute(context.Background(), VerifyInput{"session", "123456"}); !errors.Is(err, domain.ErrOTPAttemptsExceeded) {
		t.Fatal("exhausted session accepted correct code")
	}
}

func TestRegistrationResumeStillLimitsWrongGuesses(t *testing.T) {
	uc, store := otpFixture(t)
	if _, err := uc.VerifyRegistration(context.Background(), "session", "123456"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := uc.VerifyRegistration(context.Background(), "session", "000000"); !errors.Is(err, domain.ErrOTPInvalid) {
			t.Fatal("wrong resume code accepted")
		}
	}
	if store.repo.record.AttemptCount != 3 {
		t.Fatal("consumed-session guesses were not counted")
	}
	if _, err := uc.VerifyRegistration(context.Background(), "session", "123456"); !errors.Is(err, domain.ErrOTPAttemptsExceeded) {
		t.Fatal("consumed session bypassed attempt limit")
	}
}

func TestOTPValidationFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*verificationStore)
		input  VerifyInput
		want   error
	}{
		{"missing session", func(*verificationStore) {}, VerifyInput{"", "123456"}, domain.ErrOTPInvalid},
		{"unknown session", func(*verificationStore) {}, VerifyInput{"unknown", "123456"}, domain.ErrOTPInvalid},
		{"invalid session ID", func(s *verificationStore) { s.repo.readErr = domain.ErrInvalidInput }, VerifyInput{"bad", "123456"}, domain.ErrOTPInvalid},
		{"expired", func(s *verificationStore) { s.repo.record.ExpiresAt = time.Now().Add(-time.Second) }, VerifyInput{"session", "123456"}, domain.ErrOTPExpired},
		{"wrong purpose", func(s *verificationStore) { s.repo.record.Purpose = domain.PhoneVerificationPhoneChange }, VerifyInput{"session", "123456"}, domain.ErrOTPInvalid},
		{"inconsistent consumed state", func(s *verificationStore) { now := time.Now(); s.repo.record.ConsumedAt = &now }, VerifyInput{"session", "123456"}, domain.ErrOTPAlreadyUsed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc, store := otpFixture(t)
			tc.change(store)
			if _, err := uc.Execute(context.Background(), tc.input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if store.repo.record.AttemptCount != 0 {
				t.Fatal("non-comparison failure changed attempts")
			}
		})
	}
}

func TestOTPPersistenceFailureReturnsNoVerifiedIdentity(t *testing.T) {
	for _, failure := range []string{"read", "consume", "attempt", "commit"} {
		t.Run(failure, func(t *testing.T) {
			uc, store := otpFixture(t)
			sentinel := errors.New("database unavailable")
			code := "123456"
			switch failure {
			case "read":
				store.repo.readErr = sentinel
			case "consume":
				store.repo.writeErr = sentinel
			case "attempt":
				store.repo.writeErr = sentinel
				code = "000000"
			case "commit":
				store.failCommit = true
			}
			verified, err := uc.Execute(context.Background(), VerifyInput{"session", code})
			if err == nil || verified.SessionID != "" || store.repo.record.IsConsumed() {
				t.Fatal("database failure produced a trusted identity")
			}
		})
	}
}

func TestConcurrentWrongOTPsCannotExceedAttemptLimit(t *testing.T) {
	uc, store := otpFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := uc.Execute(context.Background(), VerifyInput{"session", "000000"})
			if !errors.Is(err, domain.ErrOTPInvalid) && !errors.Is(err, domain.ErrOTPAttemptsExceeded) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if store.repo.record.AttemptCount != 3 {
		t.Fatal("concurrent attempts bypassed limit")
	}
}

func TestConcurrentCorrectOTPIsConsumedOnce(t *testing.T) {
	uc, _ := otpFixture(t)
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := uc.Execute(context.Background(), VerifyInput{"session", "123456"})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, domain.ErrOTPAlreadyUsed) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("consumed OTP %d times, want 1", successes)
	}
}
