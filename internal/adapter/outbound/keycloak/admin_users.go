package keycloak

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/admin"
)

type adminRepresentation struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Enabled   bool   `json:"enabled"`
}

func (c *AdminClient) AuthorizeAdmin(ctx context.Context, id string, write bool) error {
	if !validSegment(id) {
		return domain.ErrUnauthorized
	}
	identity, err := c.GetUserByID(ctx, id)
	if err != nil {
		return adminError(err)
	}
	if !identity.Enabled {
		return domain.ErrForbidden
	}
	var roles []struct {
		Name string `json:"name"`
	}
	_, err = c.request(ctx, http.MethodGet, "/users/"+url.PathEscape(id)+"/role-mappings/realm/composite", nil, http.StatusOK, &roles)
	if err != nil {
		return adminError(err)
	}
	for _, r := range roles {
		if r.Name == "SUPER_ADMIN" || (!write && r.Name == "ADMIN") {
			return nil
		}
	}
	return domain.ErrForbidden
}
func (u adminRepresentation) account() admin.User {
	status := domain.UserStatusSuspended
	if u.Enabled {
		status = domain.UserStatusActive
	}
	return admin.User{ID: u.ID, Username: u.Username, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Status: status}
}
func adminError(err error) error {
	var api *APIError
	if errors.As(err, &api) {
		switch api.StatusCode {
		case 409:
			return domain.ErrAlreadyExists
		case 404:
			return domain.ErrNotFound
		case 400:
			return domain.ErrInvalidInput
		}
	}
	return err
}
func (c *AdminClient) ListAdmins(ctx context.Context, limit, offset int) ([]admin.User, error) {
	var values []adminRepresentation
	_, err := c.request(ctx, http.MethodGet, "/roles/ADMIN/users?briefRepresentation=false&first="+strconv.Itoa(offset)+"&max="+strconv.Itoa(limit), nil, http.StatusOK, &values)
	if err != nil {
		return nil, adminError(err)
	}
	result := make([]admin.User, 0, len(values))
	for _, v := range values {
		result = append(result, v.account())
	}
	return result, nil
}
func (c *AdminClient) GetAdmin(ctx context.Context, id string) (admin.User, error) {
	if !validSegment(id) {
		return admin.User{}, domain.ErrInvalidInput
	}
	var roles []struct {
		Name string `json:"name"`
	}
	_, err := c.request(ctx, http.MethodGet, "/users/"+url.PathEscape(id)+"/role-mappings/realm/composite", nil, http.StatusOK, &roles)
	if err != nil {
		return admin.User{}, adminError(err)
	}
	found := false
	for _, role := range roles {
		if role.Name == "SUPER_ADMIN" {
			return admin.User{}, domain.ErrForbidden
		}
		if role.Name == "ADMIN" {
			found = true
		}
	}
	if !found {
		return admin.User{}, domain.ErrNotFound
	}
	var value adminRepresentation
	_, err = c.request(ctx, http.MethodGet, "/users/"+url.PathEscape(id), nil, http.StatusOK, &value)
	if err != nil {
		return admin.User{}, adminError(err)
	}
	return value.account(), nil
}
func (c *AdminClient) CreateAdmin(ctx context.Context, in admin.CreateInput) (admin.User, error) {
	// Credentials exist only in this request to Keycloak, never in PostgreSQL.
	body := map[string]any{"username": in.Username, "firstName": in.FirstName, "lastName": in.LastName, "email": in.Email, "enabled": false,
		"credentials": []any{map[string]any{"type": "password", "value": in.Password, "temporary": false}}}
	headers, err := c.request(ctx, http.MethodPost, "/users", body, http.StatusCreated, nil)
	if err != nil {
		return admin.User{}, adminError(err)
	}
	location, err := url.Parse(headers.Get("Location"))
	if err != nil || location == nil {
		return admin.User{}, errors.New("missing Keycloak user Location")
	}
	if !strings.HasPrefix(location.Path, "/admin/realms/"+url.PathEscape(c.realm)+"/users/") {
		// A base URL can include a reverse-proxy path prefix.
		base, _ := url.Parse(c.baseURL + "/admin/realms/" + url.PathEscape(c.realm) + "/users/")
		if !strings.HasPrefix(location.Path, base.Path) {
			return admin.User{}, errors.New("invalid Keycloak user Location")
		}
	}
	id := location.Path[strings.LastIndex(location.Path, "/")+1:]
	if !validSegment(id) {
		return admin.User{}, errors.New("invalid Keycloak user ID")
	}
	account := admin.User{ID: id, Username: in.Username, FirstName: in.FirstName, LastName: in.LastName, Email: in.Email, Status: domain.UserStatusSuspended}
	var role struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_, err = c.request(ctx, http.MethodGet, "/roles/ADMIN", nil, http.StatusOK, &role)
	if err == nil && (role.ID == "" || role.Name != "ADMIN") {
		err = errors.New("invalid ADMIN role response")
	}
	if err == nil {
		_, err = c.request(ctx, http.MethodPost, "/users/"+url.PathEscape(id)+"/role-mappings/realm", []any{role}, http.StatusNoContent, nil)
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return admin.User{}, errors.Join(err, c.DeleteAdmin(cleanup, id))
	}
	return account, nil
}
func (c *AdminClient) UpdateAdmin(ctx context.Context, u admin.User) error {
	if !validSegment(u.ID) {
		return domain.ErrInvalidInput
	}
	_, err := c.request(ctx, http.MethodPut, "/users/"+url.PathEscape(u.ID), map[string]any{"firstName": u.FirstName, "lastName": u.LastName, "enabled": u.Status == domain.UserStatusActive}, http.StatusNoContent, nil)
	return adminError(err)
}
func (c *AdminClient) DeleteAdmin(ctx context.Context, id string) error {
	if !validSegment(id) {
		return domain.ErrInvalidInput
	}
	_, err := c.request(ctx, http.MethodDelete, "/users/"+url.PathEscape(id), nil, http.StatusNoContent, nil)
	return err
}
