package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	apphttp "hopon-identity-service/internal/adapter/inbound/http"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/bootstrap"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/config"
	"hopon-identity-service/internal/platform/database"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
)

// A committed disposable schema allows separate pool connections to exercise
// real row locks. All objects are dropped at cleanup; application tables are untouched.
func internalAuthTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("live PostgreSQL test disabled in short mode")
	}
	_, source, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(source), "..", "..")
	values, readErr := godotenv.Read(filepath.Join(root, ".env"))
	get := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		return values[key]
	}
	if get("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to test internal auth")
	}
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal("cannot read test configuration")
	}
	port, err := strconv.Atoi(get("DB_PORT"))
	if err != nil {
		t.Fatal("invalid DB_PORT")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := database.NewPostgres(ctx, config.DatabaseConfig{Host: get("DB_HOST"), Port: port, Name: get("DB_NAME"), User: get("DB_USER"), Password: get("DB_PASSWORD"), SSLMode: get("DB_SSLMODE")})
	if err != nil {
		t.Fatal("cannot connect to configured PostgreSQL")
	}
	schema := "auth_proof_test_" + strings.ReplaceAll(randomID(t), "-", "")
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("cleanup disposable test schema failed")
		}
		admin.Close()
	})
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal("cannot create disposable schema")
	}
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{schema}.Sanitize()+", public"); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(root, "db", "migrations", "*.up.sql"))
	if err != nil || len(paths) == 0 {
		t.Fatal("cannot locate migrations")
	}
	for _, path := range paths {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply test migration %s failed", filepath.Base(path))
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := admin.Config().Copy()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8
	pool, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot create isolated test pool")
	}
	return pool
}

type authTestIdentityProvider struct {
	mu          sync.Mutex
	byName      map[string]domain.Identity
	byID        map[string]domain.Identity
	created     int
	roleFailure bool
}

func (i *authTestIdentityProvider) EnsureUser(_ context.Context, name string) (domain.Identity, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if value, ok := i.byName[name]; ok {
		return value, nil
	}
	i.created++
	value := domain.Identity{ID: fmt.Sprintf("00000000-0000-0000-0000-%012d", i.created), Username: name, Enabled: true}
	i.byName[name] = value
	i.byID[value.ID] = value
	return value, nil
}
func (i *authTestIdentityProvider) GetUserByID(_ context.Context, id string) (domain.Identity, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	value, ok := i.byID[id]
	if !ok {
		return domain.Identity{}, domain.ErrForbidden
	}
	return value, nil
}
func (i *authTestIdentityProvider) AssignRealmRole(_ context.Context, _ string, role domain.IdentityRole) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if role != domain.IdentityRolePassenger {
		return domain.ErrForbidden
	}
	if i.roleFailure {
		return errors.New("role assignment unavailable")
	}
	return nil
}

// Tests capture generation internally instead of delivering or exposing codes.
type captureInternalGenerator struct {
	mu     sync.Mutex
	source phoneverification.OTPGenerator
	value  string
}

func (g *captureInternalGenerator) Generate() (string, error) {
	code, err := g.source.Generate()
	if err != nil {
		return "", err
	}
	g.mu.Lock()
	g.value = code
	g.mu.Unlock()
	return code, nil
}
func (g *captureInternalGenerator) code() string { g.mu.Lock(); defer g.mu.Unlock(); return g.value }

type rejectSMSDelivery struct{ calls atomic.Int32 }

func (s *rejectSMSDelivery) SendOTP(context.Context, string, string) error {
	s.calls.Add(1)
	return errors.New("SMS must not be sent in store-only mode")
}

