package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hopon-identity-service/internal/domain"
)

// DBTX is satisfied by *pgxpool.Pool, *pgx.Conn and pgx.Tx. Pass the same
// transaction to each repository participating in a multi-record operation.
type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type rowScanner interface{ Scan(...any) error }

type databaseFailure struct{ code string }

func (e *databaseFailure) Error() string {
	return fmt.Sprintf("postgres operation failed (SQLSTATE %s)", e.code)
}
func (e *databaseFailure) SQLState() string { return e.code }

// Do not expose PostgreSQL Detail fields: they may contain phone numbers or OTP verifiers.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			if pgErr.ConstraintName == "users_verified_phone_number_unique" {
				return domain.ErrPhoneAlreadyVerified
			}
			return domain.ErrAlreadyExists
		case "23502", "23503", "23514", "22P02", "22001", "22003", "22007", "22008":
			return domain.ErrInvalidInput
		default:
			return &databaseFailure{code: pgErr.Code}
		}
	}
	return errors.New("postgres operation failed")
}
