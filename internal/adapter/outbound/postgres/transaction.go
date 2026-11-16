package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type Beginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

// WithTransaction commits only when fn succeeds. Pools start a transaction;
// an existing pgx.Tx starts a savepoint. Panics and callback errors roll back.
func WithTransaction(ctx context.Context, db Beginner, fn func(DBTX) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return mapError(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if err := fn(tx); err != nil {
		return err
	}
	return mapError(tx.Commit(ctx))
}
