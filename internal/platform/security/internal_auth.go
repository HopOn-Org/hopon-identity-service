package security

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
)

type InternalAuthenticator struct {
	secretHash [32]byte
	header     string
}

func NewInternalAuthenticator(secret string) (*InternalAuthenticator, error) {
	if len(secret) < 32 || len(secret) > 4096 || strings.ContainsAny(secret, "\r\n,") {
		return nil, errors.New("internal authentication secret must contain 32..4096 bytes and be a valid single header value")
	}
	return &InternalAuthenticator{secretHash: sha256.Sum256([]byte(secret)), header: "X-HopOn-Internal-Token"}, nil
}

// NewAppInternalAuthenticator uses an independent header and secret for app requests.
func NewAppInternalAuthenticator(secret string) (*InternalAuthenticator, error) {
	auth, err := NewInternalAuthenticator(secret)
	if err != nil {
		return nil, err
	}
	auth.header = "X-HopOn-App-Internal-Token"
	return auth, nil
}

func (a *InternalAuthenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		values := r.Header.Values(a.header)
		if len(values) != 1 || len(values[0]) > 4096 || strings.Contains(values[0], ",") {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		provided := sha256.Sum256([]byte(values[0]))
		if subtle.ConstantTimeCompare(provided[:], a.secretHash[:]) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
