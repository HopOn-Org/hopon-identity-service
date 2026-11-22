package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"hopon-identity-service/internal/domain"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}
func TestOTPCodeLoggingIsExplicit(t *testing.T) {
	buffer := captureLogs(t)
	ctx := WithRequestID(context.Background(), "request-test")
	LogOTPStored(ctx, "session-test", "001234", time.Now(), 3, false)
	if strings.Contains(buffer.String(), "001234") || strings.Contains(buffer.String(), "otp_code") {
		t.Fatal("OTP code logged without explicit opt in")
	}
	buffer.Reset()
	LogOTPStored(ctx, "session-test", "001234", time.Now(), 3, true)
	var value map[string]any
	if json.Unmarshal(buffer.Bytes(), &value) != nil {
		t.Fatal("invalid structured log")
	}
	if value["otp_code"] != "001234" || value["sms_sent"] != false || value["request_id"] != "request-test" || value["otp_session_id"] != "session-test" {
		t.Fatal("incorrect OTP event")
	}
}

type privateUpstreamError struct{}

func (privateUpstreamError) Error() string   { return "private-token-value" }
func (privateUpstreamError) HTTPStatus() int { return 403 }

type privateDatabaseError struct{}

func (privateDatabaseError) Error() string    { return "private-database-credentials" }
func (privateDatabaseError) SQLState() string { return "08006" }

func TestErrorLoggingIncludesSafeStageAndSQLState(t *testing.T) {
	buffer := captureLogs(t)
	LogError(context.Background(), "passenger_registration_failed", domain.AtStage("registration_proof_finalize", privateDatabaseError{}))
	var value map[string]any
	if json.Unmarshal(buffer.Bytes(), &value) != nil {
		t.Fatal("invalid structured log")
	}
	if value["stage"] != "registration_proof_finalize" || value["sqlstate"] != "08006" || strings.Contains(buffer.String(), "private-") {
		t.Fatal("safe diagnostics missing or raw error leaked")
	}
}
func TestErrorLoggingClassifiesAndRedacts(t *testing.T) {
	buffer := captureLogs(t)
	for _, tc := range []struct {
		err   error
		kind  string
		level string
	}{
		{fmt.Errorf("private-otp: %w", domain.ErrOTPInvalid), "otp_invalid", "WARN"},
		{fmt.Errorf("private-proof: %w", domain.ErrProvisioningPending), "provisioning_pending", "ERROR"},
		{errors.New("private-password"), "dependency_failure", "ERROR"},
		{privateUpstreamError{}, "dependency_failure", "ERROR"},
	} {
		buffer.Reset()
		LogError(WithRequestID(context.Background(), "request-test"), "test_operation", tc.err)
		if strings.Contains(buffer.String(), "private-") {
			t.Fatal("raw sensitive error details leaked")
		}
		var value map[string]any
		if json.Unmarshal(buffer.Bytes(), &value) != nil {
			t.Fatal("invalid log")
		}
		if value["error_kind"] != tc.kind || value["level"] != tc.level || value["request_id"] != "request-test" {
			t.Fatal("error classification or correlation failed")
		}
		if _, ok := tc.err.(privateUpstreamError); ok && value["upstream_status"] != float64(403) {
			t.Fatal("safe upstream status missing")
		}
	}
}
