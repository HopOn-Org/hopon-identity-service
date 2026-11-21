package db

import "embed"

// Migrations contains the versioned SQL scripts shipped with this binary.
//
//go:embed migrations/*.sql
var Migrations embed.FS
