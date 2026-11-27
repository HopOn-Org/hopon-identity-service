package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/admin"
)

type adminValidator struct{}

func (adminValidator) Validate(_ context.Context, token string) (security.AuthenticatedUser, error) {
	if token == "invalid" {
		return security.AuthenticatedUser{}, errors.New("invalid")
	}
	return security.AuthenticatedUser{KeycloakID: "actor", RealmRoles: []string{token}}, nil
}

type adminServiceStub struct {
	calls  int
	denied bool
}
type adminListStub struct{ *adminServiceStub }

func (s adminListStub) Execute(ctx context.Context, limit, offset int) ([]admin.User, error) {
	return s.List(ctx, limit, offset)
}

type adminCreateStub struct{ *adminServiceStub }

func (s adminCreateStub) Execute(ctx context.Context, in admin.CreateInput) (admin.User, error) {
	return s.Create(ctx, in)
}

type adminUpdateStub struct{ *adminServiceStub }

func (s adminUpdateStub) Execute(ctx context.Context, actor, id string, in admin.UpdateInput) (admin.User, error) {
	return s.Update(ctx, actor, id, in)
}

type adminAuthorizeStub struct{ *adminServiceStub }

func (s adminAuthorizeStub) Execute(ctx context.Context, actor string, write bool) error {
	return s.Authorize(ctx, actor, write)
}
func newAdminTestHandler(s *adminServiceStub) *handler.AdminUsersHandler {
	return handler.NewAdminUsersHandler(adminListStub{s}, adminCreateStub{s}, adminUpdateStub{s}, adminAuthorizeStub{s})
}

func (s *adminServiceStub) Authorize(context.Context, string, bool) error {
	if s.denied {
		return errors.New("upstream unavailable")
	}
	return nil
}
func (s *adminServiceStub) List(context.Context, int, int) ([]admin.User, error) {
	s.calls++
	return []admin.User{}, nil
}
func (s *adminServiceStub) Create(context.Context, admin.CreateInput) (admin.User, error) {
	s.calls++
	return admin.User{}, nil
}
func (s *adminServiceStub) Update(context.Context, string, string, admin.UpdateInput) (admin.User, error) {
	s.calls++
	return admin.User{}, nil
}
func TestAdminUsersPermissions(t *testing.T) {
	for _, role := range []string{"", "invalid", "PASSENGER", "DRIVER", "ADMIN", "SUPER_ADMIN"} {
		for _, method := range []string{"GET", "POST", "PUT"} {
			t.Run(role+method, func(t *testing.T) {
				service := &adminServiceStub{}
				router := NewRouter(Dependencies{TokenValidator: adminValidator{}, AdminUsers: newAdminTestHandler(service)})
				path := "/api/v1/admin/users"
				if method == "PUT" {
					path += "/id"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
				if role != "" {
					req.Header.Set("Authorization", "Bearer "+role)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				want := 403
				if role == "" || role == "invalid" {
					want = 401
				} else if role == "SUPER_ADMIN" || (role == "ADMIN" && method == "GET") {
					want = 200
					if method == "POST" {
						want = 201
					}
				}
				if rec.Code != want {
					t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
				}
				if want >= 400 && service.calls != 0 {
					t.Fatal("unauthorized service call")
				}
			})
		}
	}
}
func TestAdminUsersRejectExtraFieldsAndFailClosed(t *testing.T) {
	for _, tc := range []struct {
		body   string
		denied bool
		want   int
	}{
		{`{"role":"SUPER_ADMIN"}`, false, 400},
		{`{"password":"replacement"}`, false, 400},
		{`{} {}`, false, 400},
		{`{}`, true, 500},
	} {
		service := &adminServiceStub{denied: tc.denied}
		router := NewRouter(Dependencies{TokenValidator: adminValidator{}, AdminUsers: newAdminTestHandler(service)})
		req := httptest.NewRequest("PUT", "/api/v1/admin/users/id", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer SUPER_ADMIN")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.want || service.calls != 0 {
			t.Fatalf("status=%d calls=%d", rec.Code, service.calls)
		}
	}
}
