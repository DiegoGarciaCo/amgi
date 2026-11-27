// Package schema embeds the goose migrations so every binary can migrate without extra files.
package schema

import "embed"

//go:embed schema/*.sql
var Migrations embed.FS

// MigrationsDir is the directory inside Migrations that goose reads.
const MigrationsDir = "schema"
