package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"hopon-identity-service/internal/domain"
)

type OTPVerifier struct{ key []byte }

var otpCode = regexp.MustCompile(`^[0-9]{6}$`)

func (v *OTPVerifier) Generate() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", errors.New("generate OTP code")
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func NewOTPVerifier(secret string) (*OTPVerifier, error) {
	if len(secret) < 32 {
		return nil, errors.New("OTP_VERIFIER_SECRET must contain at least 32 bytes")
	}
	return &OTPVerifier{key: []byte(secret)}, nil
}

func (v *OTPVerifier) Hash(phone string, purpose domain.PhoneVerificationPurpose, code string) (string, error) {
	if !otpCode.MatchString(code) {
		return "", domain.ErrInvalidInput
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", errors.New("generate OTP salt")
	}
	encode := base64.RawURLEncoding.EncodeToString
	return "v1:" + encode(salt) + ":" + encode(v.mac(phone, purpose, code, salt)), nil
}

func (v *OTPVerifier) mac(phone string, purpose domain.PhoneVerificationPurpose, code string, salt []byte) []byte {
	mac := hmac.New(sha256.New, v.key)
	_, _ = mac.Write([]byte("hopon.otp.v1\x00"))
	_, _ = mac.Write(salt)
	_, _ = mac.Write([]byte("\x00" + phone + "\x00" + string(purpose) + "\x00" + code))
	return mac.Sum(nil)
}

func (v *OTPVerifier) Matches(phone string, purpose domain.PhoneVerificationPurpose, code, stored string) bool {
	if !otpCode.MatchString(code) || len(stored) > 256 {
		return false
	}
	parts := strings.Split(stored, ":")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}

	salt, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(salt) != 16 {
		return false
	}

	expected, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(expected) != sha256.Size {
		return false
	}

	return hmac.Equal(expected, v.mac(phone, purpose, code, salt))
}