func TestInternalAuthProofIntegration(t *testing.T) {
	pool := internalAuthTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	codec, err := security.NewOTPVerifier(strings.Repeat("k", 64))
	if err != nil {
		t.Fatal(err)
	}
	generator := &captureInternalGenerator{source: codec}
	sender := &rejectSMSDelivery{}
	identities := &authTestIdentityProvider{byName: map[string]domain.Identity{}, byID: map[string]domain.Identity{}}
	secret := strings.Repeat("s", 64)
	dependencies := bootstrap.InternalAuthDependencies{
		Pool: pool, InternalToken: secret, RequestOTP: phoneverification.NewRequestOTP(postgres.NewPhoneVerificationRepository(pool), generator, codec), OTPMatcher: codec,
		Register: passenger.NewRegister(postgres.NewPassengerRegistrationStore(pool), identities), Identities: identities, Sender: sender,
	}
	components, err := bootstrap.BuildInternalAuth(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	router := apphttp.NewRouter(apphttp.Dependencies{InternalAuth: components.Handler, InternalAuthenticate: components.Middleware})
	call := func(route string, body map[string]any, want int) map[string]any {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", route, strings.NewReader(string(encoded))).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-HopOn-Internal-Token", secret)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s returned HTTP %d, want %d", route, res.Code, want)
		}
		var value map[string]any
		if json.Unmarshal(res.Body.Bytes(), &value) != nil {
			t.Fatal("invalid internal JSON response")
		}
		return value
	}
	request := func(phone string) (string, string) {
		t.Helper()
		value := call("/internal/auth/otp/request", map[string]any{"phone_number": phone, "client_id": "hopon-passenger-app"}, 200)
		id, _ := value["otp_session_id"].(string)
		code := generator.code()
		if id == "" || len(code) != 6 {
			t.Fatal("request did not generate/store challenge")
		}
		if _, exists := value["otp_code"]; exists {
			t.Fatal("OTP leaked in response")
		}
		return id, code
	}
	verify := func(id, code string, want int) map[string]any {
		return call("/internal/auth/otp/verify", map[string]any{"otp_session_id": id, "otp_code": code, "client_id": "hopon-passenger-app"}, want)
	}
	register := func(proof string, want int) map[string]any {
		return call("/internal/auth/passenger/register", map[string]any{"registration_proof": proof, "first_name": "First", "last_name": "Passenger", "client_id": "hopon-passenger-app"}, want)
	}

	phone := "+94770000201"
	sessionID, code := request(phone)
	wrong := "000000"
	if wrong == code {
		wrong = "000001"
	}
	verify(sessionID, wrong, 401)
	record, err := postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, sessionID)
	if err != nil || record.AttemptCount != 1 {
		t.Fatal("invalid OTP attempt did not commit")
	}
	result := verify(sessionID, code, 200)
	if result["status"] != "NEW" {
		t.Fatal("new passenger was not identified")
	}
	proof, _ := result["registration_proof"].(string)
	if len(proof) != 43 {
		t.Fatal("invalid opaque proof format")
	}
	expectedHash := sha256.Sum256([]byte(proof))
	var storedHash []byte
	var count int
	if err := pool.QueryRow(ctx, `SELECT proof_hash FROM auth_registration_proofs WHERE otp_session_id=$1`, sessionID).Scan(&storedHash); err != nil || string(storedHash) != string(expectedHash[:]) {
		t.Fatal("proof was not stored as SHA-256 hash")
	}
	verify(sessionID, code, 401)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM auth_registration_proofs WHERE otp_session_id=$1`, sessionID).Scan(&count); err != nil || count != 1 {
		t.Fatal("OTP minted multiple proofs")
	}
	registered := register(proof, 200)
	id, _ := registered["keycloak_user_id"].(string)
	if id == "" {
		t.Fatal("registration returned no identity")
	}
	register(proof, 401)
	record, err = postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, sessionID)
	if err != nil || record.VerifiedAt == nil || record.ConsumedAt == nil {
		t.Fatal("OTP verification was not durable")
	}

	sessionID, code = request(phone)
	existing := verify(sessionID, code, 200)
	if existing["status"] != "EXISTING" || existing["keycloak_user_id"] != id || existing["registration_proof"] != nil {
		t.Fatal("existing-account resolution is incorrect")
	}

	// Changing account eligibility blocks both login resolution and proof redemption.
	identities.mu.Lock()
	disabled := identities.byID[id]
	disabled.Enabled = false
	identities.byID[id] = disabled
	identities.mu.Unlock()
	blockedID, blockedCode := request(phone)
	verify(blockedID, blockedCode, 403)
	blocked, err := postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, blockedID)
	if err != nil || blocked.ConsumedAt != nil {
		t.Fatal("eligibility failure consumed OTP")
	}
	identities.mu.Lock()
	disabled.Enabled = true
	identities.byID[id] = disabled
	identities.mu.Unlock()
	verify(blockedID, blockedCode, 200)
	if _, err := pool.Exec(ctx, `UPDATE users SET status='SUSPENDED' WHERE keycloak_user_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	sid, otp := request(phone)
	verify(sid, otp, 403)
	if _, err := pool.Exec(ctx, `UPDATE users SET status='ACTIVE' WHERE keycloak_user_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE passenger_profiles SET status='SUSPENDED' WHERE user_id=(SELECT id FROM users WHERE keycloak_user_id=$1)`, id); err != nil {
		t.Fatal(err)
	}
	verify(sid, otp, 403)
	if _, err := pool.Exec(ctx, `UPDATE passenger_profiles SET status='ACTIVE' WHERE user_id=(SELECT id FROM users WHERE keycloak_user_id=$1)`, id); err != nil {
		t.Fatal(err)
	}

	// A failed role mapping leaves the proof unconsumed and local provisioning recoverable.
	sid, otp = request("+94770000202")
	pending := verify(sid, otp, 200)
	pendingProof := pending["registration_proof"].(string)
	identities.mu.Lock()
	identities.roleFailure = true
	beforeCreates := identities.created
	identities.mu.Unlock()
	register(pendingProof, 503)
	identities.mu.Lock()
	identities.roleFailure = false
	identities.mu.Unlock()
	register(pendingProof, 200)
	identities.mu.Lock()
	afterCreates := identities.created
	identities.mu.Unlock()
	if afterCreates != beforeCreates+1 {
		t.Fatal("retry duplicated Keycloak provisioning")
	}
	register(pendingProof, 401)

	// Failed proof insertion rolls back successful OTP consumption as one unit.
	const failurePhone = "+94770000203"
	if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_test_auth_proof() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.phone_number='+94770000203' THEN RAISE EXCEPTION 'test insertion failure'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER reject_test_auth_proof BEFORE INSERT ON auth_registration_proofs FOR EACH ROW EXECUTE FUNCTION reject_test_auth_proof()`); err != nil {
		t.Fatal("cannot install test-only trigger")
	}
	sid, otp = request(failurePhone)
	verify(sid, otp, 503)
	record, err = postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, sid)
	if err != nil || record.ConsumedAt != nil || record.VerifiedAt != nil {
		t.Fatal("proof failure left OTP consumed")
	}
	if _, err := pool.Exec(ctx, `DROP TRIGGER reject_test_auth_proof ON auth_registration_proofs; DROP FUNCTION reject_test_auth_proof()`); err != nil {
		t.Fatal(err)
	}
	recovered := verify(sid, otp, 200)
	if recovered["status"] != "NEW" {
		t.Fatal("verification could not recover after proof failure")
	}

	// Even an injected sender must never be called in store-only mode.
	storedID, storedCode := request("+94770000204")
	stored, err := postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, storedID)
	if err != nil || !codec.Matches(stored.PhoneNumber, stored.Purpose, storedCode, stored.OTPVerifier) || stored.ConsumedAt != nil || stored.VerifiedAt != nil {
		t.Fatal("store-only request did not persist an unverified HMAC challenge")
	}
	if sender.calls.Load() != 0 {
		t.Fatal("store-only request invoked SMS sender")
	}
	dependencies.Sender = nil
	withoutSMS, err := bootstrap.BuildInternalAuth(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/internal/auth/otp/request", strings.NewReader(`{"phone_number":"+94770000205","client_id":"hopon-passenger-app"}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	withoutSMS.Handler.RequestOTP(res, req)
	if res.Code != 200 {
		t.Fatal("store-only request requires an SMS sender")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_phone_verifications WHERE phone_number='+94770000205'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("store-only request without sender did not create a challenge")
	}

	proofs := postgres.NewRegistrationProofRepository(pool)
	sid, otp = request("+94770000206")
	newProof := verify(sid, otp, 200)["registration_proof"].(string)
	// Unique OTP reference prevents issuance through a second server-side call too.
	record, err = postgres.NewPhoneVerificationRepository(pool).GetByID(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proofs.Issue(ctx, passenger.VerifiedPhoneIdentity{SessionID: sid, PhoneNumber: record.PhoneNumber, VerifiedAt: *record.VerifiedAt}); !errors.Is(err, domain.ErrInvalidRegistrationProof) {
		t.Fatal("same OTP issued another proof")
	}
	// Proof expiry is independent after successful verification. No OTP is verified again.
	if _, err := pool.Exec(ctx, `UPDATE user_phone_verifications SET expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, sid); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("provisioning failed")
	if _, err := proofs.Redeem(ctx, newProof, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) { return "", sentinel }); !errors.Is(err, sentinel) {
		t.Fatal("callback failure was not preserved")
	}
	var calls atomic.Int32
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := proofs.Redeem(ctx, newProof, func(_ context.Context, verified passenger.VerifiedPhoneIdentity) (string, error) {
				calls.Add(1)
				if verified.SessionID != sid || verified.PhoneNumber != "+94770000206" {
					return "", errors.New("wrong proof identity")
				}
				return id, nil
			})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, domain.ErrRegistrationProofConsumed) {
			t.Fatalf("unexpected concurrent redemption failure: %v", err)
		}
	}
	if successes != 1 || calls.Load() != 1 {
		t.Fatal("concurrent proof redemption ran provisioning more than once")
	}

	sid, otp = request("+94770000207")
	expiredProof := verify(sid, otp, 200)["registration_proof"].(string)
	expiredHash := sha256.Sum256([]byte(expiredProof))
	if _, err := pool.Exec(ctx, `UPDATE auth_registration_proofs SET created_at=clock_timestamp()-INTERVAL '3 minutes',expires_at=clock_timestamp()-INTERVAL '1 second' WHERE proof_hash=$1`, expiredHash[:]); err != nil {
		t.Fatal(err)
	}
	invoked := false
	if _, err := proofs.Redeem(ctx, expiredProof, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) { invoked = true; return id, nil }); !errors.Is(err, domain.ErrInvalidRegistrationProof) || invoked {
		t.Fatal("expired proof authorized registration")
	}
	for _, bad := range []string{"", strings.Repeat("x", 43), newProof + "x"} {
		if _, err := proofs.Redeem(ctx, bad, func(context.Context, passenger.VerifiedPhoneIdentity) (string, error) { return id, nil }); !errors.Is(err, domain.ErrInvalidRegistrationProof) {
			t.Fatal("invalid proof accepted")
		}
	}
	// An existing user without a passenger profile receives a proof. Recheck
	// Keycloak status when redeeming it, not only when the OTP was verified.
	partialIdentity, err := identities.EnsureUser(ctx, "existing-user-without-passenger")
	if err != nil {
		t.Fatal(err)
	}
	partialPhone := "+94770000208"
	verifiedAt := time.Now().Add(-time.Minute)
	if _, err := postgres.NewUserRepository(pool).Create(ctx, domain.User{KeycloakUserID: partialIdentity.ID, PhoneNumber: &partialPhone, PhoneVerifiedAt: &verifiedAt, FirstName: "Existing", LastName: "User", Status: domain.UserStatusActive}); err != nil {
		t.Fatal(err)
	}
	sid, otp = request(partialPhone)
	partialResult := verify(sid, otp, 200)
	if partialResult["status"] != "NEW" {
		t.Fatal("existing user without passenger did not receive a proof")
	}
	partialProof := partialResult["registration_proof"].(string)
	identities.mu.Lock()
	partialIdentity.Enabled = false
	identities.byID[partialIdentity.ID] = partialIdentity
	identities.mu.Unlock()
	register(partialProof, 403)
	identities.mu.Lock()
	partialIdentity.Enabled = true
	identities.byID[partialIdentity.ID] = partialIdentity
	identities.mu.Unlock()
	if completed := register(partialProof, 200); completed["keycloak_user_id"] != partialIdentity.ID {
		t.Fatal("partial registration created another identity")
	}

	sid, otp = request("+94770000209")
	if _, err := pool.Exec(ctx, `UPDATE user_phone_verifications SET expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, sid); err != nil {
		t.Fatal(err)
	}
	verify(sid, otp, 401)
	sid, otp = request("+94770000210")
	wrong = "000000"
	if wrong == otp {
		wrong = "000001"
	}
	for attempt := 0; attempt < 3; attempt++ {
		verify(sid, wrong, 401)
	}
	verify(sid, otp, 429)
	if sender.calls.Load() != 0 {
		t.Fatal("SMS was sent during store-only tests")
	}
	t.Log("store-only OTP requests, internal API, atomic proof issuance, eligibility, retry, expiry and concurrent proof redemption passed")
}

func (i *authTestIdentityProvider) SyncPassengerProfile(_ context.Context, account domain.User) error {
	return nil
}
