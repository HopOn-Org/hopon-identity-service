package config

import (
	"net/url"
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
	u, err := url.Parse(cfg.Database.URL())
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	if u.Host != "localhost:5432" || u.Path != "/hopon_identity" || password != "secret@:/?#" || u.Query().Get("sslmode") != "disable" {
		t.Fatal("connection URL did not preserve configuration")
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

func TestReadEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("# Local settings\nDB_HOST=localhost\nDB_PASSWORD='secret=a#b'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	values, err := readEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if values["DB_HOST"] != "localhost" || values["DB_PASSWORD"] != "secret=a#b" {
		t.Fatal("environment values were not preserved")
	}
}
