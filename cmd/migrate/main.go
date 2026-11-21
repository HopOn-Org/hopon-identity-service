package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"hopon-identity-service/db"
	"hopon-identity-service/internal/platform/config"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		message := err.Error()
		for _, key := range []string{"MIGRATION_DATABASE_URL", "DB_PASSWORD"} {
			if secret := os.Getenv(key); secret != "" {
				message = strings.ReplaceAll(message, secret, "[redacted]")
				message = strings.ReplaceAll(message, url.QueryEscape(secret), "[redacted]")
			}
		}
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || (args[0] != "up" && args[0] != "version") {
		return errors.New("usage: go run ./cmd/migrate [up|version]")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	connConfig, err := pgx.ParseConfig(connectionURL(cfg.Database))
	if err != nil {
		return errors.New("invalid migration database configuration")
	}
	connConfig.ConnectTimeout = 10 * time.Second
	// Bound waits for DDL/advisory locks as well as migration statements.
	connConfig.RuntimeParams["lock_timeout"] = "30000"
	connConfig.RuntimeParams["statement_timeout"] = "120000"
	connection := stdlib.OpenDB(*connConfig)
	defer connection.Close()
	driver, err := pgxmigrate.WithInstance(connection, &pgxmigrate.Config{})
	if err != nil {
		return fmt.Errorf("initialize migration database: %w", err)
	}
	source, err := iofs.New(db.Migrations, "migrations")
	if err != nil {
		driver.Close()
		return fmt.Errorf("load migration scripts: %w", err)
	}
	runner, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		source.Close()
		driver.Close()
		return err
	}
	defer runner.Close()
	if args[0] == "up" {
		if err := runner.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			return fmt.Errorf("migration failed: %w", err)
		}
	}
	version, dirty, err := runner.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		fmt.Println("No migrations applied")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("Migration version: %d; dirty: %t\n", version, dirty)
	if dirty {
		return errors.New("migration requires manual recovery; inspect the failed migration before retrying")
	}
	return nil
}

func connectionURL(cfg config.DatabaseConfig) string {
	if override := os.Getenv("MIGRATION_DATABASE_URL"); override != "" {
		return override
	}
	host := cfg.Host
	// Neon migrations use a direct connection; the API keeps its pooled host.
	if strings.HasSuffix(host, ".neon.tech") {
		host = strings.Replace(host, "-pooler.", ".", 1)
	}
	connection := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.User, cfg.Password),
		Host:   net.JoinHostPort(host, strconv.Itoa(cfg.Port)),
		Path:   "/" + cfg.Name,
	}
	query := url.Values{}
	query.Set("sslmode", cfg.SSLMode)
	connection.RawQuery = query.Encode()
	return connection.String()
}
