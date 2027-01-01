package storage

import "embed"

// migrationsFS contains all goose SQL migrations for the single SQLite database.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS
