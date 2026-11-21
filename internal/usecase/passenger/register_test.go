package passenger

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	userport "hopon-identity-service/internal/usecase/user"
	"sync"
	"testing"
	"time"
)

type registrationUsers struct {
	userport.UserRepository
	value *domain.User
}

func (r *registrationUsers) GetByVerifiedPhone(_ context.Context, phone string) (domain.User, error) {
	if r.value == nil || r.value.PhoneNumber == nil || *r.value.PhoneNumber != phone {
		return domain.User{}, domain.ErrNotFound
	}
	return *r.value, nil
}
func (r *registrationUsers) GetByKeycloakID(_ context.Context, id string) (domain.User, error) {
	if r.value == nil || r.value.KeycloakUserID != id {
		return domain.User{}, domain.ErrNotFound
	}
	return *r.value, nil
}
func (r *registrationUsers) Create(_ context.Context, value domain.User) (domain.User, error) {
	value.ID = "local-user"
	r.value = &value
	return value, nil
}

type registrationPassengers struct {
	PassengerRepository
	value *domain.PassengerProfile
	fail  bool
}

func (r *registrationPassengers) GetByUserID(context.Context, string) (domain.PassengerProfile, error) {
	if r.value == nil {
		return domain.PassengerProfile{}, domain.ErrNotFound
	}
	return *r.value, nil
}
func (r *registrationPassengers) Create(_ context.Context, value domain.PassengerProfile) (domain.PassengerProfile, error) {
	if r.fail {
		return domain.PassengerProfile{}, errors.New("database unavailable")
	}
	value.ID = "passenger"
	r.value = &value
	return value, nil
}

type memoryRegistrationStore struct {
	mu           sync.Mutex
	users        registrationUsers
	passengers   registrationPassengers
	failCommit   bool
	reservations int
}

func (s *memoryRegistrationStore) Reserve(context.Context, string) (Provision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reservations++
	return Provision{ID: "provision", Username: "hopon_0123456789abcdef0123456789abcdef"}, nil
}
func (s *memoryRegistrationStore) Within(_ context.Context, _ string, fn func(RegistrationRepositories) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldUser, oldPassenger := s.users.value, s.passengers.value
	err := fn(RegistrationRepositories{Users: &s.users, Passengers: &s.passengers})
	if err == nil && s.failCommit {
		err = errors.New("commit failed")
	}
	if err != nil {
		s.users.value, s.passengers.value = oldUser, oldPassenger
	}
	return err
}

type identityStub struct {
	mu                   sync.Mutex
	names                []string
	identity             *domain.Identity
	created, roles       int
	ensureFail, roleFail bool
	profileFail          bool
	syncedProfile        domain.User
}

func (i *identityStub) EnsureUser(_ context.Context, name string) (domain.Identity, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.names = append(i.names, name)
	if i.ensureFail {
		return domain.Identity{}, errors.New("Keycloak unavailable")
	}
	if i.identity == nil {
		i.created++
		i.identity = &domain.Identity{ID: "keycloak-id", Username: name, Enabled: true}
	}
	return *i.identity, nil
}
func (i *identityStub) AssignRealmRole(_ context.Context, id string, role domain.IdentityRole) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if id != "keycloak-id" || role != domain.IdentityRolePassenger {
		return errors.New("wrong role/identity")
	}
	i.roles++
	if i.roleFail {
		return errors.New("Keycloak unavailable")
	}
	return nil
}
func registrationFixture() (*Register, *memoryRegistrationStore, *identityStub, RegisterInput) {
	store := &memoryRegistrationStore{}
	identities := &identityStub{}
	verified := VerifiedPhoneIdentity{SessionID: "trusted-session", PhoneNumber: "+94771234567", VerifiedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}
	return NewRegister(store, identities), store, identities, RegisterInput{VerifiedPhone: verified, FirstName: " Test ", LastName: "Passenger"}
}

