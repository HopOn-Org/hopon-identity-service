package http

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type jwksTransport func(*http.Request) (*http.Response, error)

func (f jwksTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// These tests replace only the JWKS network call. Requests still pass through
// the router, authentication, real JWT validation, and role authorization.
// Do not run in parallel: http.DefaultTransport is restored by cleanup.
func TestRouterAuthenticationAndAuthorization(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks, err := json.Marshal(map[string]any{"keys": []any{map[string]any{
		"kid": "test-key", "kty": "RSA", "use": "sig", "alg": "RS256",
		"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	fetches := 0
	http.DefaultTransport = jwksTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.String() != "http://localhost:8080/realms/hopon/protocol/openid-connect/certs" {
			return nil, fmt.Errorf("unexpected JWKS request: %s %s", r.Method, r.URL)
		}
		fetches++
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(jwks))),
		}, nil
	})

	sign := func(t *testing.T, claims map[string]any) string {
		t.Helper()
		payload, err := json.Marshal(claims)
		if err != nil {
			t.Fatal(err)
		}
		input := encode([]byte(`{"alg":"RS256","kid":"test-key"}`)) + "." + encode(payload)
		digest := sha256.Sum256([]byte(input))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return input + "." + encode(signature)
	}
	router := NewRouter()
	for _, route := range []struct{ path, role string }{
		{"/api/passengers/sample", "PASSENGER"},
		{"/api/drivers/sample", "DRIVER"},
		{"/api/vehicles/sample", "DRIVER"},
	} {
		t.Run(route.path, func(t *testing.T) {
			for _, tc := range []struct {
				name                      string
				change                    func(map[string]any)
				noToken, invalidSignature bool
				want                      int
			}{
				{name: "without token", noToken: true, want: http.StatusUnauthorized},
				{name: "invalid JWT signature", invalidSignature: true, want: http.StatusUnauthorized},
				{name: "expired JWT", change: func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, want: http.StatusUnauthorized},
				{name: "wrong issuer", change: func(c map[string]any) { c["iss"] = "http://localhost:8080/realms/other" }, want: http.StatusUnauthorized},
				{name: "wrong API audience", change: func(c map[string]any) { c["aud"] = "other-api" }, want: http.StatusUnauthorized},
				{name: "valid JWT with allowed role", want: http.StatusOK},
				{name: "valid JWT without required role", change: func(c map[string]any) { c["realm_access"] = map[string]any{"roles": []string{"OTHER"}} }, want: http.StatusForbidden},
			} {
				t.Run(tc.name, func(t *testing.T) {
					claims := map[string]any{
						"iss": "http://localhost:8080/realms/hopon", "aud": "hopon-identity-api",
						"sub": "keycloak-user-123", "exp": time.Now().Add(time.Hour).Unix(),
						"realm_access": map[string]any{"roles": []string{route.role}},
					}
					if tc.change != nil {
						tc.change(claims)
					}
					req := httptest.NewRequest(http.MethodGet, route.path, nil)
					if !tc.noToken {
						token := sign(t, claims)
						if tc.invalidSignature {
							parts := strings.Split(token, ".")
							// Flip a signature byte while preserving valid JWT encoding.
							sig, err := base64.RawURLEncoding.DecodeString(parts[2])
							if err != nil {
								t.Fatal(err)
							}
							sig[0] ^= 1
							parts[2] = encode(sig)
							token = strings.Join(parts, ".")
						}
						req.Header.Set("Authorization", "Bearer "+token)
					}
					response := httptest.NewRecorder()
					router.ServeHTTP(response, req)
					if response.Code != tc.want {
						t.Fatalf("got %d, want %d: %s", response.Code, tc.want, response.Body.String())
					}
				})
			}
		})
	}
	if fetches != 1 {
		t.Errorf("JWKS fetched %d times, want 1 cached fetch", fetches)
	}
}
