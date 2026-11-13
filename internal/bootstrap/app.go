package bootstrap

import (
	"context"
	"fmt"
	"net/http"

	apphttp "hopon-identity-service/internal/adapter/inbound/http"
	"hopon-identity-service/internal/platform/config"
	"hopon-identity-service/internal/platform/database"

	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	http.Handler
	db *pgxpool.Pool
}

func NewApp(ctx context.Context, cfg config.Config) (*App, error) {
	pool, err := database.NewPostgres(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("initialize database: %w", err)
	}

	return &App{
		Handler: apphttp.NewRouter(),
		db:      pool,
	}, nil
}

// Close releases the database connections owned by the application.
func (a *App) Close() {
	a.db.Close()
}
