package security

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestConfiguredIssuerAcceptsPublicIssuerAndRejectsLocalIssuer(t *testing.T) {
	t.Setenv("KEYCLOAK_ISSUER", "https://public.example/realms/hopon/")
	t.Setenv("KEYCLOAK_JWKS_URL", "http://internal-keycloak:8080/realms/hopon/protocol/openid-connect/certs")
	v := NewJWTValidator()
	if v.issuerURL() != "https://public.example/realms/hopon" {
		t.Fatal("public issuer was not configured")
	}
	if v.jwksURL != "http://internal-keycloak:8080/realms/hopon/protocol/openid-connect/certs" {
		t.Fatal("internal JWKS override was not retained")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	v.keys = map[string]*rsa.PublicKey{"test": &key.PublicKey}
	v.expires = time.Now().Add(time.Minute)
	token := func(issuer string) string {
		header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "test"})
		claims, _ := json.Marshal(map[string]any{"iss": issuer, "sub": "verified-passenger", "aud": "hopon-identity-api", "exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{"PASSENGER"}}})
		input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
		sum := sha256.Sum256([]byte(input))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		return input + "." + base64.RawURLEncoding.EncodeToString(sig)
	}
	if _, err := v.Validate(context.Background(), token(v.issuerURL())); err != nil {
		t.Fatalf("public issuer rejected: %v", err)
	}
	if _, err := v.Validate(context.Background(), token(keycloakIssuer)); err == nil {
		t.Fatal("local issuer was accepted under public issuer configuration")
	}
}

func TestUnsetIssuerPreservesExistingLocalDevelopmentDefault(t *testing.T) {
	t.Setenv("KEYCLOAK_ISSUER", "")
	if NewJWTValidator().issuerURL() != keycloakIssuer {
		t.Fatal("default issuer changed")
	}
}