func TestRegistrationCreatesAndRepeatsWithoutDuplicates(t *testing.T) {
	uc, store, identities, input := registrationFixture()
	first, err := uc.Execute(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if first.AlreadyRegistered || first.User.FirstName != "Test" || !first.User.IsPhoneVerified() || first.Passenger.UserID != first.User.ID {
		t.Fatal("incorrect registration")
	}
	input.FirstName = "Do not overwrite"
	second, err := uc.Execute(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !second.AlreadyRegistered || second.User.ID != first.User.ID || second.User.FirstName != "Test" || identities.created != 1 || store.passengers.value == nil {
		t.Fatal("duplicate request changed identity or profile")
	}
}
func TestRegistrationAddsPassengerToExistingUser(t *testing.T) {
	uc, store, identities, input := registrationFixture()
	phone := "+94771234567"
	verified := time.Now().Add(-time.Minute)
	store.users.value = &domain.User{ID: "existing", KeycloakUserID: "keycloak-id", PhoneNumber: &phone, PhoneVerifiedAt: &verified, FirstName: "Existing", Status: domain.UserStatusActive}
	result, err := uc.Execute(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if result.User.ID != "existing" || result.Passenger.UserID != "existing" || identities.created != 0 {
		t.Fatal("created a second identity for existing user")
	}
}
func TestRegistrationRecoversFromDatabaseAndRoleFailures(t *testing.T) {
	for _, failure := range []string{"profile insert", "commit", "role assignment", "Keycloak"} {
		t.Run(failure, func(t *testing.T) {
			uc, store, identities, input := registrationFixture()
			switch failure {
			case "profile insert":
				store.passengers.fail = true
			case "commit":
				store.failCommit = true
			case "role assignment":
				identities.roleFail = true
			case "Keycloak":
				identities.ensureFail = true
			}
			_, err := uc.Execute(context.Background(), input)
			if err == nil {
				t.Fatal("expected failure")
			}
			if failure == "role assignment" {
				if !errors.Is(err, domain.ErrProvisioningPending) || store.users.value == nil || store.passengers.value == nil {
					t.Fatal("committed account must remain recoverable")
				}
			} else if store.users.value != nil || store.passengers.value != nil {
				t.Fatal("partial database records survived rollback")
			}
			store.passengers.fail = false
			store.failCommit = false
			identities.roleFail = false
			identities.ensureFail = false
			if _, err := uc.Execute(context.Background(), input); err != nil {
				t.Fatal(err)
			}
			if identities.created != 1 {
				t.Fatal("retry created duplicate Keycloak identity")
			}
			for _, name := range identities.names {
				if name != "hopon_0123456789abcdef0123456789abcdef" {
					t.Fatal("retry changed provisioning identifier")
				}
			}
		})
	}
}
func TestRegistrationRejectsMissingVerificationAndInvalidInput(t *testing.T) {
	uc, store, identities, input := registrationFixture()
	input.VerifiedPhone = VerifiedPhoneIdentity{}
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrPhoneNotVerified) {
		t.Fatal("untrusted proof accepted")
	}
	if store.reservations != 0 || identities.created != 0 {
		t.Fatal("invalid proof caused side effects")
	}
	input.VerifiedPhone = VerifiedPhoneIdentity{SessionID: "expired", PhoneNumber: "+94771234567", VerifiedAt: time.Now().Add(-time.Hour), ExpiresAt: time.Now().Add(-time.Second)}
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrPhoneNotVerified) {
		t.Fatal("expired proof accepted")
	}
	input.FirstName = ""
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid names accepted")
	}
}
func TestRegistrationRejectsSuspendedAccounts(t *testing.T) {
	uc, store, identities, input := registrationFixture()
	if _, err := uc.Execute(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	store.users.value.Status = domain.UserStatusSuspended
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrAccountSuspended) {
		t.Fatal("suspended account registered")
	}
	if identities.roles != 1 {
		t.Fatal("suspended account was granted a role")
	}
	store.users.value.Status = domain.UserStatusActive
	store.passengers.value.Status = domain.PassengerStatusSuspended
	if _, err := uc.Execute(context.Background(), input); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("suspended passenger reactivated")
	}
}
func TestRegistrationConcurrentDuplicates(t *testing.T) {
	uc, _, identities, input := registrationFixture()
	var wg sync.WaitGroup
	for n := 0; n < 12; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := uc.Execute(context.Background(), input); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if identities.created != 1 {
		t.Fatal("concurrent requests created duplicate accounts")
	}
}

func (i *identityStub) SyncPassengerProfile(_ context.Context, account domain.User) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.syncedProfile = account
	if i.profileFail {
		return errors.New("profile synchronization unavailable")
	}
	return nil
}

func TestRegistrationRepairsProfileAfterSynchronizationFailure(t *testing.T) {
	register, _, identities, input := registrationFixture()
	identities.profileFail = true
	if _, err := register.Execute(context.Background(), input); !errors.Is(err, domain.ErrProvisioningPending) {
		t.Fatalf("expected pending provisioning, got %v", err)
	}
	identities.profileFail = false
	result, err := register.Execute(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if identities.created != 1 || identities.syncedProfile.KeycloakUserID != result.User.KeycloakUserID || identities.syncedProfile.FirstName != "Test" || identities.syncedProfile.LastName != "Passenger" {
		t.Fatal("stored profile was not synchronized on recovery")
	}
}
