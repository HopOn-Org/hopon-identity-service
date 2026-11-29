package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"

	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/config"
	"hopon-identity-service/internal/platform/database"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
	vehiclecase "hopon-identity-service/internal/usecase/vehicle"
)

func TestPostgresRepositories(t *testing.T) {
	if testing.Short() {
		t.Skip("live PostgreSQL test disabled in short mode")
	}
	_, source, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(source), "..", "..")
	values, readErr := godotenv.Read(filepath.Join(root, ".env"))
	get := func(key string) string {
		if v, ok := os.LookupEnv(key); ok {
			return v
		}
		return values[key]
	}
	if get("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to test in an isolated database schema")
	}
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal("cannot parse .env")
	}
	port, err := strconv.Atoi(get("DB_PORT"))
	if err != nil {
		t.Fatal("invalid DB_PORT")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := database.NewPostgres(ctx, config.DatabaseConfig{
		Host: get("DB_HOST"), Port: port, Name: get("DB_NAME"), User: get("DB_USER"), Password: get("DB_PASSWORD"), SSLMode: get("DB_SSLMODE"),
	})
	if err != nil {
		t.Fatal("cannot connect to configured PostgreSQL instance")
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := tx.Rollback(cleanup); err != nil {
			t.Errorf("rollback test schema: %v", err)
		}
	}()
	schema := "repository_test_" + randomID(t)[:8]
	if _, err := tx.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{schema}.Sanitize()+", public"); err != nil {
		t.Fatal(err)
	}
	migrations, err := filepath.Glob(filepath.Join(root, "db", "migrations", "*.up.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatal("cannot locate migrations")
	}
	for _, path := range migrations {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(path), err)
		}
	}
	// Expected constraint violations run in savepoints so PostgreSQL does not
	// leave the outer test transaction aborted.
	expectError := func(want error, fn func(postgres.DBTX) error) {
		t.Helper()
		if err := postgres.WithTransaction(ctx, tx, fn); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	users := postgres.NewUserRepository(tx)
	user, err := users.Create(ctx, domain.User{KeycloakUserID: randomID(t), FirstName: "Test", LastName: "User", Status: domain.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if user.ID == "" || user.CreatedAt.IsZero() || user.UpdatedAt.IsZero() || user.PhoneNumber != nil {
		t.Fatal("incorrect generated or nullable user fields")
	}
	found, err := users.GetByKeycloakID(ctx, user.KeycloakUserID)
	if err != nil || found.ID != user.ID {
		t.Fatalf("Keycloak lookup failed: %v", err)
	}
	expectError(domain.ErrAlreadyExists, func(db postgres.DBTX) error { _, err := postgres.NewUserRepository(db).Create(ctx, user); return err })
	expectError(domain.ErrInvalidInput, func(db postgres.DBTX) error {
		_, err := postgres.NewUserRepository(db).GetByID(ctx, "not-a-uuid")
		return err
	})
	if _, err := users.GetByID(ctx, randomID(t)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing user must return ErrNotFound")
	}
	phone := "+94771234567"
	now := time.Now().UTC().Truncate(time.Microsecond)
	user.PhoneNumber = &phone
	user.PhoneVerifiedAt = &now
	user, err = users.Update(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	found, err = users.GetByVerifiedPhone(ctx, phone)
	if err != nil || found.ID != user.ID {
		t.Fatalf("verified phone lookup: %v", err)
	}
	duplicate := domain.User{KeycloakUserID: randomID(t), PhoneNumber: &phone, PhoneVerifiedAt: &now, Status: domain.UserStatusActive}
	expectError(domain.ErrPhoneAlreadyVerified, func(db postgres.DBTX) error {
		_, err := postgres.NewUserRepository(db).Create(ctx, duplicate)
		return err
	})
	if _, err := tx.Exec(ctx, "UPDATE users SET first_name=NULL, last_name=NULL WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	found, err = users.GetByID(ctx, user.ID)
	if err != nil || found.FirstName != "" || found.LastName != "" {
		t.Fatalf("nullable names: %v", err)
	}

	passengers := postgres.NewPassengerRepository(tx)
	passenger, err := passengers.Create(ctx, domain.PassengerProfile{UserID: user.ID, Status: domain.PassengerStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := passengers.GetByUserID(ctx, user.ID); err != nil || p.ID != passenger.ID {
		t.Fatalf("passenger lookup: %v", err)
	}
	passenger.Status = domain.PassengerStatusSuspended
	if p, err := passengers.Update(ctx, passenger); err != nil || p.Status != domain.PassengerStatusSuspended {
		t.Fatalf("passenger update: %v", err)
	}
	drivers := postgres.NewDriverRepository(tx)
	driver, err := drivers.Create(ctx, domain.DriverProfile{UserID: user.ID, VerificationStatus: domain.VerificationPending})
	if err != nil {
		t.Fatal(err)
	}
	if d, err := drivers.GetByUserID(ctx, user.ID); err != nil || d.ID != driver.ID || d.LicenseExpiry != nil {
		t.Fatalf("driver lookup: %v", err)
	}
	license := "TEST-LICENSE"
	expiry := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	driver.LicenseNumber = &license
	driver.LicenseExpiry = &expiry
	driver.VerificationStatus = domain.VerificationApproved
	driver.ReviewedBy = &user.ID
	driver.ReviewedAt = &now
	if d, err := drivers.Update(ctx, driver); err != nil || d.LicenseExpiry == nil || !d.LicenseExpiry.Equal(expiry) || d.ReviewedBy == nil || *d.ReviewedBy != user.ID {
		t.Fatalf("driver DATE/reviewer update: %v", err)
	}

	catalog := vehiclecase.NewCatalogService(postgres.NewVehicleCatalogRepository(tx))
	mini, err := catalog.Create(ctx, vehiclecase.CatalogInput{Code: "mini_flex", Name: "Mini Flex"})
	if err != nil || mini.Code != "MINI_FLEX" {
		t.Fatalf("create catalog type: %v", err)
	}
	if _, err := catalog.Update(ctx, mini.ID, vehiclecase.CatalogInput{Code: "MINI_FLEX", Name: "Mini Flex Updated"}); err != nil {
		t.Fatal(err)
	}
	if entries, err := catalog.List(ctx); err != nil || len(entries) != 5 {
		t.Fatalf("list catalog: %v", err)
	}
	if _, err := catalog.Update(ctx, 2147483647, vehiclecase.CatalogInput{Code: "MISSING", Name: "Missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing catalog entry: %v", err)
	}
	expectError(domain.ErrAlreadyExists, func(db postgres.DBTX) error {
		_, err := postgres.NewVehicleCatalogRepository(db).Create(ctx, vehiclecase.CatalogInput{Code: "MINI_FLEX", Name: "Duplicate"})
		return err
	})
	vehicles := postgres.NewVehicleRepository(tx)
	vehicle, err := vehicles.Create(ctx, domain.Vehicle{DriverID: driver.ID, RegistrationNumber: "ABC1234", VehicleType: domain.VehicleTypeCar, Make: "Test", Model: "Model", VerificationStatus: domain.VerificationPending})
	if err != nil {
		t.Fatal(err)
	}
	var catalogCode string
	if err := tx.QueryRow(ctx, `SELECT v.code FROM driver_vehicle dv JOIN vehicles v ON v.id = dv.vehicle_type_id WHERE dv.id=$1 AND dv.driver_id=$2`, vehicle.ID, driver.ID).Scan(&catalogCode); err != nil || catalogCode != "CAR" {
		t.Fatalf("driver vehicle catalog relationship: code=%q err=%v", catalogCode, err)
	}
	if v, err := vehicles.GetByRegistrationNumber(ctx, "ABC1234"); err != nil || v.ID != vehicle.ID {
		t.Fatalf("registration lookup: %v", err)
	}
	vehicle.VehicleType = domain.VehicleType(mini.Code)
	vehicle.VerificationStatus = domain.VerificationApproved
	if v, err := vehicles.Update(ctx, vehicle); err != nil || !v.IsApproved() {
		t.Fatalf("vehicle update: %v", err)
	}

	listed, err := vehiclecase.NewListRegistered(vehicles).Execute(ctx, user.KeycloakUserID, "", 20, 0)
	if err != nil || len(listed) != 1 {
		t.Fatalf("registered vehicles: count=%d err=%v", len(listed), err)
	}
	if listed[0].ID != vehicle.ID || listed[0].Driver.ID != driver.ID || listed[0].Driver.FirstName != user.FirstName || listed[0].Driver.LastName != user.LastName || listed[0].VehicleType != mini.Code || listed[0].VehicleTypeName != "Mini Flex Updated" {
		t.Fatalf("registered vehicle joins: %+v", listed[0])
	}
	if pending, err := vehicles.ListRegistered(ctx, user.KeycloakUserID, domain.VerificationPending, 20, 0); err != nil || len(pending) != 0 {
		t.Fatalf("registered vehicle status filter: %v", err)
	}
	if page, err := vehicles.ListRegistered(ctx, user.KeycloakUserID, "", 20, 1); err != nil || len(page) != 0 {
		t.Fatalf("registered vehicle pagination: %v", err)
	}
	if vs, err := vehicles.ListByDriverID(ctx, driver.ID, 10, 0); err != nil || len(vs) != 1 {
		t.Fatalf("vehicle list: %v", err)
	}
	if vs, err := vehicles.ListByDriverID(ctx, driver.ID, 10, 1); err != nil || len(vs) != 0 {
		t.Fatalf("vehicle pagination: %v", err)
	}
	if _, err := vehicles.ListByDriverID(ctx, driver.ID, 101, 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("accepted unbounded list")
	}
	expectError(domain.ErrAlreadyExists, func(db postgres.DBTX) error {
		_, err := postgres.NewVehicleRepository(db).Create(ctx, vehicle)
		return err
	})
	invalidVehicle := vehicle
	invalidVehicle.RegistrationNumber = "ab-123"
	expectError(domain.ErrInvalidInput, func(db postgres.DBTX) error {
		_, err := postgres.NewVehicleRepository(db).Create(ctx, invalidVehicle)
		return err
	})
	invalidVehicle.RegistrationNumber = "ABC9999"
	invalidVehicle.DriverID = randomID(t)
	expectError(domain.ErrInvalidInput, func(db postgres.DBTX) error {
		_, err := postgres.NewVehicleRepository(db).Create(ctx, invalidVehicle)
		return err
	})

	driverDocs := postgres.NewDriverDocumentRepository(tx)
	doc, err := driverDocs.Create(ctx, domain.DriverDocument{DriverID: driver.ID, DocumentType: domain.DriverDocumentLicense, StorageKey: "test/license", VerificationStatus: domain.VerificationPending})
	if err != nil {
		t.Fatal(err)
	}
	doc.VerificationStatus = domain.VerificationApproved
	doc.ExpiresAt = &expiry
	doc.ReviewedBy = &user.ID
	if d, err := driverDocs.Update(ctx, doc); err != nil || !d.IsApproved() || d.ExpiresAt == nil || !d.ExpiresAt.Equal(expiry) {
		t.Fatalf("driver document update: %v", err)
	}
	if ds, err := driverDocs.ListByDriverID(ctx, driver.ID, 10, 0); err != nil || len(ds) != 1 {
		t.Fatalf("driver document list: %v", err)
	}
	vehicleDocs := postgres.NewVehicleDocumentRepository(tx)
	vdoc, err := vehicleDocs.Create(ctx, domain.VehicleDocument{VehicleID: vehicle.ID, DocumentType: domain.VehicleDocumentInsurance, StorageKey: "test/insurance", VerificationStatus: domain.VerificationPending})
	if err != nil {
		t.Fatal(err)
	}
	vdoc.VerificationStatus = domain.VerificationApproved
	vdoc.ExpiresAt = &expiry
	if d, err := vehicleDocs.Update(ctx, vdoc); err != nil || !d.IsApproved() {
		t.Fatalf("vehicle document update: %v", err)
	}
	if ds, err := vehicleDocs.ListByVehicleID(ctx, vehicle.ID, 10, 0); err != nil || len(ds) != 1 {
		t.Fatalf("vehicle document list: %v", err)
	}

	verifications := postgres.NewPhoneVerificationRepository(tx)
	verification := domain.PhoneVerification{UserID: &user.ID, PhoneNumber: phone, Purpose: domain.PhoneVerificationOwnership, OTPVerifier: "test-hmac-not-plaintext", MaxAttempts: 2, ExpiresAt: time.Now().Add(time.Hour)}
	code, err := verifications.Create(ctx, verification)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := verifications.GetByIDForUpdate(ctx, code.ID); err != nil || v.AttemptCount != 0 || v.ConsumedAt != nil {
		t.Fatalf("verification locked lookup: %v", err)
	}
	if v, err := verifications.IncrementAttempts(ctx, code.ID); err != nil || v.AttemptCount != 1 {
		t.Fatalf("verification attempt: %v", err)
	}
	if v, err := verifications.Consume(ctx, code.ID); err != nil || v.ConsumedAt == nil || v.VerifiedAt == nil {
		t.Fatalf("verification consume: %v", err)
	}
	if _, err := verifications.Consume(ctx, code.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("consumed verification was reused")
	}
	if _, err := verifications.IncrementAttempts(ctx, code.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("consumed verification accepted attempt")
	}
	exhausted, err := verifications.Create(ctx, verification)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := verifications.IncrementAttempts(ctx, exhausted.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := verifications.IncrementAttempts(ctx, exhausted.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("attempt limit exceeded")
	}
	if _, err := verifications.Consume(ctx, exhausted.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("exhausted verification consumed")
	}
	verification.ExpiresAt = time.Now().Add(-time.Hour)
	expired, err := verifications.Create(ctx, verification)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifications.IncrementAttempts(ctx, expired.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("expired verification accepted attempt")
	}
	if _, err := verifications.Consume(ctx, expired.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("expired verification consumed")
	}

	audit := postgres.NewAuditLogRepository(tx)
	entry, err := audit.Create(ctx, domain.IdentityAuditLog{ActorUserID: &user.ID, TargetUserID: &user.ID, EntityType: "USER", EntityID: &user.ID, Action: "TEST", NewValues: json.RawMessage(`{"status":"ACTIVE"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if a, err := audit.GetByID(ctx, entry.ID); err != nil || a.OldValues != nil || !json.Valid(a.NewValues) {
		t.Fatalf("audit JSON/NULL roundtrip: %v", err)
	}
	if logs, err := audit.ListByTargetUserID(ctx, user.ID, 10, 0); err != nil || len(logs) != 1 {
		t.Fatalf("audit list: %v", err)
	}
	rolledBackID := ""
	sentinel := errors.New("force rollback")
	expectError(sentinel, func(db postgres.DBTX) error {
		u, err := postgres.NewUserRepository(db).Create(ctx, domain.User{KeycloakUserID: randomID(t), Status: domain.UserStatusActive})
		if err != nil {
			return err
		}
		rolledBackID = u.ID
		return sentinel
	})
	if _, err := users.GetByID(ctx, rolledBackID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("failed transaction persisted changes")
	}
	committedID := ""
	if err := postgres.WithTransaction(ctx, tx, func(db postgres.DBTX) error {
		u, err := postgres.NewUserRepository(db).Create(ctx, domain.User{KeycloakUserID: randomID(t), Status: domain.UserStatusActive})
		committedID = u.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByID(ctx, committedID); err != nil {
		t.Fatal("successful transaction lost changes")
	}
	if err := users.SoftDelete(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := users.GetByID(ctx, user.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("soft-deleted user visible by ID")
	}
	if _, err := users.GetByKeycloakID(ctx, user.KeycloakUserID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("soft-deleted user visible by Keycloak ID")
	}
	if _, err := users.GetByVerifiedPhone(ctx, phone); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("soft-deleted phone still claimed")
	}
	if err := users.SoftDelete(ctx, user.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("repeated delete must report missing user")
	}
	if _, err := users.Update(ctx, user); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("soft-deleted user updated")
	}
	if _, err := users.Create(ctx, duplicate); err != nil {
		t.Fatalf("soft-delete did not release verified phone: %v", err)
	}
	t.Log("repository roundtrips, constraints, OTP guards, pagination, soft delete and transactions passed; schema rolls back")
	testPassengerRegistration(t, ctx, tx)
}

type integrationIdentityProvider struct {
	identities     map[string]domain.Identity
	creates, roles int
	roleFailure    bool
}

func (i *integrationIdentityProvider) EnsureUser(_ context.Context, name string) (domain.Identity, error) {
	if identity, ok := i.identities[name]; ok {
		return identity, nil
	}
	// Test UUIDs are generated locally; no live Keycloak accounts are created.
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return domain.Identity{}, err
	}
	v := hex.EncodeToString(bytes[:])
	id := v[:8] + "-" + v[8:12] + "-" + v[12:16] + "-" + v[16:20] + "-" + v[20:]
	identity := domain.Identity{ID: id, Username: name, Enabled: true}
	i.identities[name] = identity
	i.creates++
	return identity, nil
}
func (i *integrationIdentityProvider) AssignRealmRole(_ context.Context, _ string, role domain.IdentityRole) error {
	if role != domain.IdentityRolePassenger {
		return errors.New("unexpected role")
	}
	i.roles++
	if i.roleFailure {
		return errors.New("role assignment unavailable")
	}
	return nil
}

type failingRegistrationStore struct {
	passenger.RegistrationStore
	fail bool
}

func (s *failingRegistrationStore) Within(ctx context.Context, id string, fn func(passenger.RegistrationRepositories) error) error {
	return s.RegistrationStore.Within(ctx, id, func(repos passenger.RegistrationRepositories) error {
		if err := fn(repos); err != nil {
			return err
		}
		if s.fail {
			return errors.New("database failure before commit")
		}
		return nil
	})
}
func testPassengerRegistration(t *testing.T, ctx context.Context, tx pgx.Tx) {
	t.Helper()
	phone := "+94770000111"
	sessions := postgres.NewPhoneVerificationRepository(tx)
	matcher, err := security.NewOTPVerifier("integration-only-OTP-key-at-least-32-bytes")
	if err != nil {
		t.Fatal(err)
	}
	issued, err := phoneverification.NewRequestOTP(sessions, matcher, matcher).Execute(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	session, err := sessions.GetByID(ctx, issued.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	verify := phoneverification.NewVerifyOTP(postgres.NewPhoneVerificationStore(tx), matcher)
	if session.MaxAttempts != 3 || !session.ExpiresAt.Equal(issued.ExpiresAt) || !matcher.Matches(phone, session.Purpose, issued.Code, session.OTPVerifier) {
		t.Fatal("generated OTP session did not roundtrip correctly")
	}
	wrongCode := "000000"
	if issued.Code == wrongCode {
		wrongCode = "000001"
	}
	if _, err := verify.VerifyRegistration(ctx, session.ID, wrongCode); !errors.Is(err, domain.ErrOTPInvalid) {
		t.Fatal("wrong code accepted")
	}
	afterFailure, err := sessions.GetByID(ctx, session.ID)
	if err != nil || afterFailure.AttemptCount != 1 {
		t.Fatal("failed OTP attempt did not commit")
	}
	verified, err := verify.VerifyRegistration(ctx, session.ID, issued.Code)
	if err != nil {
		t.Fatal(err)
	}
	store := &failingRegistrationStore{RegistrationStore: postgres.NewPassengerRegistrationStore(tx), fail: true}
	identities := &integrationIdentityProvider{identities: make(map[string]domain.Identity)}
	register := passenger.NewRegister(store, identities)
	input := passenger.RegisterInput{VerifiedPhone: verified, FirstName: "Integration", LastName: "Passenger"}
	if _, err := register.Execute(ctx, input); err == nil {
		t.Fatal("expected rollback after Keycloak identity creation")
	}
	if _, err := postgres.NewUserRepository(tx).GetByVerifiedPhone(ctx, phone); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("user survived failed registration transaction")
	}
	store.fail = false
	identities.roleFailure = true
	input.VerifiedPhone, err = verify.VerifyRegistration(ctx, session.ID, issued.Code)
	if err != nil {
		t.Fatalf("resume verified registration after DB failure: %v", err)
	}
	if _, err := register.Execute(ctx, input); !errors.Is(err, domain.ErrProvisioningPending) {
		t.Fatal("expected durable pending role assignment")
	}
	account, err := postgres.NewUserRepository(tx).GetByVerifiedPhone(ctx, phone)
	if err != nil {
		t.Fatal("pending account must be durable")
	}
	if _, err := postgres.NewPassengerRepository(tx).GetByUserID(ctx, account.ID); err != nil {
		t.Fatal("profile must commit with user")
	}
	identities.roleFailure = false
	input.VerifiedPhone, err = verify.VerifyRegistration(ctx, session.ID, issued.Code)
	if err != nil {
		t.Fatalf("resume verified registration after role failure: %v", err)
	}
	result, err := register.Execute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !result.AlreadyRegistered || result.User.ID != account.ID || identities.creates != 1 {
		t.Fatal("registration recovery duplicated identities")
	}
	// Reconstructing the adapters/use case simulates a process restart.
	restarted := passenger.NewRegister(postgres.NewPassengerRegistrationStore(tx), identities)
	if result2, err := restarted.Execute(ctx, input); err != nil || result2.User.ID != account.ID || !result2.AlreadyRegistered {
		t.Fatalf("restart recovery: %v", err)
	}
	count := 0
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM passenger_profiles WHERE user_id=$1", account.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate passenger profiles")
	}
	email := "updated@example.com"
	updated, err := postgres.NewUserRepository(tx).UpdateProfile(ctx, account.KeycloakUserID, "Updated", "Passenger", &email)
	if err != nil || updated.PhoneNumber == nil || *updated.PhoneNumber != phone || updated.PhoneVerifiedAt == nil || updated.Status != domain.UserStatusActive {
		t.Fatalf("targeted profile update changed phone verification: %v", err)
	}
	if _, err := verify.Execute(ctx, phoneverification.VerifyInput{SessionID: session.ID, Code: issued.Code}); !errors.Is(err, domain.ErrOTPAlreadyUsed) {
		t.Fatal("ordinary verification reused a consumed code")
	}
	if _, err := verify.VerifyRegistration(ctx, session.ID, wrongCode); !errors.Is(err, domain.ErrOTPInvalid) {
		t.Fatal("wrong registration retry code accepted")
	}
	afterFailure, err = sessions.GetByID(ctx, session.ID)
	if err != nil || afterFailure.AttemptCount != 2 {
		t.Fatal("wrong retry code did not count on a consumed session")
	}
	t.Log("OTP generation/storage/verification, committed attempts, registration rollback/retry, role recovery, restart idempotency and targeted profile update passed")
}

func randomID(t *testing.T) string {
	t.Helper()
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		t.Fatal(err)
	}
	v := hex.EncodeToString(bytes[:])
	return v[:8] + "-" + v[8:12] + "-" + v[12:16] + "-" + v[16:20] + "-" + v[20:]
}

func (i *integrationIdentityProvider) SyncPassengerProfile(_ context.Context, account domain.User) error {
	return nil
}
