package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvironment(t *testing.T) {
	for key, value := range map[string]string{
		"DB_HOST": "localhost", "DB_PORT": "5432", "DB_NAME": "hopon_identity",
		"DB_USER": "identity", "DB_PASSWORD": "secret@:/?#", "DB_SSLMODE": "disable",
	} {
		t.Setenv(key, value)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := DatabaseConfig{
		Host: "localhost", Port: 5432, Name: "hopon_identity",
		User: "identity", Password: "secret@:/?#", SSLMode: "disable",
	}
	if cfg.Database != want {
		t.Fatal("Load did not preserve database configuration")
	}
	for _, port := range []string{"0", "65536", "invalid"} {
		t.Setenv("DB_PORT", port)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid port %s", port)
		}
	}
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_SSLMODE", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("accepted invalid SSL mode")
	}
}

func TestOTPLoggingSetting(t *testing.T) {
	for key, value := range map[string]string{"DB_HOST": "localhost", "DB_PORT": "5432", "DB_NAME": "test", "DB_USER": "test", "DB_PASSWORD": "test", "DB_SSLMODE": "disable"} {
		t.Setenv(key, value)
	}
	for _, tc := range []struct {
		setting string
		want    bool
	}{{"", false}, {"false", false}, {"true", true}} {
		t.Setenv("OTP_LOG_CODES", tc.setting)
		cfg, err := Load()
		if err != nil || cfg.LogOTPCodes != tc.want {
			t.Fatal("OTP logging option incorrectly loaded")
		}
	}
	t.Setenv("OTP_LOG_CODES", "invalid-private-value")
	if _, err := Load(); err == nil || err.Error() != "OTP_LOG_CODES must be a boolean" {
		t.Fatal("invalid logging config was accepted or exposed")
	}
}

func TestLoadEnvFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// Track and restore variables populated by godotenv.Load, including variables
	// already present in the developer's environment.
	for _, key := range []string{"DB_HOST", "DB_PORT", "DB_NAME", "DB_USER", "DB_PASSWORD", "DB_SSLMODE"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, ".env")
	contents := "# Local settings\nDB_HOST=localhost\nDB_PORT=5432\nDB_NAME=hopon_identity\nDB_USER=identity\nDB_PASSWORD='secret=a#b'\nDB_SSLMODE=disable\n"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := DatabaseConfig{
		Host: "localhost", Port: 5432, Name: "hopon_identity",
		User: "identity", Password: "secret=a#b", SSLMode: "disable",
	}
	if cfg.Database != want {
		t.Fatal("Load did not preserve .env configuration")
	}
	t.Setenv("DB_HOST", "environment-host")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Host != "environment-host" {
		t.Fatal(".env overwrote an existing environment variable")
	}
}
