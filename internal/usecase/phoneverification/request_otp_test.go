package phoneverification

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/security"
)

type sessionCreatorStub struct {
	mu     sync.Mutex
	stored []domain.PhoneVerification
	err    error
}

func (s *sessionCreatorStub) Create(_ context.Context, v domain.PhoneVerification) (domain.PhoneVerification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return domain.PhoneVerification{}, s.err
	}
	v.ID = "session-id"
	s.stored = append(s.stored, v)
	return v, nil
}

type generatorStub struct {
	code  string
	err   error
	calls int
}

func (g *generatorStub) Generate() (string, error) { g.calls++; return g.code, g.err }

type hasherStub struct{ err error }

func (h hasherStub) Hash(string, domain.PhoneVerificationPurpose, string) (string, error) {
	return "", h.err
}

func TestRequestOTPStoresVerifierAndPolicy(t *testing.T) {
	store := &sessionCreatorStub{}
	codec, err := security.NewOTPVerifier(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	generator := &generatorStub{code: "001234"}
	uc := NewRequestOTP(store, generator, codec)
	now := time.Date(2026, 11, 17, 1, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	issued, err := uc.Execute(context.Background(), "+94771234567")
	if err != nil {
		t.Fatal(err)
	}
	if issued.Code != "001234" || issued.SessionID == "" || issued.MaxAttempts != 3 || !issued.ExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Fatal("incorrect challenge result or policy")
	}
	if len(store.stored) != 1 {
		t.Fatal("session not stored")
	}
	session := store.stored[0]
	if session.OTPVerifier == issued.Code || !codec.Matches(session.PhoneNumber, session.Purpose, issued.Code, session.OTPVerifier) {
		t.Fatal("stored verifier does not match the generated code")
	}
	if session.Purpose != domain.PhoneVerificationRegistration || session.AttemptCount != 0 || session.ConsumedAt != nil || session.VerifiedAt != nil || session.UserID != nil {
		t.Fatal("challenge incorrectly initialized")
	}
	if session.IsExpired(issued.ExpiresAt.Add(-time.Nanosecond)) || !session.IsExpired(issued.ExpiresAt) {
		t.Fatal("incorrect expiry boundary")
	}
	encoded, err := json.Marshal(issued)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), issued.Code) || strings.Contains(string(encoded), session.OTPVerifier) {
		t.Fatal("issued result exposed code or verifier through JSON")
	}
}

func TestRequestOTPRejectsInvalidPhoneBeforeGeneration(t *testing.T) {
	store := &sessionCreatorStub{}
	generator := &generatorStub{code: "123456"}
	uc := NewRequestOTP(store, generator, hasherStub{})
	for _, phone := range []string{"", "0771234567", "94771234567", "+0123456", "+94 771234567", "+1234567890123456", " +94771234567"} {
		if _, err := uc.Execute(context.Background(), phone); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("accepted invalid phone format %q", phone)
		}
	}
	if generator.calls != 0 || len(store.stored) != 0 {
		t.Fatal("invalid input caused side effects")
	}
}

func TestRequestOTPFailuresDoNotReturnCode(t *testing.T) {
	for _, failure := range []string{"generate", "hash", "store", "cancelled"} {
		t.Run(failure, func(t *testing.T) {
			store := &sessionCreatorStub{}
			generator := &generatorStub{code: "123456"}
			sentinel := errors.New("dependency unavailable")
			codec, _ := security.NewOTPVerifier(strings.Repeat("k", 32))
			var hasher OTPHasher = codec
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch failure {
			case "generate":
				generator.err = sentinel
			case "hash":
				hasher = hasherStub{err: sentinel}
			case "store":
				store.err = sentinel
			case "cancelled":
				cancel()
				sentinel = context.Canceled
			}
			issued, err := NewRequestOTP(store, generator, hasher).Execute(ctx, "+94771234567")
			if !errors.Is(err, sentinel) || issued.Code != "" || issued.SessionID != "" {
				t.Fatal("failure exposed an unpersisted challenge")
			}
			if len(store.stored) != 0 {
				t.Fatal("failed request persisted a session")
			}
		})
	}
}

func TestRequestOTPConcurrentGeneration(t *testing.T) {
	store := &sessionCreatorStub{}
	codec, _ := security.NewOTPVerifier(strings.Repeat("k", 32))
	uc := NewRequestOTP(store, codec, codec)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			issued, err := uc.Execute(context.Background(), "+94771234567")
			if err != nil || len(issued.Code) != 6 {
				t.Error("concurrent generation failed")
			}
		}()
	}
	wg.Wait()
	if len(store.stored) != 20 {
		t.Fatal("concurrent requests lost session inserts")
	}
	// Duplicate phone requests currently create independent challenges. Resend
	// cooldown/supersession and request throttling are intentionally separate.
}
