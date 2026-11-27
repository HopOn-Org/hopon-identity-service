package admin

import (
	"context"
	"errors"
	"hopon-identity-service/internal/domain"
	"testing"
)

type backend struct {
	events     []string
	failSave   bool
	account    User
	input      CreateInput
	saved      domain.User
	failEnable bool
}

func (b *backend) AuthorizeAdmin(context.Context, string, bool) error { return nil }
func (b *backend) ListAdmins(context.Context, int, int) ([]User, error) {
	b.events = append(b.events, "list")
	return []User{}, nil
}
func (b *backend) GetAdmin(context.Context, string) (User, error) {
	b.events = append(b.events, "get")
	return b.account, nil
}
func (b *backend) CreateAdmin(_ context.Context, in CreateInput) (User, error) {
	b.events = append(b.events, "create-disabled")
	b.input = in
	return User{ID: "identity", Username: in.Username, FirstName: in.FirstName, LastName: in.LastName, Email: in.Email, Status: domain.UserStatusSuspended}, nil
}
func (b *backend) UpdateAdmin(_ context.Context, u User) error {
	b.events = append(b.events, "update:"+string(u.Status))
	if b.failEnable {
		return errors.New("identity unavailable")
	}
	return nil
}
func (b *backend) DeleteAdmin(context.Context, string) error {
	b.events = append(b.events, "delete")
	return nil
}
func (b *backend) Create(ctx context.Context, u domain.User) error { return b.Update(ctx, u) }
func (b *backend) DeleteProvisioned(context.Context, string) error {
	b.events = append(b.events, "delete-profile")
	return nil
}
func (b *backend) Update(_ context.Context, u domain.User) error {
	b.events = append(b.events, "save")
	b.saved = u
	if b.failSave {
		return errors.New("database unavailable")
	}
	return nil
}
func TestCreateAdminProvisioning(t *testing.T) {
	for _, fail := range []bool{false, true} {
		b := &backend{failSave: fail}
		s := NewCreateUser(b, b)
		_, err := s.Execute(context.Background(), CreateInput{Username: "dasun", Password: "password", FirstName: " Dasun ", LastName: "Thathsara", Email: "DASUN@gmail.com"})
		if fail && err == nil || !fail && err != nil {
			t.Fatal(err)
		}
		wantLast := "update:ACTIVE"
		if fail {
			wantLast = "delete"
		}
		if len(b.events) != 3 || b.events[0] != "create-disabled" || b.events[1] != "save" || b.events[2] != wantLast {
			t.Fatalf("events=%v", b.events)
		}
		if b.input.Email != "dasun@gmail.com" || b.input.FirstName != "Dasun" {
			t.Fatal("profile not normalized")
		}
		if b.saved.KeycloakUserID != "identity" || b.saved.Email == nil || *b.saved.Email != "dasun@gmail.com" || b.saved.Status != domain.UserStatusActive {
			t.Fatalf("incorrect database profile: %+v", b.saved)
		}
	}
}
func TestAdminValidationHasNoSideEffects(t *testing.T) {
	b := &backend{}
	for _, in := range []CreateInput{{}, {Username: "admin", Password: "", FirstName: "A", LastName: "B", Email: "a@b.com"}, {Username: "admin", Password: "123", FirstName: "A", LastName: "B", Email: "invalid"}} {
		if _, err := NewCreateUser(b, b).Execute(context.Background(), in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal(err)
		}
	}
	for _, in := range []UpdateInput{{FirstName: "A", LastName: "B", Status: "DEACTIVATED"}, {FirstName: "", LastName: "B", Status: "ACTIVE"}} {
		if _, err := NewUpdateUser(b, b).Execute(context.Background(), "actor", "c2104046-7ea1-49eb-a1fc-be125084daa6", in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal(err)
		}
	}
	if _, err := NewUpdateUser(b, b).Execute(context.Background(), "actor", "bad-id", UpdateInput{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := NewListUsers(b).Execute(context.Background(), 101, 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal(err)
	}
	if len(b.events) != 0 {
		t.Fatalf("unexpected side effects: %v", b.events)
	}
}
func TestSuspendAdminSynchronizesIdentityFirst(t *testing.T) {
	b := &backend{account: User{ID: "c2104046-7ea1-49eb-a1fc-be125084daa6", Username: "dasun", Email: "dasun@gmail.com"}}
	s := NewUpdateUser(b, b)
	result, err := s.Execute(context.Background(), "actor", b.account.ID, UpdateInput{FirstName: "Dasun", LastName: "Thathsara", Status: "SUSPENDED"})
	if err != nil || result.Status != "SUSPENDED" {
		t.Fatal(err)
	}
	if len(b.events) != 3 || b.events[1] != "update:SUSPENDED" || b.events[2] != "save" {
		t.Fatalf("events=%v", b.events)
	}
}

func TestCreateAdminRemovesInsertedProfileWhenActivationFails(t *testing.T) {
	b := &backend{failEnable: true}
	_, err := NewCreateUser(b, b).Execute(context.Background(), CreateInput{Username: "newadmin", Password: "password", FirstName: "New", LastName: "Admin", Email: "new@example.com"})
	if err == nil {
		t.Fatal("expected activation failure")
	}
	want := []string{"create-disabled", "save", "update:ACTIVE", "delete", "delete-profile"}
	if len(b.events) != len(want) {
		t.Fatalf("events=%v", b.events)
	}
	for i, event := range want {
		if b.events[i] != event {
			t.Fatalf("events=%v", b.events)
		}
	}
}
