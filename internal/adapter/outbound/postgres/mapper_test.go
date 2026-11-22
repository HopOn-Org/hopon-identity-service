package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"hopon-identity-service/internal/domain"
)

func TestMapError(t *testing.T) {
	for _, tc := range []struct {
		name        string
		input, want error
	}{
		{"nil", nil, nil},
		{"not found", pgx.ErrNoRows, domain.ErrNotFound},
		{"cancelled", context.Canceled, context.Canceled},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded},
		{"duplicate", &pgconn.PgError{Code: "23505"}, domain.ErrAlreadyExists},
		{"claimed phone", &pgconn.PgError{Code: "23505", ConstraintName: "users_verified_phone_number_unique"}, domain.ErrPhoneAlreadyVerified},
		{"foreign key", &pgconn.PgError{Code: "23503"}, domain.ErrInvalidInput},
		{"invalid UUID", &pgconn.PgError{Code: "22P02"}, domain.ErrInvalidInput},
		{"check violation", &pgconn.PgError{Code: "23514"}, domain.ErrInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mapError(tc.input); !errors.Is(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	for _, input := range []error{&pgconn.PgError{Code: "XX000", Message: "secret-phone", Detail: "secret-otp"}, errors.New("secret-password")} {
		got := mapError(input)
		if got == nil || strings.Contains(got.Error(), "secret") {
			t.Fatal("database error details leaked")
		}
	}
}

func TestDatabaseFailurePreservesOnlySQLState(t *testing.T) {
	err := mapError(&pgconn.PgError{Code: "08006", Message: "private-password", Detail: "private-phone"})
	var classified interface{ SQLState() string }
	if !errors.As(err, &classified) || classified.SQLState() != "08006" || strings.Contains(err.Error(), "private-") {
		t.Fatal("SQLSTATE missing or private error exposed")
	}
}
