package observability

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"hopon-identity-service/internal/domain"
)

type requestIDKey struct{}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}
func RequestID(ctx context.Context) string { id, _ := ctx.Value(requestIDKey{}).(string); return id }

// LogError records known classifications, not arbitrary dependency error text
// that could contain a credential, submitted OTP, phone number or proof.
func LogError(ctx context.Context, operation string, err error) {
	kind := "dependency_failure"
	for _, entry := range []struct {
		err  error
		kind string
	}{
		{domain.ErrProvisioningPending, "provisioning_pending"}, {domain.ErrOTPInvalid, "otp_invalid"},
		{domain.ErrOTPExpired, "otp_expired"}, {domain.ErrOTPAlreadyUsed, "otp_used"}, {domain.ErrOTPAttemptsExceeded, "otp_attempts_exceeded"},
		{domain.ErrInvalidRegistrationProof, "registration_proof_invalid"}, {domain.ErrRegistrationProofConsumed, "registration_proof_consumed"},
		{domain.ErrPhoneNotVerified, "phone_not_verified"}, {domain.ErrAccountSuspended, "account_suspended"}, {domain.ErrForbidden, "forbidden"},
		{domain.ErrUnauthorized, "unauthorized"}, {domain.ErrInvalidInput, "invalid_input"}, {domain.ErrNotFound, "not_found"},
		{domain.ErrAlreadyExists, "already_exists"}, {domain.ErrPhoneAlreadyVerified, "phone_already_verified"},
		{context.Canceled, "canceled"}, {context.DeadlineExceeded, "deadline_exceeded"},
	} {
		if errors.Is(err, entry.err) {
			kind = entry.kind
			break
		}
	}
	attrs := []any{"operation", operation, "error_kind", kind, "request_id", RequestID(ctx)}
	var stage interface{ OperationStage() string }
	if errors.As(err, &stage) {
		attrs = append(attrs, "stage", stage.OperationStage())
	}
	var database interface{ SQLState() string }
	if errors.As(err, &database) {
		attrs = append(attrs, "sqlstate", database.SQLState())
	}
	var upstream interface{ HTTPStatus() int }
	if errors.As(err, &upstream) {
		attrs = append(attrs, "upstream_status", upstream.HTTPStatus())
	}
	level := slog.LevelWarn
	if kind == "dependency_failure" || kind == "provisioning_pending" {
		level = slog.LevelError
	}
	slog.Log(ctx, level, "Request operation failed", attrs...)
}

// Code logging is an explicit local-debug option and defaults to disabled.
func LogOTPStored(ctx context.Context, sessionID, code string, expires time.Time, maxAttempts int16, logCode bool) {
	attrs := []any{"request_id", RequestID(ctx), "otp_session_id", sessionID, "expires_at", expires, "max_attempts", maxAttempts, "sms_sent", false}
	if logCode {
		attrs = append(attrs, "otp_code", code)
	}
	slog.InfoContext(ctx, "OTP generated and stored", attrs...)
}
