package security

import (
	"hopon-identity-service/internal/domain"
	"strings"
	"testing"
)

func TestOTPVerifier(t *testing.T) {
	v, err := NewOTPVerifier(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := v.Hash("+94771234567", domain.PhoneVerificationRegistration, "123456")
	if err != nil {
		t.Fatal(err)
	}
	other, err := v.Hash("+94771234567", domain.PhoneVerificationRegistration, "123456")
	if err != nil {
		t.Fatal(err)
	}
	if stored == other || strings.Contains(stored, "123456") {
		t.Fatal("OTP is not independently salted or code was stored")
	}
	if !v.Matches("+94771234567", domain.PhoneVerificationRegistration, "123456", stored) {
		t.Fatal("correct code rejected")
	}
	wrongKey, _ := NewOTPVerifier(strings.Repeat("x", 32))
	if wrongKey.Matches("+94771234567", domain.PhoneVerificationRegistration, "123456", stored) {
		t.Fatal("wrong server secret accepted")
	}
	for _, tc := range []struct {
		phone        string
		purpose      domain.PhoneVerificationPurpose
		code, stored string
	}{
		{"+94771234567", domain.PhoneVerificationRegistration, "000000", stored},
		{"+94770000000", domain.PhoneVerificationRegistration, "123456", stored},
		{"+94771234567", domain.PhoneVerificationPhoneChange, "123456", stored},
		{"+94771234567", domain.PhoneVerificationRegistration, "12345", stored},
		{"+94771234567", domain.PhoneVerificationRegistration, "123456", "plaintext"},
		{"+94771234567", domain.PhoneVerificationRegistration, "123456", "v1:bad:bad"},
	} {
		if v.Matches(tc.phone, tc.purpose, tc.code, tc.stored) {
			t.Fatal("invalid OTP binding accepted")
		}
	}
	if _, err := v.Hash("+94771234567", domain.PhoneVerificationRegistration, "abcdef"); err == nil {
		t.Fatal("nonnumeric OTP accepted")
	}
	if _, err := NewOTPVerifier("short"); err == nil {
		t.Fatal("weak secret accepted")
	}
}

func TestGenerateOTPHasSixDigits(t *testing.T) {
	v, err := NewOTPVerifier(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		code, err := v.Generate()
		if err != nil || !otpCode.MatchString(code) {
			t.Fatal("generated OTP is not six decimal digits")
		}
	}
}
