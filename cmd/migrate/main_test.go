package main

import (
	"net/url"
	"testing"

	"hopon-identity-service/internal/platform/config"
)

func TestConnectionURL(t *testing.T) {
	t.Setenv("MIGRATION_DATABASE_URL", "")
	for _, tc := range []struct{ host, want string }{
		{"ep-example-pooler.us-east-2.aws.neon.tech", "ep-example.us-east-2.aws.neon.tech:5432"},
		{"localhost", "localhost:5432"},
		{"custom-pooler.example.com", "custom-pooler.example.com:5432"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			cfg := config.DatabaseConfig{Host: tc.host, Port: 5432, Name: "identity", User: "owner", Password: "p@ss:/?#", SSLMode: "require"}
			parsed, err := url.Parse(connectionURL(cfg))
			if err != nil {
				t.Fatal("invalid connection URL")
			}
			password, _ := parsed.User.Password()
			if parsed.Host != tc.want || password != cfg.Password || parsed.Path != "/identity" || parsed.Query().Get("sslmode") != "require" {
				t.Fatal("connection settings were not preserved")
			}
		})
	}
}

func TestExplicitMigrationURL(t *testing.T) {
	want := "postgres://migration-role:secret@direct.example.com/identity?sslmode=require&channel_binding=require"
	t.Setenv("MIGRATION_DATABASE_URL", want)
	if connectionURL(config.DatabaseConfig{}) != want {
		t.Fatal("explicit migration connection was not used")
	}
}

func TestRejectUnsupportedCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"down"}, {"force", "9"}, {"up", "extra"}} {
		if err := run(args); err == nil {
			t.Fatalf("accepted unsupported command %v", args)
		}
	}
}
