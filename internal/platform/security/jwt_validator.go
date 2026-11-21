package security

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	keycloakIssuer   = "http://localhost:8080/realms/hopon"
	keycloakAudience = "hopon-identity-api"
)

type AuthenticatedUser struct {
	KeycloakID string
	RealmRoles []string
}

type JWTValidator struct {
	issuer       string
	jwksURL      string
	client       *http.Client
	mu           sync.Mutex
	keys         map[string]*rsa.PublicKey
	expires      time.Time
	refreshAfter time.Time
}

func NewJWTValidator() *JWTValidator {
	return &JWTValidator{client: &http.Client{Timeout: 5 * time.Second},
		issuer:  strings.TrimRight(strings.TrimSpace(os.Getenv("KEYCLOAK_ISSUER")), "/"),
		jwksURL: strings.TrimSpace(os.Getenv("KEYCLOAK_JWKS_URL")),
	}
}

func (v *JWTValidator) issuerURL() string {
	if v.issuer != "" {
		return v.issuer
	}
	return keycloakIssuer
}

func (v *JWTValidator) publicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	if now.Before(v.expires) && v.keys[kid] != nil {
		return v.keys[kid], nil
	}

	if now.Before(v.refreshAfter) {
		return nil, errors.New("signing key unavailable")
	}

	v.refreshAfter = now.Add(10 * time.Second)
	endpoint := v.jwksURL
	if endpoint == "" {
		endpoint = v.issuerURL() + "/protocol/openid-connect/certs"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)

	if err != nil {
		return nil, err
	}

	res, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("JWKS request failed")
	}

	var set struct {
		Keys []struct {
			KID string `json:"kid"`
			KTY string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 1<<20 {
		return nil, errors.New("JWKS response too large")
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, err
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, key := range set.Keys {
		if key.KTY != "RSA" || (key.Use != "" && key.Use != "sig") || (key.Alg != "" && key.Alg != "RS256") {
			continue
		}
		n, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil {
			continue
		}
		e, err := base64.RawURLEncoding.DecodeString(key.E)
		if err != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := new(big.Int).SetBytes(e).Int64()
		modulus := new(big.Int).SetBytes(n)
		if modulus.BitLen() < 2048 || exponent < 3 || exponent > 2147483647 || exponent%2 == 0 {
			continue
		}
		keys[key.KID] = &rsa.PublicKey{N: modulus, E: int(exponent)}
	}
	v.keys, v.expires = keys, now.Add(5*time.Minute)
	if keys[kid] == nil {
		return nil, errors.New("unknown signing key")
	}
	return keys[kid], nil
}

func (v *JWTValidator) Validate(ctx context.Context, token string) (AuthenticatedUser, error) {
	invalid := errors.New("invalid access token")
	if len(token) > 16384 {
		return AuthenticatedUser{}, invalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return AuthenticatedUser{}, invalid
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return AuthenticatedUser{}, invalid
	}
	var header struct {
		Alg  string   `json:"alg"`
		KID  string   `json:"kid"`
		Crit []string `json:"crit"`
	}
	if json.Unmarshal(headerBytes, &header) != nil || header.Alg != "RS256" || header.KID == "" || len(header.Crit) != 0 {
		return AuthenticatedUser{}, invalid
	}
	key, err := v.publicKey(ctx, header.KID)
	if err != nil {
		return AuthenticatedUser{}, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return AuthenticatedUser{}, invalid
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return AuthenticatedUser{}, invalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AuthenticatedUser{}, invalid
	}
	var claims struct {
		Issuer      string          `json:"iss"`
		Audience    json.RawMessage `json:"aud"`
		Subject     string          `json:"sub"`
		Expires     *float64        `json:"exp"`
		NotBefore   *float64        `json:"nbf"`
		IssuedAt    *float64        `json:"iat"`
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return AuthenticatedUser{}, invalid
	}
	now := float64(time.Now().UnixNano()) / float64(time.Second)
	if claims.Issuer != v.issuerURL() || strings.TrimSpace(claims.Subject) == "" || claims.Expires == nil || now >= *claims.Expires || (claims.NotBefore != nil && now < *claims.NotBefore) || (claims.IssuedAt != nil && now < *claims.IssuedAt) {
		return AuthenticatedUser{}, invalid
	}
	var audiences []string
	var audience string
	if json.Unmarshal(claims.Audience, &audience) == nil {
		audiences = []string{audience}
	} else if json.Unmarshal(claims.Audience, &audiences) != nil {
		return AuthenticatedUser{}, invalid
	}
	for _, aud := range audiences {
		if aud == keycloakAudience {
			return AuthenticatedUser{KeycloakID: claims.Subject, RealmRoles: claims.RealmAccess.Roles}, nil
		}
	}
	return AuthenticatedUser{}, invalid
}
