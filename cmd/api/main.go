package main

import (
	"log/slog"
	"net/http"
	"os"

	"hopon-identity-service/internal/bootstrap"
	"hopon-identity-service/internal/platform/banner"
	"hopon-identity-service/internal/platform/config"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	banner.Print()
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Failed to load configuration", "error", err)
		os.Exit(1)
	}
	slog.Info("Configuration loaded", "database", cfg.Database.Name, "host", cfg.Database.Host, "port", cfg.Database.Port)
	app := bootstrap.NewApp()

	slog.Info("Starting HTTP server", "port", 8081)

	err = http.ListenAndServe(":8081", app)

	if err != nil {
		slog.Error("HTTP server failed", "error", err)
		os.Exit(1)
	}
}
