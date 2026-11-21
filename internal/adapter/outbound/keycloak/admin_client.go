package keycloak

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"hopon-identity-service/internal/domain"
	usercase "hopon-identity-service/internal/usecase/user"
)

const serviceAccountClientID = "hopon-identity-service-account"

type Config struct {
	BaseURL      string
	Realm        string
	ClientSecret string
	HTTPClient   *http.Client
}

type AdminClient struct {
	baseURL, realm, secret string
	client                 *http.Client
	mu                     sync.Mutex
	token                  string
	tokenExpires           time.Time
}

var _ usercase.IdentityProvider = (*AdminClient)(nil)

type APIError struct {
	Operation  string
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("keycloak %s failed (HTTP %d)", e.Operation, e.StatusCode)
}

// HTTPStatus exposes a safe upstream status for structured error logging.
func (e *APIError) HTTPStatus() int { return e.StatusCode }

func NewAdminClient(cfg Config) (*AdminClient, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Keycloak base URL")
	}

	if cfg.Realm == "" {
		cfg.Realm = "hopon"
	}

	if !validSegment(cfg.Realm) || strings.TrimSpace(cfg.ClientSecret) == "" {
		return nil, errors.New("Keycloak realm and service-account secret are required")
	}

	client := http.Client{Timeout: 10 * time.Second}
	if cfg.HTTPClient != nil {
		client = *cfg.HTTPClient
	}

	if client.Timeout <= 0 {
		client.Timeout = 10 * time.Second
	}

	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &AdminClient{baseURL: strings.TrimRight(cfg.BaseURL, "/"), realm: cfg.Realm, secret: cfg.ClientSecret, client: &client}, nil
}

func validSegment(value string) bool {
	return strings.TrimSpace(value) != "" && value != "." && value != ".." && !strings.ContainsAny(value, "/\\?#")
}

func (c *AdminClient) GetAccessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.tokenExpires) {
		return c.token, nil
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {serviceAccountClientID},
		"client_secret": {c.secret},
	}

	endpoint := c.baseURL + "/realms/" + url.PathEscape(c.realm) + "/protocol/openid-connect/token"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("create Keycloak token request")
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	started := time.Now()

	res, err := c.client.Do(req)

	if err != nil {
		return "", errors.New("Keycloak token request failed")
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return "", &APIError{Operation: "get access token", StatusCode: res.StatusCode}
	}

	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}

	if err := decodeResponse(res.Body, &token); err != nil || token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") || token.ExpiresIn <= 0 || token.ExpiresIn > 31536000 {
		return "", errors.New("invalid Keycloak token response")
	}

	lifetime := time.Duration(token.ExpiresIn) * time.Second
	skew := 30 * time.Second
	if lifetime/10 < skew {
		skew = lifetime / 10
	}

	c.token, c.tokenExpires = token.AccessToken, started.Add(lifetime-skew)
	return c.token, nil
}

func decodeResponse(body io.Reader, target any) error {
	data, err := io.ReadAll(io.LimitReader(body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return errors.New("invalid Keycloak response")
	}
	if json.Unmarshal(data, target) != nil {
		return errors.New("invalid Keycloak JSON response")
	}
	return nil
}

func (c *AdminClient) request(ctx context.Context, method, path string, body any, expected int, result any) (http.Header, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, errors.New("encode Keycloak request")
		}
		reader = bytes.NewReader(data)
	}

	token, err := c.GetAccessToken(ctx)
	if err != nil {
		return nil, err
	}

	endpoint := c.baseURL + "/admin/realms/" + url.PathEscape(c.realm) + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, errors.New("create Keycloak admin request")
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("Keycloak admin request failed")
	}

	defer res.Body.Close()

	if res.StatusCode != expected {
		return nil, &APIError{Operation: method + " admin resource", StatusCode: res.StatusCode}
	}

	if result != nil {
		if err := decodeResponse(res.Body, result); err != nil {
			return nil, err
		}
	}

	return res.Header, nil
}

func (c *AdminClient) CreateUser(ctx context.Context) (domain.Identity, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return domain.Identity{}, errors.New("generate identity username")
	}

	return c.createUser(ctx, "hopon_"+hex.EncodeToString(random[:]))
}

