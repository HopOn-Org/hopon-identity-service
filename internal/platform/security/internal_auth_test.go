package security

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInternalAuthenticator(t *testing.T) {
	secret := strings.Repeat("a", 64)
	auth, err := NewInternalAuthenticator(secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		values []string
		want   int
	}{
		{"missing", nil, 401}, {"empty", []string{""}, 401}, {"wrong", []string{strings.Repeat("b", 64)}, 401},
		{"duplicate", []string{secret, secret}, 401}, {"comma joined", []string{secret + "," + secret}, 401},
		{"oversized", []string{strings.Repeat("a", 4097)}, 401}, {"correct", []string{secret}, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			next := auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) }))
			req := httptest.NewRequest("POST", "/internal/auth/otp/request", nil)
			for _, value := range tc.values {
				req.Header.Add("X-HopOn-Internal-Token", value)
			}
			res := httptest.NewRecorder()
			next.ServeHTTP(res, req)
			if res.Code != tc.want || called != (tc.want == 204) {
				t.Fatalf("got status %d, called=%t", res.Code, called)
			}
			if res.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("sensitive response is cacheable")
			}
		})
	}
	for _, secret := range []string{"", strings.Repeat("x", 31), strings.Repeat("x", 4097), strings.Repeat("x", 32) + ","} {
		if _, err := NewInternalAuthenticator(secret); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
}
