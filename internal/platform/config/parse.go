package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	for _, key := range []string{
		"DB_HOST",
		"DB_PORT",
		"DB_NAME",
		"DB_USER",
		"DB_PASSWORD",
		"DB_SSLMODE",
	} {
		if os.Getenv(key) == "" {
			return Config{}, fmt.Errorf("%s is required", key)
		}
	}

	port, err := strconv.Atoi(os.Getenv("DB_PORT"))
	if err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("invalid DB_PORT")
	}

	sslMode := os.Getenv("DB_SSLMODE")
	switch sslMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return Config{}, fmt.Errorf("invalid DB_SSLMODE")
	}

	return Config{
		Keycloak:          KeycloakConfig{BaseURL: envOrDefault("KEYCLOAK_BASE_URL", "http://localhost:8080"), Realm: envOrDefault("KEYCLOAK_REALM", "hopon"), ClientSecret: os.Getenv("KEYCLOAK_CLIENT_SECRET")},
		OTPVerifierSecret: os.Getenv("OTP_VERIFIER_SECRET"),
		Database: DatabaseConfig{
			Host:     os.Getenv("DB_HOST"),
			Port:     port,
			Name:     os.Getenv("DB_NAME"),
			User:     os.Getenv("DB_USER"),
			Password: os.Getenv("DB_PASSWORD"),
			SSLMode:  sslMode,
		},
	}, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