func (c *AdminClient) createUser(ctx context.Context, username string) (domain.Identity, error) {
	identity := domain.Identity{Username: username, Enabled: true}

	headers, err := c.request(ctx, http.MethodPost, "/users", struct {
		Username string `json:"username"`
		Enabled  bool   `json:"enabled"`
	}{identity.Username, true}, http.StatusCreated, nil)

	if err != nil {
		return domain.Identity{}, err
	}

	location, err := url.Parse(headers.Get("Location"))

	if err != nil || location == nil {
		return domain.Identity{}, errors.New("missing Keycloak user Location")
	}

	prefix := c.baseURL + "/admin/realms/" + url.PathEscape(c.realm) + "/users/"
	base, _ := url.Parse(prefix)
	if !strings.HasPrefix(location.Path, base.Path) {
		return domain.Identity{}, errors.New("invalid Keycloak user Location")
	}
	identity.ID = strings.TrimPrefix(location.Path, base.Path)

	if !validSegment(identity.ID) {
		return domain.Identity{}, errors.New("invalid Keycloak user ID")
	}

	return identity, nil
}

var provisioningUsername = regexp.MustCompile(`^hopon_[0-9a-f]{32}$`)

func (c *AdminClient) EnsureUser(ctx context.Context, username string) (domain.Identity, error) {
	if !provisioningUsername.MatchString(username) {
		return domain.Identity{}, errors.New("invalid provisioning username")
	}
	lookup := func() (domain.Identity, bool, error) {
		var matches []domain.Identity
		_, err := c.request(ctx, http.MethodGet, "/users?username="+url.QueryEscape(username)+"&exact=true&max=2", nil, http.StatusOK, &matches)
		if err != nil {
			return domain.Identity{}, false, err
		}
		if len(matches) == 0 {
			return domain.Identity{}, false, nil
		}
		if len(matches) != 1 || matches[0].ID == "" || matches[0].Username != username {
			return domain.Identity{}, false, errors.New("invalid provisioning lookup response")
		}
		return matches[0], true, nil
	}
	if identity, found, err := lookup(); err != nil {
		return domain.Identity{}, err
	} else if found {
		return identity, nil
	}
	identity, err := c.createUser(ctx, username)
	if err == nil {
		return identity, nil
	}

	if existing, found, lookupErr := lookup(); lookupErr == nil && found {
		return existing, nil
	}
	return domain.Identity{}, err
}

func (c *AdminClient) GetUserByID(ctx context.Context, id string) (domain.Identity, error) {
	if !validSegment(id) {
		return domain.Identity{}, errors.New("invalid identity ID")
	}

	var identity domain.Identity
	_, err := c.request(ctx, http.MethodGet, "/users/"+url.PathEscape(id), nil, http.StatusOK, &identity)

	if err != nil {
		return domain.Identity{}, err
	}

	if identity.ID != id || identity.Username == "" {
		return domain.Identity{}, errors.New("invalid Keycloak user response")
	}

	return identity, nil
}

func (c *AdminClient) AssignRealmRole(ctx context.Context, id string, role domain.IdentityRole) error {
	if !validSegment(id) {
		return errors.New("invalid identity ID")
	}

	if role != domain.IdentityRolePassenger && role != domain.IdentityRoleDriver {
		return errors.New("only PASSENGER and DRIVER roles may be assigned")
	}

	var representation struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	_, err := c.request(ctx, http.MethodGet, "/roles/"+url.PathEscape(string(role)), nil, http.StatusOK, &representation)

	if err != nil {
		return err
	}

	if representation.ID == "" || representation.Name != string(role) {
		return errors.New("invalid Keycloak realm role response")
	}

	_, err = c.request(ctx, http.MethodPost, "/users/"+url.PathEscape(id)+"/role-mappings/realm", []any{representation}, http.StatusNoContent, nil)

	return err
}

func (c *AdminClient) DisableUser(ctx context.Context, id string) error {
	if !validSegment(id) {
		return errors.New("invalid identity ID")
	}

	_, err := c.request(ctx, http.MethodPut, "/users/"+url.PathEscape(id), struct {
		Enabled bool `json:"enabled"`
	}{false}, http.StatusNoContent, nil)

	return err
}

// SyncPassengerProfile copies the authoritative passenger profile without changing
// credentials, verification flags, roles, enabled state, or required actions.
func (c *AdminClient) SyncPassengerProfile(ctx context.Context, account domain.User) error {
	if !validSegment(account.KeycloakUserID) {
		return errors.New("invalid Keycloak user ID")
	}
	first, last, email, err := domain.NormalizeProfile(account.FirstName, account.LastName, account.Email)
	if err != nil {
		return err
	}
	emailValue := ""
	if email != nil {
		emailValue = *email
	}
	_, err = c.request(ctx, http.MethodPut, "/users/"+url.PathEscape(account.KeycloakUserID), struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
	}{first, last, emailValue}, http.StatusNoContent, nil)
	return err
}
